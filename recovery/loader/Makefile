# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

CC ?= cc
PKG_CONFIG ?= pkg-config
CFLAGS ?= -O2
CFLAGS += -std=c11 -Wall -Wextra -Wpedantic -Werror
CPPFLAGS += $(shell $(PKG_CONFIG) --cflags libusb-1.0)
LIBUSB_LIBS := $(shell $(PKG_CONFIG) --libs libusb-1.0)
CC_TARGETS_APPLE := $(shell $(CC) -dM -E -x c /dev/null 2>/dev/null | grep -c '__APPLE__')
ifeq ($(CC_TARGETS_APPLE),0)
CPPFLAGS += $(shell $(PKG_CONFIG) --cflags openssl)
LDLIBS += $(shell $(PKG_CONFIG) --libs openssl)
endif

.PHONY: all clean test

all: rom-usb-loader

rom-usb-loader: rom-usb-loader.o protocol.o
	$(CC) $(LDFLAGS) -o $@ $^ $(LDLIBS) $(LIBUSB_LIBS)

test_protocol: test_protocol.o protocol.o
	$(CC) $(LDFLAGS) -o $@ $^

# No libusb: test_stage.c fakes every call, so a new one fails the link. At -O0, as -O2 would
# drop the loader code after a fake that cannot succeed, and a new call there with it.
test_stage.o: CFLAGS += -O0
test_stage.o: rom-usb-loader.c
test_stage: test_stage.o libusb_unexpected.o protocol.o
	$(CC) $(LDFLAGS) -o $@ $^ $(LDLIBS)

test: rom-usb-loader test_protocol test_stage
	./test_protocol
	./test_stage
	./test_loader.sh ./rom-usb-loader
	sh ./test_udev_rules.sh

clean:
	rm -f rom-usb-loader test_protocol test_stage *.o *.plist
