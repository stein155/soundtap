/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* libFuzzer harness for what the installer reads from stock's updater: the framed protobuf
 * messages (swupdate.c) and the .stu module chain inside them (installer.c), in the build
 * that verifies and writes nothing. The fuzz workflow builds and runs it:
 *
 *   clang -g -O1 -fsanitize=fuzzer,address,undefined -fno-sanitize-recover=undefined -o installer_fuzz \
 *       os/tests/installer/fuzz/installer_fuzz.c os/installer/module/swupdate.c
 *   ./installer_fuzz -close_fd_mask=2 -max_len=65536 corpus/
 *
 * The first byte picks what the rest is. Even: the bytes stock sends, as they are: a start
 * message, then answers to data requests. Odd: a .stu, which the harness seals (every module's
 * CRCs, as far as the chain can be walked) and hands over in data responses of a size the
 * same byte picks, so the fuzzer reaches what lies behind the CRCs.
 */
#include <poll.h>
#include <pthread.h>
#include <stddef.h>
#include <stdint.h>

#define main installer_main
#include "../../../installer/module/installer.c"
#undef main

struct feed {
    int fd;
    const unsigned char *bytes;
    size_t len;
};

/* Stock's side of the link: writes the input, reads and drops every request, until the
 * installer closes its end. */
static void *feed_link(void *arg)
{
    struct feed *feed = arg;
    size_t sent = 0;
    unsigned char dropped[4096];
    for (;;) {
        struct pollfd pfd = {feed->fd, POLLIN | (sent < feed->len ? POLLOUT : 0), 0};
        if (poll(&pfd, 1, -1) < 0) {
            if (errno == EINTR) continue;
            break;
        }
        if (pfd.revents & POLLIN) {
            ssize_t got = read(feed->fd, dropped, sizeof dropped);
            if (got < 0 && errno == EINTR) continue;
            if (got <= 0) break;
        } else if (pfd.revents & (POLLERR | POLLHUP)) {
            break;
        }
        if (sent < feed->len && (pfd.revents & POLLOUT)) {
            ssize_t n = send(feed->fd, feed->bytes + sent, feed->len - sent, MSG_NOSIGNAL | MSG_DONTWAIT);
            if (n > 0) sent += (size_t)n;
            if (sent == feed->len) shutdown(feed->fd, SHUT_WR);
        }
    }
    return NULL;
}

static void put_be32(unsigned char *out, unsigned value)
{
    out[0] = value >> 24; out[1] = value >> 16; out[2] = value >> 8; out[3] = value;
}

/* Give every module the two CRCs its header carries, walking the chain as consume_chain does. */
static void seal(unsigned char *stu, size_t len)
{
    size_t header = 0;
    while (header + STU_HDR <= len) {
        size_t size = be32(stu + header + STU_SIZE_OFF);
        if (size <= STU_OVERLAP || size > len - header - STU_HDR) break;
        put_be32(stu + header + STU_IMGCRC_OFF, swu_crc32(0, stu + header + STU_HDR, (int)size));
        put_be32(stu + header + STU_HDRCRC_OFF,
                 swu_crc32(0, stu + header + STU_OVERLAP, STU_HDRCRC_OFF - STU_OVERLAP));
        header += STU_HDR + size - STU_OVERLAP;
    }
}

/* One data response: the envelope stock sends for request `sequence`, carrying `len` bytes;
 * without data it is the end of the stream. Returns the frame's length. */
static size_t data_response(unsigned char *out, unsigned sequence, const unsigned char *data, int len)
{
    unsigned char contents[CHUNK + 32];
    int c = swu_put_field_varint(contents, 1, (unsigned long long)len);
    if (len > 0) {
        c += swu_put_varint(contents + c, 2 << 3 | 2);
        c += swu_put_varint(contents + c, (unsigned long long)len);
        memcpy(contents + c, data, (size_t)len);
        c += len;
    } else {
        c += swu_put_field_varint(contents + c, 3, 1);
    }
    int n = 4;
    n += swu_put_field_varint(out + n, 1, SWU_EVENT_RESPONSE);
    n += swu_put_field_varint(out + n, 3, SWU_MSG_DATA);
    n += swu_put_varint(out + n, 6 << 3 | 2);
    n += swu_put_varint(out + n, (unsigned long long)c);
    memcpy(out + n, contents, (size_t)c);
    n += c;
    n += swu_put_field_varint(out + n, 7, sequence);
    put_be32(out, (unsigned)n - 4);
    return (size_t)n;
}

int LLVMFuzzerTestOneInput(const uint8_t *data, size_t size) /* cppcheck-suppress unusedFunction ; libFuzzer calls it */
{
    (void)installer_main; /* the installer's main: here only what it reads with is run */
    if (size < 1) return 0;
    int as_package = data[0] & 1;
    int record = 1 + (data[0] >> 1) * (CHUNK / 127);
    if (record > CHUNK) record = CHUNK;
    data++;
    size--;

    unsigned char *wire = NULL;
    size_t wire_len = size;
    if (as_package) {
        unsigned char *stu = malloc(size + 1);
        /* Every record costs a frame of at most 64 bytes around it, and one ends the stream. */
        wire = malloc(size + (size / (size_t)record + 2) * 64);
        if (!stu || !wire) abort();
        memcpy(stu, data, size);
        seal(stu, size);
        wire_len = 0;
        unsigned sequence = 2; /* puller_init starts at 1 and counts up before each request */
        for (size_t at = 0; at < size; at += (size_t)record) {
            int take = size - at < (size_t)record ? (int)(size - at) : record;
            wire_len += data_response(wire + wire_len, sequence++, stu + at, take);
        }
        wire_len += data_response(wire + wire_len, sequence, NULL, 0);
        free(stu);
    }

    int pair[2];
    if (socketpair(AF_UNIX, SOCK_STREAM, 0, pair) != 0) abort();
    struct feed feed = {pair[1], as_package ? wire : data, wire_len};
    pthread_t stock;
    if (pthread_create(&stock, NULL, feed_link, &feed) != 0) abort();

    struct swu_link link = {-1, pair[0]};
    unsigned long long declared = size;
    int started = 1;
    if (!as_package) {
        struct swu_message message;
        struct swu_start start;
        started = swu_receive(&link, &message) >= 0 && message.message_id == SWU_MSG_START;
        if (started) {
            swu_parse_start(message.contents, message.contents_len, &start);
            declared = start.update_size;
        }
    }
    if (started) {
        static struct puller puller;
        static struct install install;
        memset(&install, 0, sizeof install);
        puller_init(&puller, &link, declared);
        consume_chain(&puller, &install, declared);
    }

    close(pair[0]);
    pthread_join(stock, NULL);
    close(pair[1]);
    free(wire);
    return 0;
}
