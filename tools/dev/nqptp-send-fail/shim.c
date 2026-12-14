// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors
//
// LD_PRELOAD shim for check.sh: while /tmp/fail-ptp exists, a sendto to NQPTP's control port
// (UDP 9000) fails with ENOBUFS, as the one at the end of a session did on the WLA.
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <dlfcn.h>
#include <errno.h>
#include <netinet/in.h>
#include <sys/socket.h>
#include <unistd.h>

// cppcheck-suppress unusedFunction ; the dynamic linker calls it, not this file
ssize_t sendto(int fd, const void *buf, size_t len, int flags, const struct sockaddr *to,
               socklen_t tolen) {
  static ssize_t (*real)(int, const void *, size_t, int, const struct sockaddr *, socklen_t);
  if (!real)
    real = dlsym(RTLD_NEXT, "sendto");
  if (to && access("/tmp/fail-ptp", F_OK) == 0) {
    int port = 0;
    if (to->sa_family == AF_INET)
      port = ntohs(((const struct sockaddr_in *)to)->sin_port);
    else if (to->sa_family == AF_INET6)
      port = ntohs(((const struct sockaddr_in6 *)to)->sin6_port);
    if (port == 9000) {
      errno = ENOBUFS;
      return -1;
    }
  }
  return real(fd, buf, len, flags, to, tolen);
}
