// Base64 encoding and little-endian WAV I/O helpers (C++17 stdlib only).
#pragma once

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <limits>
#include <string>
#include <unistd.h>
#include <vector>

namespace wav_util {

inline std::string base64_encode(const uint8_t * data, size_t len) {
    static const char kTab[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    std::string out;
    out.reserve(((len + 2) / 3) * 4);
    for (size_t i = 0; i < len; i += 3) {
        uint32_t v = static_cast<uint32_t>(data[i]) << 16;
        if (i + 1 < len) v |= static_cast<uint32_t>(data[i + 1]) << 8;
        if (i + 2 < len) v |= static_cast<uint32_t>(data[i + 2]);
        out.push_back(kTab[(v >> 18) & 0x3Fu]);
        out.push_back(kTab[(v >> 12) & 0x3Fu]);
        out.push_back((i + 1 < len) ? kTab[(v >> 6) & 0x3Fu] : '=');
        out.push_back((i + 2 < len) ? kTab[v & 0x3Fu] : '=');
    }
    return out;
}

inline int16_t float_to_pcm16(float x) {
    if (!std::isfinite(x)) return 0;
    x = std::max(-1.0f, std::min(1.0f, x));
    long v = std::lrintf(x * 32767.0f);
    return static_cast<int16_t>(std::max(-32768L, std::min(32767L, v)));
}

inline uint32_t read_le(const uint8_t * p, int n) {
    uint32_t v = 0;
    for (int i = n; i-- > 0;) v = (v << 8) | p[i];
    return v;
}

inline void put_le(uint8_t * dst, uint32_t v, int n) {
    for (int i = 0; i < n; ++i) dst[i] = static_cast<uint8_t>((v >> (i * 8)) & 0xFFu);
}

// Reads 16/24/32-bit PCM or 32-bit IEEE float WAV and downmixes to mono float32 in [-1, 1].
inline bool read_wav_mono(const std::string & path, std::vector<float> & out, int & rate, std::string & err) {
    std::ifstream f(path, std::ios::binary | std::ios::ate);
    if (!f) { err = "cannot open reference WAV: " + path; return false; }
    std::streamoff sz = f.tellg();
    if (sz < 44 || sz > 256LL * 1024 * 1024) { err = "invalid WAV file size"; return false; }
    f.seekg(0, std::ios::beg);
    std::vector<uint8_t> b(static_cast<size_t>(sz));
    if (!f.read(reinterpret_cast<char *>(b.data()), sz)) { err = "failed reading WAV"; return false; }
    if (std::memcmp(b.data(), "RIFF", 4) != 0 || std::memcmp(b.data() + 8, "WAVE", 4) != 0) {
        err = "not a RIFF/WAVE file";
        return false;
    }
    uint32_t fmt = 0, ch = 0, bits = 0;
    bool have_fmt = false;
    for (size_t at = 12; at + 8 <= b.size();) {
        uint32_t csz = read_le(&b[at + 4], 4);
        size_t body = at + 8, left = b.size() - body;
        if (std::memcmp(&b[at], "fmt ", 4) == 0 && csz >= 16 && left >= 16) {
            fmt = read_le(&b[body], 2);
            ch = read_le(&b[body + 2], 2);
            rate = static_cast<int>(read_le(&b[body + 4], 4));
            bits = read_le(&b[body + 14], 2);
            if (fmt == 0xFFFEu && csz >= 26 && left >= 26) fmt = read_le(&b[body + 24], 2);
            have_fmt = true;
        } else if (std::memcmp(&b[at], "data", 4) == 0) {
            const bool is_f32 = (fmt == 3 && bits == 32);
            const bool is_pcm = (fmt == 1 && (bits == 16 || bits == 24 || bits == 32));
            if (!have_fmt || ch == 0 || ch > 16 || rate < 8000 || rate > 192000 || (!is_f32 && !is_pcm)) {
                err = "unsupported WAV format (need 16/24/32-bit PCM or 32-bit float, 8-192 kHz)";
                return false;
            }
            const size_t w = bits / 8;
            const size_t frames = std::min<size_t>(csz, left) / (w * ch);
            if (frames == 0) { err = "WAV contains no audio frames"; return false; }
            out.assign(frames, 0.0f);
            const float inv_ch = 1.0f / static_cast<float>(ch);
            for (size_t i = 0; i < frames * ch; ++i) {
                uint32_t raw = read_le(&b[body + i * w], static_cast<int>(w));
                float s = 0.0f;
                if (is_f32) {
                    std::memcpy(&s, &raw, 4);
                    if (!std::isfinite(s)) s = 0.0f;
                } else {
                    s = static_cast<float>(static_cast<double>(static_cast<int32_t>(raw << (32 - bits))) / 2147483648.0);
                }
                out[i / ch] += s * inv_ch;
            }
            return true;
        }
        if (csz > left) break;
        at = body + csz + (csz & 1u);
    }
    err = "WAV missing data chunk";
    return false;
}

// Atomically writes mono 16-bit PCM WAV via sibling mkstemp (0600, O_CREAT|O_EXCL) + rename.
inline bool write_wav_pcm16_atomic(const std::string & path, const float * pcm, size_t n,
                                   uint32_t sample_rate, std::string & err) {
    if (n > 0 && pcm == nullptr) { err = "null PCM buffer"; return false; }
    if (n > (std::numeric_limits<uint32_t>::max() - 44u) / 2u) { err = "audio too large for WAV"; return false; }
    std::error_code ec;
    std::filesystem::path parent = std::filesystem::path(path).parent_path();
    if (!parent.empty()) std::filesystem::create_directories(parent, ec);
    std::string tmpl = path + ".tmp.XXXXXX";
    std::vector<char> tmpl_buf(tmpl.begin(), tmpl.end());
    tmpl_buf.push_back('\0');
    int fd = ::mkstemp(tmpl_buf.data());
    if (fd < 0) { err = "cannot create temporary output WAV: " + path; return false; }
    std::string tmp(tmpl_buf.data());
    std::FILE * f = ::fdopen(fd, "wb");
    if (!f) {
        ::close(fd);
        std::remove(tmp.c_str());
        err = "cannot open output WAV: " + path;
        return false;
    }
    const uint32_t data_bytes = static_cast<uint32_t>(n * 2);
    uint8_t hdr[44];
    std::memcpy(hdr, "RIFF", 4);
    put_le(hdr + 4, 36u + data_bytes, 4);
    std::memcpy(hdr + 8, "WAVEfmt ", 8);
    put_le(hdr + 16, 16, 4);
    put_le(hdr + 20, 1, 2);
    put_le(hdr + 22, 1, 2);
    put_le(hdr + 24, sample_rate, 4);
    put_le(hdr + 28, sample_rate * 2, 4);
    put_le(hdr + 32, 2, 2);
    put_le(hdr + 34, 16, 2);
    std::memcpy(hdr + 36, "data", 4);
    put_le(hdr + 40, data_bytes, 4);
    bool ok = (std::fwrite(hdr, 1, 44, f) == 44);
    uint8_t buf[4096];
    for (size_t i = 0; ok && i < n;) {
        size_t cnt = std::min<size_t>(n - i, sizeof(buf) / 2);
        for (size_t j = 0; j < cnt; ++j) {
            put_le(buf + j * 2, static_cast<uint16_t>(float_to_pcm16(pcm[i + j])), 2);
        }
        ok = (std::fwrite(buf, 1, cnt * 2, f) == cnt * 2);
        i += cnt;
    }
    if (std::fclose(f) != 0) ok = false;
    if (!ok || std::rename(tmp.c_str(), path.c_str()) != 0) {
        std::remove(tmp.c_str());
        err = "failed writing output WAV: " + path;
        return false;
    }
    return true;
}

}  // namespace wav_util
