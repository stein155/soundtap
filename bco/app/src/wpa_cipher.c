/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* Part of wpa.c (one translation unit, see there): the ciphers. RC4 for WPA's group key, AES-128
 * for RFC 3394 key unwrap, and AES-CMAC (RFC 4493) for PMF. */

/* ============================ RC4 ============================ */
void wpa_rc4_skip(const uint8_t *key, unsigned klen, unsigned skip, uint8_t *buf, unsigned n)
{
    uint8_t st[256];
    unsigned i, j = 0;
    for (i = 0; i < 256; i++)
        st[i] = (uint8_t)i;
    for (i = 0; i < 256; i++) {
        uint8_t t = st[i];
        j = (j + t + key[i % klen]) & 0xff;
        st[i] = st[j], st[j] = t;
    }
    i = j = 0;
    for (unsigned k = 0; k < skip + n; k++) {
        uint8_t t;
        i = (i + 1) & 0xff;
        t = st[i];
        j = (j + t) & 0xff;
        st[i] = st[j], st[j] = t;
        if (k >= skip)
            buf[k - skip] ^= st[(st[i] + t) & 0xff];
    }
}

/* ============================ AES-128 decrypt (for RFC 3394 unwrap) ============================ */
static const uint8_t sbox[256] = {
    0x63, 0x7c, 0x77, 0x7b, 0xf2, 0x6b, 0x6f, 0xc5, 0x30, 0x01, 0x67, 0x2b, 0xfe, 0xd7, 0xab, 0x76,
    0xca, 0x82, 0xc9, 0x7d, 0xfa, 0x59, 0x47, 0xf0, 0xad, 0xd4, 0xa2, 0xaf, 0x9c, 0xa4, 0x72, 0xc0,
    0xb7, 0xfd, 0x93, 0x26, 0x36, 0x3f, 0xf7, 0xcc, 0x34, 0xa5, 0xe5, 0xf1, 0x71, 0xd8, 0x31, 0x15,
    0x04, 0xc7, 0x23, 0xc3, 0x18, 0x96, 0x05, 0x9a, 0x07, 0x12, 0x80, 0xe2, 0xeb, 0x27, 0xb2, 0x75,
    0x09, 0x83, 0x2c, 0x1a, 0x1b, 0x6e, 0x5a, 0xa0, 0x52, 0x3b, 0xd6, 0xb3, 0x29, 0xe3, 0x2f, 0x84,
    0x53, 0xd1, 0x00, 0xed, 0x20, 0xfc, 0xb1, 0x5b, 0x6a, 0xcb, 0xbe, 0x39, 0x4a, 0x4c, 0x58, 0xcf,
    0xd0, 0xef, 0xaa, 0xfb, 0x43, 0x4d, 0x33, 0x85, 0x45, 0xf9, 0x02, 0x7f, 0x50, 0x3c, 0x9f, 0xa8,
    0x51, 0xa3, 0x40, 0x8f, 0x92, 0x9d, 0x38, 0xf5, 0xbc, 0xb6, 0xda, 0x21, 0x10, 0xff, 0xf3, 0xd2,
    0xcd, 0x0c, 0x13, 0xec, 0x5f, 0x97, 0x44, 0x17, 0xc4, 0xa7, 0x7e, 0x3d, 0x64, 0x5d, 0x19, 0x73,
    0x60, 0x81, 0x4f, 0xdc, 0x22, 0x2a, 0x90, 0x88, 0x46, 0xee, 0xb8, 0x14, 0xde, 0x5e, 0x0b, 0xdb,
    0xe0, 0x32, 0x3a, 0x0a, 0x49, 0x06, 0x24, 0x5c, 0xc2, 0xd3, 0xac, 0x62, 0x91, 0x95, 0xe4, 0x79,
    0xe7, 0xc8, 0x37, 0x6d, 0x8d, 0xd5, 0x4e, 0xa9, 0x6c, 0x56, 0xf4, 0xea, 0x65, 0x7a, 0xae, 0x08,
    0xba, 0x78, 0x25, 0x2e, 0x1c, 0xa6, 0xb4, 0xc6, 0xe8, 0xdd, 0x74, 0x1f, 0x4b, 0xbd, 0x8b, 0x8a,
    0x70, 0x3e, 0xb5, 0x66, 0x48, 0x03, 0xf6, 0x0e, 0x61, 0x35, 0x57, 0xb9, 0x86, 0xc1, 0x1d, 0x9e,
    0xe1, 0xf8, 0x98, 0x11, 0x69, 0xd9, 0x8e, 0x94, 0x9b, 0x1e, 0x87, 0xe9, 0xce, 0x55, 0x28, 0xdf,
    0x8c, 0xa1, 0x89, 0x0d, 0xbf, 0xe6, 0x42, 0x68, 0x41, 0x99, 0x2d, 0x0f, 0xb0, 0x54, 0xbb, 0x16};
uint8_t wpa_aes_sbox(unsigned i)
{
    return sbox[i & 0xff];
}

static uint8_t inv_sbox[256];
static int inv_ready;
static uint8_t xtime(uint8_t x) { return (uint8_t)((x << 1) ^ ((x >> 7) * 0x1b)); }
static uint8_t mul(uint8_t a, uint8_t b)
{
    uint8_t p = 0;
    while (b) {
        if (b & 1)
            p ^= a;
        a = xtime(a);
        b >>= 1;
    }
    return p;
}
static void aes128_expand(const uint8_t key[16], uint8_t rk[176])
{
    static const uint8_t rcon[10] = {1, 2, 4, 8, 16, 32, 64, 128, 0x1b, 0x36};
    unsigned i;
    cp(rk, key, 16);
    for (i = 16; i < 176; i += 4) {
        uint8_t t[4];
        cp(t, rk + i - 4, 4);
        if (i % 16 == 0) {
            uint8_t tmp = t[0];
            t[0] = (uint8_t)(sbox[t[1]] ^ rcon[i / 16 - 1]);
            t[1] = sbox[t[2]], t[2] = sbox[t[3]], t[3] = sbox[tmp];
        }
        rk[i] = rk[i - 16] ^ t[0], rk[i + 1] = rk[i - 15] ^ t[1];
        rk[i + 2] = rk[i - 14] ^ t[2], rk[i + 3] = rk[i - 13] ^ t[3];
    }
}
void wpa_aes128_dec(const uint8_t key[16], const uint8_t in[16], uint8_t out[16])
{
    uint8_t rk[176], s[16];
    unsigned round, i;
    if (!inv_ready) {
        for (i = 0; i < 256; i++)
            inv_sbox[sbox[i]] = (uint8_t)i;
        inv_ready = 1;
    }
    aes128_expand(key, rk);
    cp(s, in, 16);
    for (i = 0; i < 16; i++)
        s[i] ^= rk[160 + i]; /* AddRoundKey(10) */
    for (round = 9; round >= 1; round--) {
        uint8_t t[16];
        /* InvShiftRows + InvSubBytes */
        static const uint8_t isr[16] = {0, 13, 10, 7, 4, 1, 14, 11, 8, 5, 2, 15, 12, 9, 6, 3};
        for (i = 0; i < 16; i++)
            t[i] = inv_sbox[s[isr[i]]];
        for (i = 0; i < 16; i++)
            t[i] ^= rk[round * 16 + i]; /* AddRoundKey */
        /* InvMixColumns */
        for (i = 0; i < 16; i += 4) {
            uint8_t a0 = t[i], a1 = t[i + 1], a2 = t[i + 2], a3 = t[i + 3];
            s[i] = mul(a0, 14) ^ mul(a1, 11) ^ mul(a2, 13) ^ mul(a3, 9);
            s[i + 1] = mul(a0, 9) ^ mul(a1, 14) ^ mul(a2, 11) ^ mul(a3, 13);
            s[i + 2] = mul(a0, 13) ^ mul(a1, 9) ^ mul(a2, 14) ^ mul(a3, 11);
            s[i + 3] = mul(a0, 11) ^ mul(a1, 13) ^ mul(a2, 9) ^ mul(a3, 14);
        }
    }
    {
        static const uint8_t isr[16] = {0, 13, 10, 7, 4, 1, 14, 11, 8, 5, 2, 15, 12, 9, 6, 3};
        uint8_t t[16];
        for (i = 0; i < 16; i++)
            t[i] = inv_sbox[s[isr[i]]];
        for (i = 0; i < 16; i++)
            out[i] = t[i] ^ rk[i]; /* AddRoundKey(0) */
    }
}

int wpa_aes_unwrap(const uint8_t kek[16], unsigned n, const uint8_t *cipher, uint8_t *plain)
{
    uint8_t a[8], b[16];
    unsigned i, j;
    int round;
    static const uint8_t iv[8] = {0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6, 0xa6};
    cp(a, cipher, 8);
    cp(plain, cipher + 8, n * 8);
    for (round = 5; round >= 0; round--) {
        for (i = n; i >= 1; i--) {
            uint64_t t = (uint64_t)n * (unsigned)round + i;
            for (j = 0; j < 8; j++)
                a[j] ^= (uint8_t)(t >> (56 - 8 * j));
            cp(b, a, 8);
            cp(b + 8, plain + (i - 1) * 8, 8);
            wpa_aes128_dec(kek, b, b);
            cp(a, b, 8);
            cp(plain + (i - 1) * 8, b + 8, 8);
        }
    }
    return eq(a, iv, 8);
}

/* ============================ AES-128 encrypt, AES-CMAC (RFC 4493) ============================ */
/* For PMF (ADR 0136): CCMP of the management frames the app protects itself, BIP's MIC, and the
 * EAPOL-Key MIC under the SHA-256 AKMs. */
void wpa_aes128_enc(const uint8_t key[16], const uint8_t in[16], uint8_t out[16])
{
    static const uint8_t sr[16] = {0, 5, 10, 15, 4, 9, 14, 3, 8, 13, 2, 7, 12, 1, 6, 11};
    uint8_t rk[176], st[16], t[16];
    unsigned round, i;
    aes128_expand(key, rk);
    for (i = 0; i < 16; i++)
        st[i] = in[i] ^ rk[i];
    for (round = 1; round <= 10; round++) {
        for (i = 0; i < 16; i++)
            t[i] = sbox[st[sr[i]]];
        for (i = 0; round < 10 && i < 16; i += 4) {
            uint8_t a0 = t[i], a1 = t[i + 1], a2 = t[i + 2], a3 = t[i + 3];
            t[i] = xtime(a0) ^ xtime(a1) ^ a1 ^ a2 ^ a3;
            t[i + 1] = a0 ^ xtime(a1) ^ xtime(a2) ^ a2 ^ a3;
            t[i + 2] = a0 ^ a1 ^ xtime(a2) ^ xtime(a3) ^ a3;
            t[i + 3] = xtime(a0) ^ a0 ^ a1 ^ a2 ^ xtime(a3);
        }
        for (i = 0; i < 16; i++)
            st[i] = t[i] ^ rk[round * 16 + i];
    }
    cp(out, st, 16);
}

static void cmac_double(uint8_t b[16])
{
    uint8_t carry = b[0] >> 7;
    for (unsigned i = 0; i < 15; i++)
        b[i] = (uint8_t)(b[i] << 1 | b[i + 1] >> 7);
    b[15] = (uint8_t)(b[15] << 1 ^ (carry ? 0x87 : 0));
}

void wpa_cmac(const uint8_t key[16], const uint8_t *msg, size_t len, uint8_t mac[16])
{
    uint8_t l[16], x[16], y[16];
    size_t blocks = len ? (len + 15) / 16 : 1, i, j;
    int whole = len && len % 16 == 0;
    zero(l, 16);
    wpa_aes128_enc(key, l, l);
    cmac_double(l);          /* K1 */
    if (!whole)
        cmac_double(l);      /* K2 */
    zero(x, 16);
    for (i = 0; i < blocks; i++) {
        size_t off = i * 16, n = len - off < 16 ? len - off : 16;
        for (j = 0; j < 16; j++)
            y[j] = j < n ? msg[off + j] : (j == n ? 0x80 : 0);
        if (i == blocks - 1)
            for (j = 0; j < 16; j++)
                y[j] ^= l[j];
        for (j = 0; j < 16; j++)
            x[j] ^= y[j];
        wpa_aes128_enc(key, x, x);
    }
    cp(mac, x, 16);
}
