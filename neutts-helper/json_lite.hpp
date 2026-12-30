// Minimal strict JSON parser and serializer (C++17 stdlib only, zero external deps).
#pragma once

#include <cerrno>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <limits>
#include <map>
#include <string>
#include <utility>
#include <vector>

namespace json_lite {

struct Value {
    enum Type { Null, Bool, Num, Str, Arr, Obj } type = Null;
    bool b = false;
    bool is_u64 = false;
    bool is_i64 = false;
    double num = 0.0;
    uint64_t u64 = 0;
    int64_t i64 = 0;
    std::string str;
    std::vector<Value> arr;
    std::map<std::string, Value> obj;

    const Value * get(const std::string & k) const {
        if (type != Obj) return nullptr;
        auto it = obj.find(k);
        return it == obj.end() ? nullptr : &it->second;
    }
    std::string str_or(const std::string & k, const std::string & def = "") const {
        const Value * v = get(k);
        return (v && v->type == Str) ? v->str : def;
    }
    bool bool_or(const std::string & k, bool def = false) const {
        const Value * v = get(k);
        return (v && v->type == Bool) ? v->b : def;
    }
    uint64_t u64_or(const std::string & k, uint64_t def = 0) const {
        const Value * v = get(k);
        if (!v || v->type != Num) return def;
        if (v->is_u64) return v->u64;
        if (v->is_i64 && v->i64 >= 0) return static_cast<uint64_t>(v->i64);
        return (std::isfinite(v->num) && v->num >= 0.0 && v->num < 18446744073709551616.0)
                   ? static_cast<uint64_t>(v->num)
                   : def;
    }
};

inline void append_utf8(std::string & out, uint32_t cp) {
    if (cp <= 0x7Fu) {
        out.push_back(static_cast<char>(cp));
    } else if (cp <= 0x7FFu) {
        out.push_back(static_cast<char>(0xC0u | (cp >> 6)));
        out.push_back(static_cast<char>(0x80u | (cp & 0x3Fu)));
    } else if (cp <= 0xFFFFu) {
        out.push_back(static_cast<char>(0xE0u | (cp >> 12)));
        out.push_back(static_cast<char>(0x80u | ((cp >> 6) & 0x3Fu)));
        out.push_back(static_cast<char>(0x80u | (cp & 0x3Fu)));
    } else if (cp <= 0x10FFFFu) {
        out.push_back(static_cast<char>(0xF0u | (cp >> 18)));
        out.push_back(static_cast<char>(0x80u | ((cp >> 12) & 0x3Fu)));
        out.push_back(static_cast<char>(0x80u | ((cp >> 6) & 0x3Fu)));
        out.push_back(static_cast<char>(0x80u | (cp & 0x3Fu)));
    }
}

struct Parser {
    const char * p;
    const char * end;
    std::string err;

    void ws() {
        while (p < end && (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n')) ++p;
    }
    bool fail(const char * msg) {
        err = msg;
        return false;
    }
    bool hex4(uint32_t & out) {
        if (end - p < 4) return false;
        uint32_t v = 0;
        for (int i = 0; i < 4; ++i) {
            char c = p[i];
            v <<= 4;
            if (c >= '0' && c <= '9') v |= static_cast<uint32_t>(c - '0');
            else if (c >= 'a' && c <= 'f') v |= static_cast<uint32_t>(c - 'a' + 10);
            else if (c >= 'A' && c <= 'F') v |= static_cast<uint32_t>(c - 'A' + 10);
            else return false;
        }
        p += 4;
        out = v;
        return true;
    }
    bool parse_str(std::string & out) {
        if (p >= end || *p != '"') return fail("expected '\"'");
        ++p;
        out.clear();
        while (p < end) {
            unsigned char c = static_cast<unsigned char>(*p++);
            if (c == '"') return true;
            if (c < 0x20) return fail("unescaped control character");
            if (c != '\\') {
                out.push_back(static_cast<char>(c));
                continue;
            }
            if (p >= end) return fail("unterminated escape");
            char e = *p++;
            switch (e) {
                case '"': case '\\': case '/': out.push_back(e); break;
                case 'b': out.push_back('\b'); break;
                case 'f': out.push_back('\f'); break;
                case 'n': out.push_back('\n'); break;
                case 'r': out.push_back('\r'); break;
                case 't': out.push_back('\t'); break;
                case 'u': {
                    uint32_t cp = 0;
                    if (!hex4(cp)) return fail("invalid \\u escape");
                    if (cp >= 0xD800u && cp <= 0xDBFFu) {
                        uint32_t lo = 0;
                        if (end - p < 2 || p[0] != '\\' || p[1] != 'u') return fail("unpaired high surrogate");
                        p += 2;
                        if (!hex4(lo) || lo < 0xDC00u || lo > 0xDFFFu) return fail("invalid surrogate pair");
                        cp = 0x10000u + (((cp - 0xD800u) << 10) | (lo - 0xDC00u));
                    } else if (cp >= 0xDC00u && cp <= 0xDFFFu) {
                        return fail("unpaired low surrogate");
                    }
                    append_utf8(out, cp);
                    break;
                }
                default: return fail("invalid escape sequence");
            }
        }
        return fail("unterminated string");
    }
    bool parse_num(Value & out) {
        const char * start = p;
        bool neg = (p < end && *p == '-');
        bool flt = false;
        if (neg) ++p;
        if (p >= end) return fail("invalid number");
        if (*p == '0') {
            ++p;
        } else if (*p >= '1' && *p <= '9') {
            while (p < end && *p >= '0' && *p <= '9') ++p;
        } else {
            return fail("invalid number");
        }
        if (p < end && *p == '.') {
            flt = true;
            if (++p >= end || *p < '0' || *p > '9') return fail("invalid fraction");
            while (p < end && *p >= '0' && *p <= '9') ++p;
        }
        if (p < end && (*p == 'e' || *p == 'E')) {
            flt = true;
            if (++p < end && (*p == '+' || *p == '-')) ++p;
            if (p >= end || *p < '0' || *p > '9') return fail("invalid exponent");
            while (p < end && *p >= '0' && *p <= '9') ++p;
        }
        std::string tok(start, p);
        out.type = Value::Num;
        errno = 0;
        out.num = std::strtod(tok.c_str(), nullptr);
        if (errno == ERANGE && !std::isfinite(out.num)) return fail("number out of range");
        if (!flt) {
            char * ep = nullptr;
            if (!neg) {
                errno = 0;
                unsigned long long parsed = std::strtoull(tok.c_str(), &ep, 10);
                out.is_u64 = (errno != ERANGE && ep && *ep == '\0');
                if (out.is_u64) {
                    out.u64 = static_cast<uint64_t>(parsed);
                    if (out.u64 <= static_cast<uint64_t>(std::numeric_limits<int64_t>::max())) {
                        out.i64 = static_cast<int64_t>(out.u64);
                        out.is_i64 = true;
                    }
                }
            } else {
                errno = 0;
                long long parsed = std::strtoll(tok.c_str(), &ep, 10);
                out.is_i64 = (errno != ERANGE && ep && *ep == '\0');
                if (out.is_i64) out.i64 = static_cast<int64_t>(parsed);
            }
        }
        return true;
    }
    bool parse_val(Value & out, int depth) {
        if (depth > 64) return fail("JSON nesting too deep");
        ws();
        if (p >= end) return fail("unexpected end of JSON");
        char c = *p;
        if (c == '"') { out.type = Value::Str; return parse_str(out.str); }
        if (c == '-' || (c >= '0' && c <= '9')) return parse_num(out);
        if (end - p >= 4 && std::memcmp(p, "true", 4) == 0) {
            p += 4; out.type = Value::Bool; out.b = true; return true;
        }
        if (end - p >= 5 && std::memcmp(p, "false", 5) == 0) {
            p += 5; out.type = Value::Bool; out.b = false; return true;
        }
        if (end - p >= 4 && std::memcmp(p, "null", 4) == 0) {
            p += 4; out.type = Value::Null; return true;
        }
        if (c == '[') {
            ++p; out.type = Value::Arr; ws();
            if (p < end && *p == ']') { ++p; return true; }
            for (;;) {
                Value elem;
                if (!parse_val(elem, depth + 1)) return false;
                out.arr.push_back(std::move(elem));
                ws();
                if (p < end && *p == ',') { ++p; continue; }
                if (p < end && *p == ']') { ++p; return true; }
                return fail("expected ',' or ']'");
            }
        }
        if (c == '{') {
            ++p; out.type = Value::Obj; ws();
            if (p < end && *p == '}') { ++p; return true; }
            for (;;) {
                ws();
                std::string k;
                if (!parse_str(k)) return false;
                ws();
                if (p >= end || *p != ':') return fail("expected ':'");
                ++p;
                Value v;
                if (!parse_val(v, depth + 1)) return false;
                out.obj[std::move(k)] = std::move(v);
                ws();
                if (p < end && *p == ',') { ++p; continue; }
                if (p < end && *p == '}') { ++p; return true; }
                return fail("expected ',' or '}'");
            }
        }
        return fail("unexpected token");
    }
};

inline bool parse(const std::string & s, Value & out, std::string & err) {
    Parser parser{s.data(), s.data() + s.size(), ""};
    if (!parser.parse_val(out, 0)) { err = parser.err; return false; }
    parser.ws();
    if (parser.p != parser.end) { err = "trailing characters"; return false; }
    return true;
}

inline std::string quote(const std::string & s) {
    std::string out = "\"";
    out.reserve(s.size() + 2);
    for (char ch : s) {
        unsigned char c = static_cast<unsigned char>(ch);
        switch (c) {
            case '"': out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\b': out += "\\b"; break;
            case '\f': out += "\\f"; break;
            case '\n': out += "\\n"; break;
            case '\r': out += "\\r"; break;
            case '\t': out += "\\t"; break;
            default:
                if (c < 0x20) {
                    char buf[8];
                    std::snprintf(buf, sizeof(buf), "\\u%04x", static_cast<unsigned>(c));
                    out += buf;
                } else {
                    out.push_back(ch);
                }
        }
    }
    out.push_back('"');
    return out;
}

inline std::string format_num(double v) {
    if (!std::isfinite(v)) return "0";
    char buf[48];
    std::snprintf(buf, sizeof(buf), "%.6f", v);
    if (char * dot = std::strchr(buf, '.')) {
        char * end = buf + std::strlen(buf) - 1;
        while (end > dot && *end == '0') *end-- = '\0';
        if (end == dot) *end = '\0';
    }
    return std::strcmp(buf, "-0") == 0 ? "0" : std::string(buf);
}

inline std::string format_id(const Value * id) {
    if (!id || id->type == Value::Null) return "null";
    if (id->type == Value::Str) return quote(id->str);
    if (id->type == Value::Num) {
        if (id->is_u64) return std::to_string(id->u64);
        if (id->is_i64) return std::to_string(id->i64);
        return format_num(id->num);
    }
    return "null";
}

}  // namespace json_lite
