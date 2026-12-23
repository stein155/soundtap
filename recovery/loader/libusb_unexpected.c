/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/*
 * The libusb calls of the loader that the stages under test never make, for test_stage. Each
 * fails the test with its name. In a file of their own: compiled in with the loader, they would
 * let the compiler and cppcheck drop or misread the loader code after them.
 */
/* cppcheck-suppress-file constParameterPointer ; the parameters are libusb.h's */
#include <libusb.h>

#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

static _Noreturn void
fake_unexpected(const char *name)
{
	fprintf(stderr, "test_stage: the loader called %s, which has no fake\n", name);
	exit(1);
}

#define UNEXPECTED(type, name, ...) type name(__VA_ARGS__) { fake_unexpected(#name); }
#pragma GCC diagnostic push
#pragma GCC diagnostic ignored "-Wunused-parameter"
UNEXPECTED(struct libusb_transfer *, libusb_alloc_transfer, int iso_packets)
UNEXPECTED(int, libusb_cancel_transfer, struct libusb_transfer *transfer)
UNEXPECTED(int, libusb_claim_interface, libusb_device_handle *handle, int interface_number)
UNEXPECTED(void, libusb_close, libusb_device_handle *handle)
UNEXPECTED(int, libusb_control_transfer, libusb_device_handle *handle, uint8_t request_type,
	uint8_t request, uint16_t value, uint16_t index, unsigned char *data, uint16_t length,
	unsigned int timeout)
UNEXPECTED(void, libusb_free_transfer, struct libusb_transfer *transfer)
UNEXPECTED(int, libusb_get_configuration, libusb_device_handle *handle, int *config)
UNEXPECTED(int, libusb_has_capability, uint32_t capability)
UNEXPECTED(void, libusb_hotplug_deregister_callback, libusb_context *ctx,
	libusb_hotplug_callback_handle callback_handle)
UNEXPECTED(int, libusb_hotplug_register_callback, libusb_context *ctx, int events, int flags,
	int vendor_id, int product_id, int dev_class, libusb_hotplug_callback_fn cb_fn,
	void *user_data, libusb_hotplug_callback_handle *callback_handle)
UNEXPECTED(int, libusb_release_interface, libusb_device_handle *handle, int interface_number)
UNEXPECTED(int, libusb_set_auto_detach_kernel_driver, libusb_device_handle *handle, int enable)
UNEXPECTED(int, libusb_set_configuration, libusb_device_handle *handle, int configuration)
UNEXPECTED(int, libusb_set_interface_alt_setting, libusb_device_handle *handle,
	int interface_number, int alternate_setting)
UNEXPECTED(int, libusb_submit_transfer, struct libusb_transfer *transfer)
#pragma GCC diagnostic pop
