// audiosmith-neutts: standalone, zero-telemetry JSON-lines helper daemon for NeuTTS Mini 1.
#include "json_lite.hpp"
#include "neutts.h"
#include "wav_util.hpp"

#include <algorithm>
#include <chrono>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <fcntl.h>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <map>
#include <string>
#include <sys/stat.h>
#include <unistd.h>
#include <utility>
#include <vector>
#if defined(__APPLE__)
#include <mach-o/dyld.h>
#endif

namespace fs = std::filesystem;
using Json = json_lite::Value;

namespace {

constexpr size_t kMaxVoices = 8;
constexpr size_t kChunkSamples = 1920;  // 80 ms @ 24 kHz
constexpr size_t kMaxLineBytes = 16u * 1024u * 1024u;

std::string safe_last_error() {
    const char * msg = neutts_last_error();
    return (msg && *msg) ? std::string(msg) : std::string("unknown error");
}

std::string stat_sig(const struct stat & st) {
#if defined(__APPLE__)
    const long long sec = static_cast<long long>(st.st_mtimespec.tv_sec);
    const long long nsec = static_cast<long long>(st.st_mtimespec.tv_nsec);
#else
    const long long sec = static_cast<long long>(st.st_mtim.tv_sec);
    const long long nsec = static_cast<long long>(st.st_mtim.tv_nsec);
#endif
    return std::to_string(static_cast<long long>(st.st_size)) + '\0' +
           std::to_string(sec) + '\0' + std::to_string(nsec);
}

bool is_safe_voice_name(const std::string & s) {
    if (s.empty()) return false;
    if (s.find('/') != std::string::npos || s.find('\\') != std::string::npos) return false;
    if (s.find("..") != std::string::npos) return false;
    return true;
}

bool read_line_limited(std::istream & in, std::string & out, size_t max_bytes, bool & too_long) {
    out.clear();
    too_long = false;
    char buf[65536];
    bool got_any = false;
    for (;;) {
        in.getline(buf, sizeof(buf));
        const std::streamsize n = in.gcount();
        if (n > 0) got_any = true;
        if (in.fail() && !in.eof()) {
            in.clear();
            const size_t chunk = static_cast<size_t>(n);
            if (!too_long) {
                if (out.size() + chunk > max_bytes) {
                    too_long = true;
                    out.clear();
                } else {
                    out.append(buf, chunk);
                }
            }
            continue;
        }
        if (n > 0) {
            // When getline stops at '\n' (not EOF), gcount() includes '\n' while buf stops before it.
            const size_t chunk = in.eof() ? static_cast<size_t>(n) : static_cast<size_t>(n - 1);
            if (!too_long) {
                if (out.size() + chunk > max_bytes) {
                    too_long = true;
                    out.clear();
                } else {
                    out.append(buf, chunk);
                }
            }
        }
        return got_any;
    }
}

void emit_line(const std::string & line) {
    std::fwrite(line.data(), 1, line.size(), stdout);
    std::fputc('\n', stdout);
    std::fflush(stdout);
}

void emit_error(const Json * id, const char * code, const std::string & msg) {
    emit_line("{\"id\":" + json_lite::format_id(id) + ",\"error\":{\"code\":" + json_lite::quote(code) +
              ",\"message\":" + json_lite::quote(msg) + "}}");
}

std::string hash128_hex(const std::string & s) {
    uint64_t h1 = 14695981039346656037ULL;
    uint64_t h2 = 1099511628211ULL ^ 0x9e3779b97f4a7c15ULL;
    for (char ch : s) {
        unsigned char c = static_cast<unsigned char>(ch);
        h1 = (h1 ^ c) * 1099511628211ULL;
        h2 = (h2 ^ static_cast<uint64_t>(c + 0x5au)) * 14029467366897019727ULL;
    }
    char buf[33];
    std::snprintf(buf, sizeof(buf), "%016llx%016llx",
                  static_cast<unsigned long long>(h1), static_cast<unsigned long long>(h2));
    return std::string(buf, 32);
}

std::string lower_ascii(std::string s) {
    for (char & c : s) {
        if (c >= 'A' && c <= 'Z') c = static_cast<char>(c - 'A' + 'a');
    }
    return s;
}

std::string base_lang(const std::string & lang) {
    size_t cut = lang.find_first_of("-_");
    std::string b = lower_ascii(cut == std::string::npos ? lang : lang.substr(0, cut));
    return b.empty() ? "en" : b;
}

std::string exe_dir(const char * argv0) {
#if defined(__APPLE__)
    uint32_t sz = 0;
    _NSGetExecutablePath(nullptr, &sz);
    std::string buf(sz, '\0');
    if (sz > 0 && _NSGetExecutablePath(buf.data(), &sz) == 0) {
        std::error_code ec;
        fs::path p = fs::canonical(fs::path(buf.c_str()), ec);
        return (!ec ? p : fs::path(buf.c_str())).parent_path().string();
    }
#elif defined(__linux__)
    char buf[4096];
    ssize_t n = ::readlink("/proc/self/exe", buf, sizeof(buf) - 1);
    if (n > 0) {
        buf[n] = '\0';
        return fs::path(buf).parent_path().string();
    }
#endif
    if (argv0 && *argv0) {
        std::error_code ec;
        fs::path p = fs::weakly_canonical(fs::path(argv0), ec);
        if (!ec && p.has_parent_path()) return p.parent_path().string();
    }
    return ".";
}

bool is_utf8_boundary(const std::string & s, size_t pos) {
    if (pos == 0 || pos == s.size()) return true;
    return pos < s.size() && (static_cast<unsigned char>(s[pos]) & 0xC0u) != 0x80u;
}

// --- Resident engine state & voice management -------------------------------

struct VoiceEntry {
    std::string language;
    std::string transcript;
    std::string replaced_by;
};

struct CachedVoice {
    std::string key;
    neutts_voice * voice = nullptr;
};

struct Engine {
    std::string default_data_dir;
    std::string model_dir;
    std::string data_dir;
    neutts_model * model = nullptr;
    std::map<std::string, VoiceEntry> catalog;
    bool catalog_loaded = false;
    std::vector<CachedVoice> voices;

    ~Engine() { unload(); }

    void unload() {
        for (auto & cv : voices) {
            if (cv.voice) neutts_voice_close(cv.voice);
        }
        voices.clear();
        if (model) {
            neutts_model_close(model);
            model = nullptr;
        }
        model_dir.clear();
        data_dir.clear();
        catalog.clear();
        catalog_loaded = false;
    }

    bool ensure_model(const std::string & mdir, const std::string & ddir, std::string & err) {
        if (model && model_dir == mdir && data_dir == ddir) return true;
        unload();
        fs::path bp = fs::path(mdir) / "neutts-backbone-q8_0.gguf";
        fs::path dp = fs::path(mdir) / "neutts-decoder-q8_0.gguf";
        std::error_code ec;
        if (!fs::is_regular_file(bp, ec)) { err = "missing model backbone: " + bp.string(); return false; }
        if (!fs::is_regular_file(dp, ec)) { err = "missing model decoder: " + dp.string(); return false; }
        if (!fs::is_regular_file(fs::path(ddir) / "base" / "acronyms.txt", ec)) {
            err = "missing neutts-data front-end files in: " + ddir;
            return false;
        }
        neutts_options opt = neutts_options_default();
        opt.data_dir = ddir.c_str();
        opt.neural_engine = NEUTTS_NEURAL_ENGINE_BACKGROUND;
        opt.telemetry = 0;  // Explicit runtime telemetry disable.
        if (neutts_model_open(bp.string().c_str(), dp.string().c_str(), &opt, &model) != NEUTTS_OK) {
            err = "neutts_model_open failed: " + safe_last_error();
            model = nullptr;
            return false;
        }
        model_dir = mdir;
        data_dir = ddir;
        return true;
    }

    bool load_catalog(std::string & err) {
        if (catalog_loaded) return true;
        fs::path jp = fs::path(model_dir) / "voices" / "voices.json";
        std::ifstream f(jp, std::ios::binary);
        if (!f) { err = "cannot open voices catalog: " + jp.string(); return false; }
        std::string raw((std::istreambuf_iterator<char>(f)), std::istreambuf_iterator<char>());
        Json root;
        std::string jerr;
        if (!json_lite::parse(raw, root, jerr) || root.type != Json::Obj) {
            err = "invalid voices.json: " + jerr;
            return false;
        }
        catalog.clear();
        for (const auto & kv : root.obj) {
            if (kv.second.type == Json::Obj) {
                catalog[kv.first] = {kv.second.str_or("language"), kv.second.str_or("transcript"),
                                     kv.second.str_or("replaced_by")};
            }
        }
        catalog_loaded = true;
        return true;
    }

    std::string default_voice_for(const std::string & lang) const {
        static const std::pair<const char *, const char *> kDefaults[] = {
            {"en", "arthur"}, {"zh", "lin"}, {"ja", "haruka"}, {"ko", "minji"},
            {"fr", "camille"}, {"de", "jonas"}, {"es", "javier"}, {"pt", "rafael"}, {"it", "giulia"},
        };
        const std::string bl = base_lang(lang);
        for (const auto & kv : kDefaults) {
            if (bl == kv.first && catalog.count(kv.second)) return kv.second;
        }
        for (const auto & kv : catalog) {
            if (kv.second.replaced_by.empty() && base_lang(kv.second.language) == bl) return kv.first;
        }
        return catalog.count("arthur") ? "arthur" : (catalog.empty() ? "" : catalog.begin()->first);
    }

    neutts_voice * open_voice_cached(const std::string & mtv, const std::string & transcript,
                                     const std::string & lang, std::string & err) {
        std::string key = mtv + '\0' + transcript + '\0' + lang;
        for (size_t i = 0; i < voices.size(); ++i) {
            if (voices[i].key == key) {
                CachedVoice hit = voices[i];
                voices.erase(voices.begin() + static_cast<std::ptrdiff_t>(i));
                voices.push_back(hit);
                return hit.voice;
            }
        }
        neutts_voice * v = nullptr;
        if (neutts_voice_open(model, mtv.c_str(), transcript.c_str(), lang.c_str(), &v) != NEUTTS_OK) {
            err = "neutts_voice_open failed: " + safe_last_error();
            return nullptr;
        }
        if (voices.size() >= kMaxVoices) {
            neutts_voice_close(voices.front().voice);
            voices.erase(voices.begin());
        }
        voices.push_back({std::move(key), v});
        return v;
    }

    neutts_voice * resolve_voice(const Json & args, const std::string & lang, std::string & err) {
        const std::string ref_audio = args.str_or("refAudio");
        if (!ref_audio.empty()) {
            const std::string ref_text = args.str_or("refText");
            if (ref_text.empty()) { err = "refText is required when refAudio is provided"; return nullptr; }
            fs::path enc = fs::path(model_dir) / "neutts-voice-encoder-q8_0.gguf";
            std::error_code ec;
            struct stat enc_st {};
            if (::stat(enc.string().c_str(), &enc_st) != 0 || !S_ISREG(enc_st.st_mode)) {
                err = "missing voice encoder: " + enc.string();
                return nullptr;
            }
            struct stat st {};
            if (::stat(ref_audio.c_str(), &st) != 0 || !S_ISREG(st.st_mode)) {
                err = "reference audio not found: " + ref_audio;
                return nullptr;
            }
            const std::string vlang = args.str_or("refLanguage").empty() ? lang : args.str_or("refLanguage");
            if (vlang != lang && !neutts_supports_language(model, vlang.c_str())) {
                err = "unsupported reference language: " + vlang;
                return nullptr;
            }
            std::string sig = ref_audio + '\0' + ref_text + '\0' + vlang + '\0' +
                              stat_sig(st) + '\0' + enc.string() + '\0' + stat_sig(enc_st);
            fs::path cdir = args.str_or("cacheDir").empty() ? fs::temp_directory_path(ec) : fs::path(args.str_or("cacheDir"));
            if (!cdir.empty()) fs::create_directories(cdir, ec);
            fs::path mtv = cdir / ("audiosmith-neutts-" + hash128_hex(sig) + ".mtv");
            auto build_mtv = [&]() -> bool {
                std::vector<float> clip;
                int rate = 0;
                if (!wav_util::read_wav_mono(ref_audio, clip, rate, err)) return false;
                std::string tmpl = mtv.string() + ".tmp.XXXXXX";
                std::vector<char> tmpl_buf(tmpl.begin(), tmpl.end());
                tmpl_buf.push_back('\0');
                int fd = ::mkstemp(tmpl_buf.data());
                if (fd < 0) {
                    err = "cannot create temporary voice cache file: " + mtv.string();
                    return false;
                }
                ::close(fd);
                std::string tmp(tmpl_buf.data());
                uint32_t warn = 0;
                if (neutts_voice_create_ex(model, enc.string().c_str(), clip.data(), clip.size(), rate,
                                           ref_text.c_str(), vlang.c_str(), tmp.c_str(), &warn) != NEUTTS_OK) {
                    std::remove(tmp.c_str());
                    err = "neutts_voice_create_ex failed: " + safe_last_error();
                    return false;
                }
                if (warn != 0) std::fprintf(stderr, "audiosmith-neutts: clone warnings=0x%x\n", warn);
                if (std::rename(tmp.c_str(), mtv.string().c_str()) != 0) {
                    std::remove(tmp.c_str());
                    err = "failed to finalize cloned voice: " + mtv.string();
                    return false;
                }
                return true;
            };
            const bool cache_hit = fs::is_regular_file(mtv, ec) && fs::file_size(mtv, ec) > 0;
            if (!cache_hit) {
                if (!build_mtv()) return nullptr;
            }
            neutts_voice * v = open_voice_cached(mtv.string(), ref_text, vlang, err);
            if (!v && cache_hit) {
                std::remove(mtv.string().c_str());
                err.clear();
                if (!build_mtv()) return nullptr;
                v = open_voice_cached(mtv.string(), ref_text, vlang, err);
            }
            if (v) {
                ::utimensat(AT_FDCWD, mtv.string().c_str(), nullptr, 0);
            }
            return v;
        }

        if (!load_catalog(err)) return nullptr;
        std::string name = args.str_or("voice");
        if (name.empty()) name = default_voice_for(lang);
        auto it = catalog.find(name);
        if (it == catalog.end()) it = catalog.find(lower_ascii(name));
        if (it == catalog.end()) { err = "unknown built-in voice: " + name; return nullptr; }
        const auto orig_it = it;
        const std::string orig_name = it->first;
        std::string resolved = orig_name;
        for (int hops = 0; hops < 8 && !it->second.replaced_by.empty(); ++hops) {
            auto next = catalog.find(it->second.replaced_by);
            if (next == catalog.end()) break;
            resolved = next->first;
            it = next;
        }
        if (!is_safe_voice_name(resolved) || !is_safe_voice_name(orig_name)) {
            err = "invalid built-in voice name: " + name;
            return nullptr;
        }
        fs::path mtv = fs::path(model_dir) / "voices" / (resolved + ".mtv");
        std::error_code ec;
        if (!fs::is_regular_file(mtv, ec) && resolved != orig_name) {
            fs::path fb = fs::path(model_dir) / "voices" / (orig_name + ".mtv");
            if (fs::is_regular_file(fb, ec)) { mtv = fb; it = orig_it; }
        }
        if (!fs::is_regular_file(mtv, ec)) { err = "missing voice file: " + mtv.string(); return nullptr; }
        return open_voice_cached(mtv.string(), it->second.transcript,
                                 it->second.language.empty() ? lang : it->second.language, err);
    }
};

// --- Streaming synthesis & written-word timing aggregation ------------------

struct RawWord {
    int index;
    std::string spoken;
    double start;
    double end;
};

struct OutWord {
    std::string text;
    double start;
    double end;
    bool has_src;
    size_t begin;
    size_t end_off;
};

struct SynthCtx {
    std::string id_json;
    bool stream = false;
    std::vector<uint8_t> pcm_buf;
    size_t pcm_pos = 0;
    std::vector<std::pair<size_t, size_t>> sources;
    std::vector<RawWord> raw_words;

    size_t buffered_bytes() const { return pcm_buf.size() - pcm_pos; }

    void flush_chunk(size_t bytes) {
        emit_line("{\"event\":\"chunk\",\"id\":" + id_json + ",\"pcm16le\":\"" +
                  wav_util::base64_encode(pcm_buf.data() + pcm_pos, bytes) + "\",\"sampleRate\":24000,\"channels\":1}");
        pcm_pos += bytes;
        if (pcm_pos == pcm_buf.size()) {
            pcm_buf.clear();
            pcm_pos = 0;
        } else if (pcm_pos >= 65536) {
            const size_t rem = pcm_buf.size() - pcm_pos;
            std::memmove(pcm_buf.data(), pcm_buf.data() + pcm_pos, rem);
            pcm_buf.resize(rem);
            pcm_pos = 0;
        }
    }
};

int on_audio_cb(const float * samples, size_t n, void * user) {
    auto * ctx = static_cast<SynthCtx *>(user);
    if (!ctx->stream || n == 0) return 1;
    const size_t base = ctx->pcm_buf.size();
    ctx->pcm_buf.resize(base + n * 2);
    for (size_t i = 0; i < n; ++i) {
        wav_util::put_le(&ctx->pcm_buf[base + i * 2], static_cast<uint16_t>(wav_util::float_to_pcm16(samples[i])), 2);
    }
    while (ctx->buffered_bytes() >= kChunkSamples * 2) ctx->flush_chunk(kChunkSamples * 2);
    return 1;
}

void on_sources_cb(int n, const size_t * begins, const size_t * ends, void * user) {
    auto * ctx = static_cast<SynthCtx *>(user);
    ctx->sources.clear();
    if (n <= 0 || !begins || !ends) return;
    ctx->sources.reserve(static_cast<size_t>(n));
    for (int i = 0; i < n; ++i) ctx->sources.emplace_back(begins[i], ends[i]);
}

void on_word_cb(int index, const char * text, double start_s, double end_s, void * user) {
    static_cast<SynthCtx *>(user)->raw_words.push_back({index, text ? text : "", start_s, end_s});
}

std::vector<OutWord> build_words(const std::string & orig, const SynthCtx & ctx,
                                 neutts_model * model, const neutts_audio * audio) {
    std::vector<RawWord> raw = ctx.raw_words;
    std::vector<std::pair<size_t, size_t>> srcs = ctx.sources;
    if (raw.empty() && audio) {
        for (int i = 0, n = neutts_audio_word_count(audio); i < n; ++i) {
            const char * wt = nullptr;
            double s = 0.0, e = 0.0;
            if (neutts_audio_word(audio, i, &wt, &s, &e) == NEUTTS_OK) raw.push_back({i, wt ? wt : "", s, e});
            size_t b = 0, en = 0;
            if (neutts_audio_word_source(model, audio, i, &b, &en) == NEUTTS_OK) {
                if (srcs.size() <= static_cast<size_t>(i)) srcs.resize(static_cast<size_t>(i) + 1, {0, 0});
                srcs[static_cast<size_t>(i)] = {b, en};
            }
        }
    }
    std::vector<OutWord> out;
    for (const auto & w : raw) {
        double s = (std::isfinite(w.start) && w.start >= 0.0) ? w.start : 0.0;
        double e = (std::isfinite(w.end) && w.end >= s) ? w.end : s;
        size_t b = 0, en = 0;
        bool valid = false;
        if (w.index >= 0 && static_cast<size_t>(w.index) < srcs.size()) {
            b = srcs[static_cast<size_t>(w.index)].first;
            en = srcs[static_cast<size_t>(w.index)].second;
            valid = (b < en && en <= orig.size() && is_utf8_boundary(orig, b) && is_utf8_boundary(orig, en));
        }
        if (valid) {
            if (!out.empty() && out.back().has_src && out.back().begin == b && out.back().end_off == en) {
                out.back().start = std::min(out.back().start, s);
                out.back().end = std::max(out.back().end, e);
            } else {
                out.push_back({orig.substr(b, en - b), s, e, true, b, en});
            }
        } else if (!w.spoken.empty()) {
            out.push_back({w.spoken, s, e, false, 0, 0});
        }
    }
    return out;
}

bool telemetry_disabled() {
    const char * url = neutts_telemetry_url();
    return neutts_telemetry_enabled() == 0 && (!url || url[0] == '\0');
}

void handle_synthesize(Engine & eng, const Json * id, const Json & args) {
    const std::string model_dir = args.str_or("modelDir");
    const std::string data_dir = args.str_or("dataDir").empty() ? eng.default_data_dir : args.str_or("dataDir");
    const std::string text = args.str_or("text");
    const std::string output = args.str_or("output");
    const std::string lang = args.str_or("language").empty() ? "en" : args.str_or("language");
    const uint64_t seed = args.u64_or("seed", 0);
    const bool stream = args.bool_or("stream", false);
    const bool want_words = args.bool_or("words", false);

    if (model_dir.empty()) { emit_error(id, "invalid_arg", "modelDir is required"); return; }
    if (output.empty()) { emit_error(id, "invalid_arg", "output is required"); return; }
    bool has_text = false;
    for (char ch : text) {
        if (static_cast<unsigned char>(ch) > ' ') { has_text = true; break; }
    }
    if (!has_text) { emit_error(id, "invalid_arg", "text is empty"); return; }

    std::string err;
    if (!eng.ensure_model(model_dir, data_dir, err)) { emit_error(id, "model_error", err); return; }
    if (!neutts_supports_language(eng.model, lang.c_str())) {
        emit_error(id, "unsupported_language", "language not supported or missing dictionary: " + lang);
        return;
    }
    neutts_voice * voice = eng.resolve_voice(args, lang, err);
    if (!voice) { emit_error(id, "voice_error", err); return; }

    SynthCtx ctx{json_lite::format_id(id), stream, {}, 0, {}, {}};
    neutts_stream_options sopt = neutts_stream_options_default();
    sopt.sentences = 1;
    neutts_audio * audio = nullptr;
    const auto t0 = std::chrono::steady_clock::now();
    if (neutts_synthesize_stream_ex(eng.model, voice, text.c_str(), lang.c_str(), seed, &sopt, on_audio_cb,
                                    want_words ? on_sources_cb : nullptr, want_words ? on_word_cb : nullptr,
                                    &ctx, &audio) != NEUTTS_OK) {
        if (audio) neutts_audio_free(audio);
        emit_error(id, "synth_error", "synthesis failed: " + safe_last_error());
        return;
    }
    if (stream && ctx.buffered_bytes() > 0) ctx.flush_chunk(ctx.buffered_bytes());
    const double elapsed = std::chrono::duration<double>(std::chrono::steady_clock::now() - t0).count();

    size_t frames = 0;
    const float * pcm = neutts_audio_samples(audio, &frames);
    const bool cut_short = neutts_audio_cut_short(audio) != 0;
    if (cut_short) std::fprintf(stderr, "audiosmith-neutts: warning: synthesis hit 30s sentence limit\n");
    const char * compute = neutts_audio_compute(audio) == NEUTTS_COMPUTE_NEURAL_ENGINE ? "neural_engine" : "cpu";
    std::vector<OutWord> words = want_words ? build_words(text, ctx, eng.model, audio) : std::vector<OutWord>{};
    bool wrote = wav_util::write_wav_pcm16_atomic(output, pcm, frames, NEUTTS_SAMPLE_RATE, err);
    neutts_audio_free(audio);
    if (!wrote) { emit_error(id, "io_error", err); return; }

    const double audio_sec = static_cast<double>(frames) / static_cast<double>(NEUTTS_SAMPLE_RATE);
    std::string res = "{\"id\":" + json_lite::format_id(id) + ",\"result\":{\"output\":" + json_lite::quote(output) +
                      ",\"sampleRate\":24000,\"channels\":1,\"frames\":" + std::to_string(frames) +
                      ",\"audioSeconds\":" + json_lite::format_num(audio_sec) +
                      ",\"seconds\":" + json_lite::format_num(elapsed) +
                      ",\"rtf\":" + json_lite::format_num(elapsed > 0.0 ? audio_sec / elapsed : 0.0) +
                      ",\"compute\":" + json_lite::quote(compute) +
                      ",\"cutShort\":" + (cut_short ? "true" : "false") + ",\"words\":[";
    for (size_t i = 0; i < words.size(); ++i) {
        if (i) res.push_back(',');
        res += "{\"text\":" + json_lite::quote(words[i].text) +
               ",\"start\":" + json_lite::format_num(words[i].start) +
               ",\"end\":" + json_lite::format_num(words[i].end) + "}";
    }
    emit_line(res + "]}}");
}

}  // namespace

int main(int argc, char ** argv) {
    if (!telemetry_disabled()) {
        std::fprintf(stderr, "audiosmith-neutts: fatal: telemetry is enabled in this build\n");
        return 2;
    }
    Engine eng;
    eng.default_data_dir = (fs::path(exe_dir(argc > 0 ? argv[0] : nullptr)) / "neutts-data").string();

    std::string line;
    bool too_long = false;
    while (read_line_limited(std::cin, line, kMaxLineBytes, too_long)) {
        if (too_long) {
            emit_error(nullptr, "invalid_arg", "request line exceeds 16 MiB limit");
            continue;
        }
        if (!line.empty() && line.back() == '\r') line.pop_back();
        if (line.find_first_not_of(" \t") == std::string::npos) continue;
        Json req;
        std::string perr;
        if (!json_lite::parse(line, req, perr) || req.type != Json::Obj) {
            emit_error(nullptr, "invalid_json", perr.empty() ? "request must be a JSON object" : perr);
            continue;
        }
        const Json * id = req.get("id");
        const std::string method = req.str_or("method");
        const Json * p = req.get("params");
        const Json & args = (p && p->type == Json::Obj) ? *p : req;

        if (method == "hello") {
            if (!telemetry_disabled()) {
                std::fprintf(stderr, "audiosmith-neutts: fatal: telemetry check failed on hello\n");
                return 2;
            }
            const char * ver = neutts_version();
            emit_line("{\"id\":" + json_lite::format_id(id) + ",\"result\":{\"version\":" +
                      json_lite::quote(ver ? ver : "") +
                      ",\"sampleRate\":24000,\"telemetryEnabled\":false,\"telemetryUrl\":\"\"}}");
        } else if (method == "synthesize") {
            handle_synthesize(eng, id, args);
        } else if (method == "unload") {
            eng.unload();
            emit_line("{\"id\":" + json_lite::format_id(id) + ",\"result\":{}}");
        } else if (method == "shutdown") {
            eng.unload();
            emit_line("{\"id\":" + json_lite::format_id(id) + ",\"result\":{}}");
            return 0;
        } else {
            emit_error(id, "unknown_method", "unsupported method: " + method);
        }
    }
    eng.unload();
    return 0;
}
