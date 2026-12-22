/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* Part of wpa.c (one translation unit, see there): the hashes and what is built on them. SHA-1,
 * HMAC-SHA1, the PRF and PBKDF2 of WPA2-PSK; SHA-256, HMAC-SHA256 and the 802.11 KDF of PSK-SHA256;
 * MD5 and HMAC-MD5 for WPA's TKIP MIC. */

/* ============================ SHA-1 (RFC 3174) ============================ */
struct sha1 {
    uint32_t h[5];
    uint64_t len;
    uint8_t buf[64];
    unsigned n;
};
static uint32_t rol(uint32_t v, unsigned s) { return (v << s) | (v >> (32 - s)); }
static void sha1_block(struct sha1 *c, const uint8_t *p)
{
    uint32_t w[80], a, b, d, e;
    unsigned i;
    for (i = 0; i < 16; i++)
        w[i] = (uint32_t)p[4 * i] << 24 | (uint32_t)p[4 * i + 1] << 16 |
               (uint32_t)p[4 * i + 2] << 8 | p[4 * i + 3];
    for (i = 16; i < 80; i++)
        w[i] = rol(w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16], 1);
    a = c->h[0], b = c->h[1], d = c->h[2], e = c->h[3];
    {
        uint32_t cc = c->h[4];
        for (i = 0; i < 80; i++) {
            uint32_t f, k;
            if (i < 20)
                f = (b & d) | (~b & e), k = 0x5a827999;
            else if (i < 40)
                f = b ^ d ^ e, k = 0x6ed9eba1;
            else if (i < 60)
                f = (b & d) | (b & e) | (d & e), k = 0x8f1bbcdc;
            else
                f = b ^ d ^ e, k = 0xca62c1d6;
            uint32_t t = rol(a, 5) + f + cc + k + w[i];
            cc = e, e = d, d = rol(b, 30), b = a, a = t;
        }
        c->h[0] += a, c->h[1] += b, c->h[2] += d, c->h[3] += e, c->h[4] += cc;
    }
}
static void sha1_init(struct sha1 *c)
{
    c->h[0] = 0x67452301, c->h[1] = 0xefcdab89, c->h[2] = 0x98badcfe;
    c->h[3] = 0x10325476, c->h[4] = 0xc3d2e1f0;
    c->len = 0, c->n = 0;
}
static void sha1_update(struct sha1 *c, const uint8_t *p, size_t n)
{
    c->len += (uint64_t)n * 8;
    while (n) {
        unsigned r = 64 - c->n, k = n < r ? (unsigned)n : r;
        cp(c->buf + c->n, p, k);
        c->n += k, p += k, n -= k;
        if (c->n == 64)
            sha1_block(c, c->buf), c->n = 0;
    }
}
static void sha1_final(struct sha1 *c, uint8_t out[20])
{
    uint64_t bits = c->len;
    uint8_t pad = 0x80;
    unsigned i;
    sha1_update(c, &pad, 1);
    pad = 0;
    while (c->n != 56)
        sha1_update(c, &pad, 1);
    for (i = 0; i < 8; i++) {
        uint8_t b = (uint8_t)(bits >> (56 - 8 * i));
        sha1_update(c, &b, 1);
    }
    for (i = 0; i < 5; i++) {
        out[4 * i] = (uint8_t)(c->h[i] >> 24), out[4 * i + 1] = (uint8_t)(c->h[i] >> 16);
        out[4 * i + 2] = (uint8_t)(c->h[i] >> 8), out[4 * i + 3] = (uint8_t)c->h[i];
    }
}
void wpa_sha1(const uint8_t *msg, size_t len, uint8_t out[20])
{
    struct sha1 c;
    sha1_init(&c);
    sha1_update(&c, msg, len);
    sha1_final(&c, out);
}

/* ============================ HMAC-SHA1 (RFC 2104) ============================ */
void wpa_hmac_sha1(const uint8_t *key, size_t key_len, const uint8_t *data, size_t data_len,
                   uint8_t out[20])
{
    uint8_t k[64], ipad[64], opad[64], inner[20];
    struct sha1 c;
    unsigned i;
    zero(k, 64);
    if (key_len > 64) {
        wpa_sha1(key, key_len, k); /* keys longer than the block get hashed first */
    } else {
        cp(k, key, key_len);
    }
    for (i = 0; i < 64; i++)
        ipad[i] = k[i] ^ 0x36, opad[i] = k[i] ^ 0x5c;
    sha1_init(&c);
    sha1_update(&c, ipad, 64);
    sha1_update(&c, data, data_len);
    sha1_final(&c, inner);
    sha1_init(&c);
    sha1_update(&c, opad, 64);
    sha1_update(&c, inner, 20);
    sha1_final(&c, out);
}

void wpa_sha1_prf(const uint8_t *key, size_t key_len, const char *label, const uint8_t *data,
                  size_t data_len, uint8_t *out, size_t out_len)
{
    uint8_t buf[128], digest[20];
    size_t label_len = 0, pos = 0;
    unsigned char i = 0;
    while (label[label_len])
        label_len++;
    /* buf = label || 0x00 || data || i */
    cp(buf, (const uint8_t *)label, label_len);
    buf[label_len] = 0;
    cp(buf + label_len + 1, data, data_len);
    while (pos < out_len) {
        size_t need = out_len - pos;
        buf[label_len + 1 + data_len] = i;
        wpa_hmac_sha1(key, key_len, buf, label_len + 2 + data_len, digest);
        cp(out + pos, digest, need < 20 ? need : 20);
        pos += 20, i++;
    }
}

/* PBKDF2-HMAC-SHA1 for the WPA PMK: PMK = PBKDF2(passphrase, SSID, 4096, 32). Two 20-byte
 * blocks, truncated to 32. 4096 iterations each -- runs once per connect. */
void wpa_pbkdf2(const uint8_t *pass, size_t pass_len, const uint8_t *ssid, size_t ssid_len,
                uint8_t pmk[32])
{
    for (unsigned block = 1; block <= 2; block++) {
        uint8_t salt[36], u[20], t[20];
        size_t sl = ssid_len > 32 ? 32 : ssid_len;
        cp(salt, ssid, sl);
        salt[sl] = 0, salt[sl + 1] = 0, salt[sl + 2] = 0, salt[sl + 3] = (uint8_t)block;
        wpa_hmac_sha1(pass, pass_len, salt, sl + 4, u);
        cp(t, u, 20);
        for (unsigned c = 1; c < 4096; c++) {
            wpa_hmac_sha1(pass, pass_len, u, 20, u);
            for (unsigned i = 0; i < 20; i++)
                t[i] ^= u[i];
        }
        cp(pmk + (block - 1) * 20, t, block == 1 ? 20 : 12);
    }
}

/* ============================ SHA-256 (FIPS 180-4), HMAC-SHA256, KDF ============================ */
/* For the AKM with SHA-256 (PSK-SHA256, ADR 0136): the 802.11 KDF that derives the PTK. */
struct sha256 {
    uint32_t h[8];
    uint64_t len;
    uint8_t buf[64];
    unsigned n;
};
static uint32_t ror32(uint32_t v, unsigned s) { return (v >> s) | (v << (32 - s)); }
static void sha256_block(struct sha256 *c, const uint8_t *p)
{
    static const uint32_t k[64] = {
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
        0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
        0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
        0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
        0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
        0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
        0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2};
    uint32_t w[64], v[8];
    unsigned i;
    for (i = 0; i < 16; i++)
        w[i] = (uint32_t)p[4 * i] << 24 | (uint32_t)p[4 * i + 1] << 16 | (uint32_t)p[4 * i + 2] << 8 |
               p[4 * i + 3];
    for (i = 16; i < 64; i++) {
        uint32_t s0 = ror32(w[i - 15], 7) ^ ror32(w[i - 15], 18) ^ (w[i - 15] >> 3);
        uint32_t s1 = ror32(w[i - 2], 17) ^ ror32(w[i - 2], 19) ^ (w[i - 2] >> 10);
        w[i] = w[i - 16] + s0 + w[i - 7] + s1;
    }
    for (i = 0; i < 8; i++)
        v[i] = c->h[i];
    for (i = 0; i < 64; i++) {
        uint32_t t1 = v[7] + (ror32(v[4], 6) ^ ror32(v[4], 11) ^ ror32(v[4], 25)) +
                      ((v[4] & v[5]) ^ (~v[4] & v[6])) + k[i] + w[i];
        uint32_t t2 = (ror32(v[0], 2) ^ ror32(v[0], 13) ^ ror32(v[0], 22)) +
                      ((v[0] & v[1]) ^ (v[0] & v[2]) ^ (v[1] & v[2]));
        v[7] = v[6], v[6] = v[5], v[5] = v[4], v[4] = v[3] + t1;
        v[3] = v[2], v[2] = v[1], v[1] = v[0], v[0] = t1 + t2;
    }
    for (i = 0; i < 8; i++)
        c->h[i] += v[i];
}
static void sha256_init(struct sha256 *c)
{
    static const uint32_t iv[8] = {0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
                                   0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19};
    for (unsigned i = 0; i < 8; i++)
        c->h[i] = iv[i];
    c->len = 0, c->n = 0;
}
static void sha256_update(struct sha256 *c, const uint8_t *p, size_t n)
{
    c->len += (uint64_t)n * 8;
    while (n) {
        unsigned r = 64 - c->n, k = n < r ? (unsigned)n : r;
        cp(c->buf + c->n, p, k);
        c->n += k, p += k, n -= k;
        if (c->n == 64)
            sha256_block(c, c->buf), c->n = 0;
    }
}
static void sha256_final(struct sha256 *c, uint8_t out[32])
{
    uint64_t bits = c->len;
    uint8_t pad = 0x80;
    unsigned i;
    sha256_update(c, &pad, 1);
    pad = 0;
    while (c->n != 56)
        sha256_update(c, &pad, 1);
    for (i = 0; i < 8; i++) {
        uint8_t b = (uint8_t)(bits >> (56 - 8 * i));
        sha256_update(c, &b, 1);
    }
    for (i = 0; i < 32; i++)
        out[i] = (uint8_t)(c->h[i / 4] >> (24 - 8 * (i % 4)));
}
void wpa_sha256(const uint8_t *msg, size_t len, uint8_t out[32])
{
    struct sha256 c;
    sha256_init(&c);
    sha256_update(&c, msg, len);
    sha256_final(&c, out);
}
/* HMAC-SHA256 over the concatenation of up to three parts (the KDF's counter, label and context
 * go in without being copied together). */
static void hmac_sha256_v(const uint8_t *key, size_t key_len, const uint8_t *const part[3], const size_t plen[3],
                          uint8_t out[32])
{
    uint8_t k[64], pad[64], inner[32];
    struct sha256 c;
    unsigned i;
    zero(k, 64);
    if (key_len > 64)
        wpa_sha256(key, key_len, k);
    else
        cp(k, key, key_len);
    for (i = 0; i < 64; i++)
        pad[i] = k[i] ^ 0x36;
    sha256_init(&c);
    sha256_update(&c, pad, 64);
    for (i = 0; i < 3; i++)
        if (plen[i])
            sha256_update(&c, part[i], plen[i]);
    sha256_final(&c, inner);
    for (i = 0; i < 64; i++)
        pad[i] = k[i] ^ 0x5c;
    sha256_init(&c);
    sha256_update(&c, pad, 64);
    sha256_update(&c, inner, 32);
    sha256_final(&c, out);
}
void wpa_hmac_sha256(const uint8_t *key, size_t key_len, const uint8_t *data, size_t data_len,
                     uint8_t out[32])
{
    const uint8_t *part[3] = {data, 0, 0};
    const size_t plen[3] = {data_len, 0, 0};
    hmac_sha256_v(key, key_len, part, plen, out);
}
/* IEEE 802.11-2020 12.7.1.6.2: HMAC-SHA256(K, i || label || context || length), i and length
 * (in bits) as little-endian u16, as many rounds as length needs. */
void wpa_kdf_sha256(const uint8_t *key, size_t key_len, const char *label, const uint8_t *ctx,
                    size_t ctx_len, uint8_t *out, size_t out_len)
{
    uint8_t buf[2 + 64 + 2], d[32];
    size_t label_len = 0, pos = 0;
    unsigned i = 1;
    while (label[label_len])
        label_len++;
    if (label_len > 64)
        return;
    cp(buf + 2, (const uint8_t *)label, label_len);
    for (; pos < out_len; i++, pos += 32) {
        const uint8_t *part[3];
        size_t plen[3];
        uint8_t len[2] = {(uint8_t)(out_len * 8), (uint8_t)(out_len * 8 >> 8)};
        buf[0] = (uint8_t)i, buf[1] = (uint8_t)(i >> 8);
        part[0] = buf, plen[0] = 2 + label_len;
        part[1] = ctx, plen[1] = ctx_len;
        part[2] = len, plen[2] = 2;
        hmac_sha256_v(key, key_len, part, plen, d);
        cp(out + pos, d, out_len - pos < 32 ? out_len - pos : 32);
    }
}

/* ============================ MD5 (RFC 1321), HMAC-MD5 (RFC 2104) ============================ */
/* Only for WPA's key descriptor version 1 (TKIP pairwise): its EAPOL-Key MIC is HMAC-MD5. */
struct md5 {
    uint32_t h[4];
    uint64_t len;
    uint8_t buf[64];
    unsigned n;
};
static void md5_block(struct md5 *c, const uint8_t *p)
{
    static const uint8_t r[64] = {7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22,
                                  5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20,
                                  4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23,
                                  6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21};
    static const uint32_t k[64] = {
        0xd76aa478, 0xe8c7b756, 0x242070db, 0xc1bdceee, 0xf57c0faf, 0x4787c62a, 0xa8304613, 0xfd469501,
        0x698098d8, 0x8b44f7af, 0xffff5bb1, 0x895cd7be, 0x6b901122, 0xfd987193, 0xa679438e, 0x49b40821,
        0xf61e2562, 0xc040b340, 0x265e5a51, 0xe9b6c7aa, 0xd62f105d, 0x02441453, 0xd8a1e681, 0xe7d3fbc8,
        0x21e1cde6, 0xc33707d6, 0xf4d50d87, 0x455a14ed, 0xa9e3e905, 0xfcefa3f8, 0x676f02d9, 0x8d2a4c8a,
        0xfffa3942, 0x8771f681, 0x6d9d6122, 0xfde5380c, 0xa4beea44, 0x4bdecfa9, 0xf6bb4b60, 0xbebfbc70,
        0x289b7ec6, 0xeaa127fa, 0xd4ef3085, 0x04881d05, 0xd9d4d039, 0xe6db99e5, 0x1fa27cf8, 0xc4ac5665,
        0xf4292244, 0x432aff97, 0xab9423a7, 0xfc93a039, 0x655b59c3, 0x8f0ccc92, 0xffeff47d, 0x85845dd1,
        0x6fa87e4f, 0xfe2ce6e0, 0xa3014314, 0x4e0811a1, 0xf7537e82, 0xbd3af235, 0x2ad7d2bb, 0xeb86d391};
    uint32_t w[16], a = c->h[0], b = c->h[1], cc = c->h[2], d = c->h[3];
    unsigned i;
    for (i = 0; i < 16; i++)
        w[i] = p[4 * i] | (uint32_t)p[4 * i + 1] << 8 | (uint32_t)p[4 * i + 2] << 16 |
               (uint32_t)p[4 * i + 3] << 24;
    for (i = 0; i < 64; i++) {
        uint32_t f, t;
        unsigned g;
        if (i < 16)
            f = (b & cc) | (~b & d), g = i;
        else if (i < 32)
            f = (d & b) | (~d & cc), g = (5 * i + 1) & 15;
        else if (i < 48)
            f = b ^ cc ^ d, g = (3 * i + 5) & 15;
        else
            f = cc ^ (b | ~d), g = (7 * i) & 15;
        t = d, d = cc, cc = b;
        b = b + rol(a + f + k[i] + w[g], r[i]);
        a = t;
    }
    c->h[0] += a, c->h[1] += b, c->h[2] += cc, c->h[3] += d;
}
static void md5_init(struct md5 *c)
{
    c->h[0] = 0x67452301, c->h[1] = 0xefcdab89, c->h[2] = 0x98badcfe, c->h[3] = 0x10325476;
    c->len = 0, c->n = 0;
}
static void md5_update(struct md5 *c, const uint8_t *p, size_t n)
{
    c->len += (uint64_t)n * 8;
    while (n) {
        unsigned r = 64 - c->n, k = n < r ? (unsigned)n : r;
        cp(c->buf + c->n, p, k);
        c->n += k, p += k, n -= k;
        if (c->n == 64)
            md5_block(c, c->buf), c->n = 0;
    }
}
static void md5_final(struct md5 *c, uint8_t out[16])
{
    uint64_t bits = c->len;
    uint8_t pad = 0x80;
    unsigned i;
    md5_update(c, &pad, 1);
    pad = 0;
    while (c->n != 56)
        md5_update(c, &pad, 1);
    for (i = 0; i < 8; i++) {
        uint8_t b = (uint8_t)(bits >> (8 * i));
        md5_update(c, &b, 1);
    }
    for (i = 0; i < 16; i++)
        out[i] = (uint8_t)(c->h[i / 4] >> (8 * (i % 4)));
}
void wpa_md5(const uint8_t *msg, size_t len, uint8_t out[16])
{
    struct md5 c;
    md5_init(&c);
    md5_update(&c, msg, len);
    md5_final(&c, out);
}
void wpa_hmac_md5(const uint8_t *key, size_t key_len, const uint8_t *data, size_t data_len,
                  uint8_t out[16])
{
    uint8_t k[64], pad[64], inner[16];
    struct md5 c;
    unsigned i;
    zero(k, 64);
    if (key_len > 64)
        wpa_md5(key, key_len, k);
    else
        cp(k, key, key_len);
    for (i = 0; i < 64; i++)
        pad[i] = k[i] ^ 0x36;
    md5_init(&c);
    md5_update(&c, pad, 64);
    md5_update(&c, data, data_len);
    md5_final(&c, inner);
    for (i = 0; i < 64; i++)
        pad[i] = k[i] ^ 0x5c;
    md5_init(&c);
    md5_update(&c, pad, 64);
    md5_update(&c, inner, 16);
    md5_final(&c, out);
}
