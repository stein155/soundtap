/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/*
 * The loader is compiled in below with its USB bus and its clock swapped for fakes: the real
 * headers come first, then the libusb and time calls the hand-off makes are renamed to these.
 * The test does not link libusb: each other libusb call the loader makes has a fake in
 * libusb_unexpected.c that fails the test with its name, and a call the loader newly makes fails
 * the link, naming it. The hotplug calls are faked here, so a stage that newly uses hotplug
 * links and runs against the fake instead. serve_boot and serve_payload run with the steps they
 * take (a stage, the hand-off, U-Boot's watch) swapped for scripted fakes, each tested on its own
 * here as well.
 */
#define _POSIX_C_SOURCE 200809L
#ifdef __APPLE__
#define _DARWIN_C_SOURCE
#endif

#include <libusb.h>

#include <assert.h>
#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/types.h>
#include <time.h>

/*
 * A board's USB gadget, listed on the bus from `arrives_ms` on, at bus `bus`, port path `ports`,
 * with `configurations` configurations, the first of `interfaces` interfaces.
 */
struct fake_gadget {
	uint16_t product;
	uint8_t address;
	uint8_t bus;
	uint8_t ports[2];
	uint8_t configurations;
	uint8_t interfaces;
	uint64_t arrives_ms;
};

static const struct libusb_endpoint_descriptor status_endpoint = {
	.bEndpointAddress = LIBUSB_ENDPOINT_IN | 2,
	.bmAttributes = LIBUSB_TRANSFER_TYPE_INTERRUPT,
	.wMaxPacketSize = 16,
};
static const struct libusb_endpoint_descriptor data_endpoints[] = {
	{ .bEndpointAddress = LIBUSB_ENDPOINT_IN | 1,
	  .bmAttributes = LIBUSB_TRANSFER_TYPE_BULK, .wMaxPacketSize = 512 },
	{ .bEndpointAddress = 1, .bmAttributes = LIBUSB_TRANSFER_TYPE_BULK,
	  .wMaxPacketSize = 512 },
};
static const uint8_t union_descriptor[] = {
	5, 0x24, 0x00, 0x10, 0x01, 5, 0x24, 0x01, 0, 1,
	4, 0x24, 0x02, 0, 5, 0x24, 0x06, 0, 1,
};
static uint64_t fake_clock_ms = 1000000;
static struct fake_gadget fake_rom, fake_spl;
/* The one gadget the bus lists. */
static struct fake_gadget *fake_listed = &fake_spl;
static int fake_context;
static unsigned fake_device_scans, fake_event_pumps;
static int fake_bulk_rc;
static libusb_device_handle *fake_bulk_handle;
static unsigned char fake_bulk_endpoint;
static unsigned fake_bulk_timeout;

static libusb_device *
as_device(struct fake_gadget *gadget)
{
	return (libusb_device *)(void *)gadget;
}

static struct fake_gadget *
as_gadget(libusb_device *device)
{
	return (struct fake_gadget *)(void *)device;
}

static int
fake_clock_gettime(clockid_t clock_id, struct timespec *ts)
{
	(void)clock_id;
	ts->tv_sec = (time_t)(fake_clock_ms / 1000);
	ts->tv_nsec = (long)(fake_clock_ms % 1000) * 1000000L;
	return 0;
}

static int
fake_nanosleep(const struct timespec *request, const struct timespec *remaining)
{
	(void)remaining;
	fake_clock_ms += (uint64_t)request->tv_sec * 1000 + (uint64_t)request->tv_nsec / 1000000;
	return 0;
}

static int
fake_init(libusb_context **ctx)
{
	*ctx = (libusb_context *)(void *)&fake_context;
	return LIBUSB_SUCCESS;
}

static void
fake_exit(const libusb_context *ctx)
{
	(void)ctx;
}

static ssize_t
fake_get_device_list(const libusb_context *ctx, libusb_device ***list)
{
	static libusb_device *listed[1];

	(void)ctx;
	fake_device_scans++;
	listed[0] = as_device(fake_listed);
	*list = listed;
	return fake_clock_ms >= fake_listed->arrives_ms ? 1 : 0;
}

static void
fake_free_device_list(libusb_device *const *list, int unref)
{
	(void)list;
	(void)unref;
}

static int
fake_get_device_descriptor(libusb_device *device, struct libusb_device_descriptor *descriptor)
{
	memset(descriptor, 0, sizeof(*descriptor));
	descriptor->idVendor = 0x0451;
	descriptor->idProduct = as_gadget(device)->product;
	descriptor->bNumConfigurations = as_gadget(device)->configurations;
	return LIBUSB_SUCCESS;
}

static int
fake_get_config_descriptor(libusb_device *device, uint8_t index,
	struct libusb_config_descriptor **config)
{
	static struct libusb_config_descriptor first;
	/* A two-interface gadget is RNDIS, as the ROM's is. */
	static const struct libusb_interface_descriptor alts[] = {
		{ .bInterfaceNumber = 0, .bInterfaceClass = 0x02,
		  .bInterfaceSubClass = 0x02, .bInterfaceProtocol = 0xff,
		  .bNumEndpoints = 1, .endpoint = &status_endpoint,
		  .extra = union_descriptor, .extra_length = (int)sizeof(union_descriptor) },
		{ .bInterfaceNumber = 1, .bInterfaceClass = 0x0a, .bNumEndpoints = 2,
		  .endpoint = data_endpoints },
	};
	static const struct libusb_interface interfaces[] = {
		{ .altsetting = &alts[0], .num_altsetting = 1 },
		{ .altsetting = &alts[1], .num_altsetting = 1 },
	};

	(void)index;
	memset(&first, 0, sizeof(first));
	first.bConfigurationValue = 1;
	first.bNumInterfaces = as_gadget(device)->interfaces;
	if (first.bNumInterfaces == 2)
		first.interface = interfaces;
	*config = &first;
	return LIBUSB_SUCCESS;
}

static void
fake_free_config_descriptor(const struct libusb_config_descriptor *config)
{
	(void)config;
}

static uint8_t
fake_get_bus_number(libusb_device *device)
{
	return as_gadget(device)->bus;
}

static int
fake_get_port_numbers(libusb_device *device, uint8_t *ports, int length)
{
	const struct fake_gadget *gadget = as_gadget(device);

	if (length < (int)sizeof(gadget->ports))
		return LIBUSB_ERROR_OVERFLOW;
	memcpy(ports, gadget->ports, sizeof(gadget->ports));
	return (int)sizeof(gadget->ports);
}

static uint8_t
fake_get_device_address(libusb_device *device)
{
	return as_gadget(device)->address;
}

static libusb_device *
fake_ref_device(libusb_device *device)
{
	return device;
}

static void
fake_unref_device(const libusb_device *device)
{
	(void)device;
}

static int
fake_handle_events_timeout(const libusb_context *ctx, const struct timeval *timeout)
{
	(void)ctx;
	fake_event_pumps++;
	fake_clock_ms += (uint64_t)timeout->tv_sec * 1000 + (uint64_t)timeout->tv_usec / 1000;
	return LIBUSB_SUCCESS;
}

/* Access errors before udev's rule applies to the node, and whether the board is still there after them. */
static unsigned fake_open_access_errors, fake_opens;
static bool fake_open_succeeds;
static int fake_open_token;

/* After fake_open_access_errors access errors the node opens, or the board left the bus as it was opened. */
static int
fake_open(libusb_device *device, libusb_device_handle **handle)
{
	(void)device;
	*handle = NULL;
	if (fake_opens++ < fake_open_access_errors)
		return LIBUSB_ERROR_ACCESS;
	if (!fake_open_succeeds)
		return LIBUSB_ERROR_NO_DEVICE;
	*handle = (libusb_device_handle *)(void *)&fake_open_token;
	return LIBUSB_SUCCESS;
}

/* What rndis_open asks of a handle it got: the ROM's one configuration is active and its interfaces are free. */
static int
fake_set_auto_detach_kernel_driver(const libusb_device_handle *handle, int enable)
{
	assert(handle == (libusb_device_handle *)(void *)&fake_open_token && enable == 1);
	return LIBUSB_SUCCESS;
}

static int
fake_get_configuration(const libusb_device_handle *handle, int *config)
{
	assert(handle == (libusb_device_handle *)(void *)&fake_open_token);
	*config = 1;
	return LIBUSB_SUCCESS;
}

static unsigned fake_claims;

static int
fake_claim_interface(const libusb_device_handle *handle, int interface_number)
{
	assert(handle == (libusb_device_handle *)(void *)&fake_open_token && interface_number == (int)fake_claims);
	fake_claims++;
	return LIBUSB_SUCCESS;
}

/* A transfer that moves no data: an IN buffer comes back zeroed, fake_bulk_rc says how it ended. */
static int
fake_bulk_transfer(libusb_device_handle *handle, unsigned char endpoint,
	unsigned char *data, int length, int *actual, unsigned int timeout)
{
	if (endpoint & LIBUSB_ENDPOINT_IN)
		memset(data, 0, (size_t)length);
	*actual = 0;
	fake_bulk_handle = handle;
	fake_bulk_endpoint = endpoint;
	fake_bulk_timeout = timeout;
	return fake_bulk_rc;
}

/*
 * Hotplug, for a ROM session: registering reports the gadget the bus lists now, as
 * LIBUSB_HOTPLUG_ENUMERATE does, and nothing arrives after that.
 */
static int
fake_has_capability(uint32_t capability)
{
	return capability == LIBUSB_CAP_HAS_HOTPLUG;
}

static int
fake_hotplug_register_callback(libusb_context *ctx, int events, int flags, int vendor_id,
	int product_id, int dev_class, libusb_hotplug_callback_fn cb_fn, void *user_data,
	libusb_hotplug_callback_handle *callback_handle)
{
	(void)events;
	(void)vendor_id;
	(void)product_id;
	(void)dev_class;
	assert(flags == LIBUSB_HOTPLUG_ENUMERATE);
	if (fake_clock_ms >= fake_listed->arrives_ms)
		(void)cb_fn(ctx, as_device(fake_listed), LIBUSB_HOTPLUG_EVENT_DEVICE_ARRIVED, user_data);
	*callback_handle = 1;
	return LIBUSB_SUCCESS;
}

static void
fake_hotplug_deregister_callback(const libusb_context *ctx,
	libusb_hotplug_callback_handle callback_handle)
{
	(void)ctx;
	(void)callback_handle;
}

static const char *
fake_error_name(int error_code)
{
	(void)error_code;
	return "fake libusb error";
}

#define clock_gettime fake_clock_gettime
#define nanosleep fake_nanosleep
#define libusb_init fake_init
#define libusb_exit fake_exit
#define libusb_get_device_list fake_get_device_list
#define libusb_free_device_list fake_free_device_list
#define libusb_get_device_descriptor fake_get_device_descriptor
#define libusb_get_config_descriptor fake_get_config_descriptor
#define libusb_free_config_descriptor fake_free_config_descriptor
#define libusb_get_bus_number fake_get_bus_number
#define libusb_get_port_numbers fake_get_port_numbers
#define libusb_get_device_address fake_get_device_address
#define libusb_ref_device fake_ref_device
#define libusb_unref_device fake_unref_device
#define libusb_handle_events_timeout fake_handle_events_timeout
#define libusb_bulk_transfer fake_bulk_transfer
#define libusb_open fake_open
#define libusb_set_auto_detach_kernel_driver fake_set_auto_detach_kernel_driver
#define libusb_get_configuration fake_get_configuration
#define libusb_claim_interface fake_claim_interface
#define libusb_error_name fake_error_name
#define libusb_has_capability fake_has_capability
#define libusb_hotplug_register_callback fake_hotplug_register_callback
#define libusb_hotplug_deregister_callback fake_hotplug_deregister_callback

/*
 * The steps of serve_boot and serve_payload, scripted and traced (below the loader, as they use its
 * types). The watch's fake returns int: the loader's enum uboot_watch is not declared yet here.
 */
struct hotplug_session;
struct image;
struct usb_path;
static bool fake_run_stage(const struct hotplug_session *session, const struct image *image,
	bool expect_disconnect);
static bool fake_spl_handoff(const struct hotplug_session *rom, const struct hotplug_session *spl,
	const struct usb_path *physical_path);
static int fake_watch_uboot(const struct hotplug_session *rom, const struct hotplug_session *spl,
	const struct hotplug_session *third, const struct usb_path *physical_path, unsigned boot,
	const char *watch_marker);
#define RUN_STAGE fake_run_stage
#define SPL_HANDOFF fake_spl_handoff
#define WATCH_UBOOT fake_watch_uboot

#define main loader_main
#include "rom-usb-loader.c"
#undef main

/* The sessions serve_boot and serve_payload are given, by name in fake_trace. */
static struct hotplug_session boot_rom, boot_spl, boot_third;
/* U-Boot's gadget, on the ROM's port. */
static struct fake_gadget fake_uboot;
/* Per stage served, in turn, 'y' or 'n' for whether it worked; the last one repeats. */
static const char *fake_stage_script = "y";
static unsigned fake_stages;
static bool fake_handoff_works = true;
/* U-Boot's next gadget comes up on another port once a stage has been served. */
static bool fake_uboot_moves;
/* What the watch of each boot finds, from the first. */
static enum uboot_watch fake_watched[BOOT_ATTEMPTS];
/*
 * The steps taken, a word each: `<image>@<session>` for a stage, with `!` when the board is to
 * leave the bus after it, `handoff`, and `watch<boot>`.
 */
static char fake_trace[512];

static void
trace(const char *format, ...)
{
	size_t used = strlen(fake_trace);
	va_list ap;

	va_start(ap, format);
	(void)vsnprintf(fake_trace + used, sizeof(fake_trace) - used, format, ap);
	va_end(ap);
}

static const char *
session_name(const struct hotplug_session *session)
{
	return session == &boot_rom ? "rom" : session == &boot_spl ? "spl" :
	    session == &boot_third ? "third" : "other";
}

static bool
fake_run_stage(const struct hotplug_session *session, const struct image *image,
	bool expect_disconnect)
{
	size_t step = strlen(fake_stage_script) - 1;

	if (fake_stages < step)
		step = fake_stages;
	fake_stages++;
	if (fake_uboot_moves)
		fake_uboot.ports[1] = 3;
	assert(session != &boot_rom || strcmp(log_stage, "ROM") == 0);
	trace(" %s@%s%s", image->name, session_name(session), expect_disconnect ? "!" : "");
	return fake_stage_script[step] == 'y';
}

/* From the hand-off on, the bus lists U-Boot's gadget, which serve_payload looks for. */
static bool
fake_spl_handoff(const struct hotplug_session *rom, const struct hotplug_session *spl,
	const struct usb_path *physical_path)
{
	assert(rom == &boot_rom && spl == &boot_spl && physical_path != NULL);
	trace(" handoff");
	log_stage = "SPL";
	fake_listed = &fake_uboot;
	return fake_handoff_works;
}

static int
fake_watch_uboot(const struct hotplug_session *rom, const struct hotplug_session *spl,
	const struct hotplug_session *third, const struct usb_path *physical_path, unsigned boot,
	const char *watch_marker)
{
	assert(rom == &boot_rom && spl == &boot_spl && third == &boot_third);
	assert(physical_path != NULL && strcmp(watch_marker, "DP-end") == 0);
	trace(" watch%u", boot);
	log_stage = "UBOOT";
	return fake_watched[boot - 1];
}

/* Whether the steps so far are `want`; the trace and its stage count start afresh. */
static bool
traced(const char *want)
{
	bool same = strcmp(fake_trace, want) == 0;

	if (!same)
		fprintf(stderr, "trace: got \"%s\", want \"%s\"\n", fake_trace, want);
	fake_trace[0] = '\0';
	fake_stages = 0;
	return same;
}

/* How many stages were served, for a trace too long to spell out; the trace starts afresh. */
static unsigned
stages_served(void)
{
	unsigned stages = fake_stages;

	fake_trace[0] = '\0';
	fake_stages = 0;
	return stages;
}

/* serve_boot from a board in its ROM; whether it succeeded. The run's sessions are stopped. */
static bool
boot_served(const struct run *run)
{
	bool ok;

	fake_listed = &fake_rom;
	device_wait_ms = DEVICE_WAIT_MS;
	log_stage = "ROM";
	ok = serve_boot(run, &boot_rom, &boot_spl, &boot_third);
	session_stop(&boot_third);
	session_stop(&boot_spl);
	session_stop(&boot_rom);
	return ok;
}

/* serve_payload into a U-Boot that the bus lists from `arrival_ms` on; whether it succeeded. */
static bool
payload_served(const struct image *payload, uint64_t arrival_ms)
{
	struct usb_path physical_path;
	bool ok;

	assert(device_path(as_device(&fake_rom), &physical_path));
	fake_uboot.arrives_ms = fake_clock_ms + arrival_ms;
	fake_listed = &fake_uboot;
	/* As spl_handoff leaves them, so that what serve_payload sets shows. */
	log_stage = "SPL";
	device_wait_ms = DEVICE_WAIT_MS;
	ok = serve_payload(&boot_spl, &boot_third, &physical_path, payload);
	session_stop(&boot_third);
	fake_uboot.arrives_ms = 0;
	return ok;
}

static const uint8_t rndis_union_descriptor[] = { 5, 0x24, 0x06, 2, 3 };

static bool
rndis_configuration(const struct libusb_endpoint_descriptor *status,
	const struct libusb_endpoint_descriptor data[2], const uint8_t *extra,
	size_t extra_length, struct rndis_device *rndis)
{
	const struct libusb_interface_descriptor alts[] = {
		{ .bInterfaceNumber = 0, .bInterfaceClass = 0x02,
		  .bInterfaceSubClass = 0x02, .bInterfaceProtocol = 0xff,
		  .bNumEndpoints = 1, .endpoint = status,
		  .extra = extra, .extra_length = (int)extra_length },
		{ .bInterfaceNumber = 1, .bInterfaceClass = 0x0a, .bNumEndpoints = 2,
		  .endpoint = data },
	};
	const struct libusb_interface interfaces[] = {
		{ .altsetting = &alts[0], .num_altsetting = 1 },
		{ .altsetting = &alts[1], .num_altsetting = 1 },
	};
	const struct libusb_config_descriptor config = {
		.bNumInterfaces = 2, .interface = interfaces,
	};

	return parse_rndis_configuration(&config, rndis);
}

static bool
valid_rndis_configuration(struct rndis_device *rndis)
{
	return rndis_configuration(&status_endpoint, data_endpoints, union_descriptor,
	    sizeof(union_descriptor), rndis);
}

static bool
valid_composite_rndis_configuration(struct rndis_device *rndis)
{
	const struct libusb_interface_descriptor alts[] = {
		{ .bInterfaceNumber = 0, .bInterfaceClass = 0x02,
		  .bInterfaceSubClass = 0x02, .bInterfaceProtocol = 1 },
		{ .bInterfaceNumber = 1, .bInterfaceClass = 0x0a,
		  .bNumEndpoints = 2, .endpoint = data_endpoints },
		{ .bInterfaceNumber = 2, .bInterfaceClass = 0x02,
		  .bInterfaceSubClass = 0x02, .bInterfaceProtocol = 0xff,
		  .bNumEndpoints = 1, .endpoint = &status_endpoint,
		  .extra = rndis_union_descriptor,
		  .extra_length = sizeof(rndis_union_descriptor) },
		{ .bInterfaceNumber = 3, .bInterfaceClass = 0x0a, .bNumEndpoints = 2,
		  .endpoint = data_endpoints },
	};
	const struct libusb_interface interfaces[] = {
		{ .altsetting = &alts[0], .num_altsetting = 1 },
		{ .altsetting = &alts[1], .num_altsetting = 1 },
		{ .altsetting = &alts[2], .num_altsetting = 1 },
		{ .altsetting = &alts[3], .num_altsetting = 1 },
	};
	const struct libusb_config_descriptor config = {
		.bNumInterfaces = 4, .interface = interfaces,
	};

	return parse_rndis_configuration(&config, rndis);
}

/*
 * The hand-off from a ROM that has served the MLO, with the SPL's gadget listed `arrival_ms`
 * after it starts; whether the SPL was attached. The scans and event pumps it took are counted.
 */
static bool
spl_handoff_after(bool rom_departed, uint64_t arrival_ms)
{
	struct hotplug_session rom = { .device = as_device(&fake_rom), .departed = rom_departed };
	struct hotplug_session spl = { 0 };
	struct usb_path physical_path;
	bool found;

	assert(device_path(rom.device, &physical_path));
	fake_device_scans = 0;
	fake_event_pumps = 0;
	fake_spl.arrives_ms = fake_clock_ms + arrival_ms;
	found = spl_handoff(&rom, &spl, &physical_path);
	assert(found == (spl.device == as_device(&fake_spl)));
	session_stop(&spl);
	return found;
}

static bool
netconsole_says(const char *line, const char *marker)
{
	return log_netconsole((const uint8_t *)line, strlen(line), marker);
}

/*
 * A command line, NULL-terminated, through the loader's parser; whether it parsed. Everything the
 * parser sets starts clean, so no case sees an earlier one's --watch or --rounds.
 */
static bool
parsed(struct run *run, char **argv)
{
	int argc = 0;

	while (argv[argc] != NULL)
		argc++;
	mode = (struct mode){ 0 };
	*run = (struct run){ 0 };
	netconsole_seconds = 0;
	serve_rounds = 1;
	upload_dir = NULL;
	have_watch_file = false;
	return parse_args(argc, argv, run);
}

#define PARSED(run, ...) parsed(run, (char *[]){ "rom-usb-loader", __VA_ARGS__, NULL })
#define TEST_HASH "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
#define IMAGES "--uboot-sha256", TEST_HASH, "/x/MLO", "/x/u-boot.img"

static bool
mode_is(const struct mode *want)
{
	return mode.stages == want->stages && mode.serialized_usbip == want->serialized_usbip &&
	    mode.uart_handoff == want->uart_handoff && mode.usb_spl == want->usb_spl &&
	    mode.stock_wla == want->stock_wla && mode.legacy_uboot == want->legacy_uboot &&
	    mode.fit_payload == want->fit_payload && mode.capture_payload == want->capture_payload;
}

/* Whether run pins the MLO to the digest written out as text. */
static bool
mlo_pinned_to(const struct run *run, const char *text)
{
	uint8_t hash[32];

	return parse_sha256(text, hash) && memcmp(run->mlo_hash, hash, sizeof(hash)) == 0;
}

int
main(void)
{
	{
		struct image image = { .name = "soundtap-ram-nand.itb" };
		uint8_t rrq[] = { 0, 1, 'w', 'r', 'o', 'n', 'g', 0, 'o', 'c', 't', 'e', 't', 0 };
		char filename[32];

		assert(parse_tftp_rrq(rrq, sizeof(rrq), filename, sizeof(filename)));
		accept_any_filename = false;
		assert(!tftp_filename_allowed(filename, &image));
		assert(tftp_filename_allowed("soundtap-ram-nand.itb", &image));
		accept_any_filename = true;
		assert(tftp_filename_allowed(filename, &image));
	}
	/* ROM 6141 leaves; only new-address SPL 6141 may enter stage two. */
	assert(!stage_device_matches(2, 7, 7, TI_VID, AM335X_USB_PID));
	assert(stage_device_matches(2, 7, 8, TI_VID, AM335X_USB_PID));
	assert(!stage_device_matches(2, 7, 8, TI_VID, UBOOT_USB_PID));
	assert(stage_device_matches(3, 0, 8, TI_VID, UBOOT_USB_PID));
	assert(!stage_accepts_configurations(1, 2));
	assert(stage_accepts_configurations(2, 2));
	assert(stage_accepts_configurations(3, 2));
	assert(!stage_accepts_configurations(3, 3));
	/* SoundTap's own 0451:6141 gadget (two ACM functions and RNDIS) is not the ROM. */
	assert(stage_accepts_interfaces(1, 2));
	assert(!stage_accepts_interfaces(1, 6));
	assert(stage_accepts_interfaces(2, 4));
	{
		struct rndis_device rndis;

		assert(valid_rndis_configuration(&rndis));
		assert(rndis.control_if == 0 && rndis.data_if == 1);
	}
	{
		struct rndis_device rndis;

		assert(valid_composite_rndis_configuration(&rndis));
		assert(rndis.control_if == 2 && rndis.data_if == 3);
	}
	{
		const struct libusb_interface_descriptor alt = {
			.bInterfaceNumber = 2, .bAlternateSetting = 1,
			.bInterfaceClass = 0x02, .bInterfaceSubClass = 0x02,
			.bInterfaceProtocol = 0xff, .bNumEndpoints = 1,
			.endpoint = &status_endpoint,
			.extra = rndis_union_descriptor,
			.extra_length = sizeof(rndis_union_descriptor),
		};
		const struct libusb_interface iface = {
			.altsetting = &alt, .num_altsetting = 1,
		};
		const struct libusb_config_descriptor config = {
			.bConfigurationValue = 2, .bNumInterfaces = 1,
			.bmAttributes = 0xc0, .MaxPower = 50, .interface = &iface,
		};
		char text[256];

		format_rndis_descriptor(text, sizeof(text), &config, 0);
		assert(strcmp(text, "config[0] value=2 interfaces=1 attributes=c0 max-power=50; if=2 alt=1 class=02 subclass=02 protocol=ff endpoints=1 extra=5 ep=82/03/16 raw=0524060203 union=2:3") == 0);
		format_rndis_descriptor(text, 8, &config, 0);
		assert(strcmp(text, "config[") == 0);
	}
	{
		const struct libusb_interface_descriptor alts[] = {
			{ .bInterfaceNumber = 0, .bInterfaceClass = 0x02,
			  .bInterfaceSubClass = 0x02, .bInterfaceProtocol = 0xff,
			  .bNumEndpoints = 1, .endpoint = &status_endpoint,
			  .extra = union_descriptor, .extra_length = sizeof(union_descriptor) },
			{ .bInterfaceNumber = 1, .bInterfaceClass = 0x0a,
			  .bNumEndpoints = 2, .endpoint = data_endpoints },
		};
		const struct libusb_interface interfaces[] = {
			{ .altsetting = &alts[0], .num_altsetting = 1 },
			{ .altsetting = &alts[1], .num_altsetting = 1 },
		};
		const struct libusb_config_descriptor valid = {
			.bConfigurationValue = 2, .bNumInterfaces = 2,
			.bmAttributes = 0xc0, .MaxPower = 1, .interface = interfaces,
		};
		const struct libusb_config_descriptor empty = {
			.bConfigurationValue = 1, .bmAttributes = 0xc0, .MaxPower = 1,
		};
		char text[512];

		format_rndis_descriptor(text, sizeof(text), &valid, 0);
		assert(strcmp(text, "config[0] value=2 interfaces=2 attributes=c0 max-power=1; if=0 alt=0 class=02 subclass=02 protocol=ff endpoints=1 extra=19 ep=82/03/16 raw=05240010010524010001042402000524060001 union=0:1; if=1 alt=0 class=0a subclass=00 protocol=00 endpoints=2 extra=0 ep=81/02/512 ep=01/02/512") == 0);
		format_rndis_descriptor(text, sizeof(text), &empty, 1);
		assert(strcmp(text, "config[1] value=1 interfaces=0 attributes=c0 max-power=1") == 0);
		assert(valid_rndis_configuration(&(struct rndis_device){ 0 }));
	}
	{
		struct libusb_endpoint_descriptor wrong_status = status_endpoint;
		struct libusb_endpoint_descriptor wrong_data[2] = {
			data_endpoints[0], data_endpoints[1],
		};
		static const uint8_t wrong_union[] = { 5, 0x24, 0x06, 0, 2 };

		wrong_status.bEndpointAddress = 2;
		assert(!rndis_configuration(&wrong_status, data_endpoints,
		    union_descriptor, sizeof(union_descriptor), &(struct rndis_device){ 0 }));
		wrong_status = status_endpoint;
		wrong_status.bmAttributes = LIBUSB_TRANSFER_TYPE_BULK;
		assert(!rndis_configuration(&wrong_status, data_endpoints,
		    union_descriptor, sizeof(union_descriptor), &(struct rndis_device){ 0 }));
		wrong_data[0].bEndpointAddress = 1;
		assert(!rndis_configuration(&status_endpoint, wrong_data,
		    union_descriptor, sizeof(union_descriptor), &(struct rndis_device){ 0 }));
		assert(!rndis_configuration(&status_endpoint, data_endpoints, wrong_union,
		    sizeof(wrong_union), &(struct rndis_device){ 0 }));
	}
	assert(!has_unique_rndis_configuration(0));
	assert(has_unique_rndis_configuration(1));
	assert(!has_unique_rndis_configuration(2));
	{
		const struct rndis_device rndis = { .control_if = 0 };
		struct notification uboot = {
			.status = LIBUSB_TRANSFER_COMPLETED,
			.actual_length = 8,
			.bytes = { 1 },
		};
		const struct notification overflow = {
			.status = LIBUSB_TRANSFER_OVERFLOW,
			.actual_length = 0,
		};

		mode.legacy_uboot = false;
		stage_two = false;
		log_session = 3;
		assert(valid_rndis_notification(&rndis, &uboot));
		uboot.bytes[1] = 1;
		assert(!valid_rndis_notification(&rndis, &uboot));
		assert(!valid_rndis_notification(&rndis, &overflow));
	}
	mode.legacy_uboot = true;
	assert(!stage_device_matches(3, 0, 8, TI_VID, UBOOT_USB_PID));
	assert(stage_device_matches(3, 0, 8, TI_VID, AM335X_USB_PID));
	stage_two = false;
	log_session = 3;
	assert(uses_spl_rndis_notification());
	assert(!needs_rom_departure(true));
	assert(needs_rom_departure(false));
	{
		/* Each stage waits for its own PID: the ROM's and the SPL's 0451:6141, U-Boot's 0451:d022. */
		struct hotplug_session session;

		mode.legacy_uboot = false;
		session_begin(&session, 1, NULL, 0);
		assert(!stage_two && expected_usb_pid == 0x6141 && log_session == 1);
		session_begin(&session, 2, NULL, 7);
		assert(stage_two && expected_usb_pid == 0x6141 && log_session == 2);
		assert(session.number == 2 && session.previous_address == 7);
		session_begin(&session, 3, NULL, 0);
		assert(!stage_two && expected_usb_pid == 0xd022 && log_session == 3);
		mode.legacy_uboot = true;
		session_begin(&session, 3, NULL, 0);
		assert(expected_usb_pid == 0x6141);
		mode.legacy_uboot = false;
	}
	{
		/* After the MLO the ROM's gadget has 60 s to leave the bus, read on its bulk-in endpoint. */
		struct rndis_device rndis = {
			.handle = (libusb_device_handle *)(void *)&fake_context,
			.bulk_in = LIBUSB_ENDPOINT_IN | 1,
		};

		fake_bulk_rc = LIBUSB_ERROR_NO_DEVICE;
		assert(wait_for_stage_disconnect(&rndis));
		assert(fake_bulk_handle == rndis.handle && fake_bulk_endpoint == rndis.bulk_in);
		assert(fake_bulk_timeout == 60000);
		fake_bulk_rc = LIBUSB_ERROR_TIMEOUT;
		assert(!wait_for_stage_disconnect(&rndis));
	}
	/* Once the ROM has left, the SPL gets 60 s to turn up, and the bus is polled for it. */
	fake_rom = (struct fake_gadget){ .product = 0x6141, .address = 7, .bus = 1, .ports = { 1, 2 },
	    .configurations = 1, .interfaces = 2 };
	fake_spl = (struct fake_gadget){ .product = 0x6141, .address = 8, .bus = 1, .ports = { 1, 2 },
	    .configurations = 2, .interfaces = 2 };
	mode.usb_spl = false;
	assert(spl_handoff_after(true, 59000));
	assert(fake_device_scans == 60 && fake_event_pumps == 0);
	assert(!spl_handoff_after(true, 61000));
	assert(fake_device_scans == 60);
	/* A ROM that stays on the bus ends the run before the SPL is looked for. */
	assert(!spl_handoff_after(false, 0));
	assert(fake_device_scans == 0 && fake_event_pumps == 20000 / 10);
	/* Only a gadget on the ROM's port, at a new address, is the SPL. */
	fake_spl.ports[1] = 3;
	assert(!spl_handoff_after(true, 0));
	fake_spl.ports[1] = 2;
	fake_spl.address = fake_rom.address;
	assert(!spl_handoff_after(true, 0));
	fake_spl.address = 8;
	/* An SPL that takes USB over from the ROM in place leaves no ROM departure to wait out. */
	mode.usb_spl = true;
	assert(spl_handoff_after(false, 0));
	assert(fake_device_scans == 1 && fake_event_pumps == 0);
	mode.usb_spl = false;
	{
		/*
		 * RAM U-Boot that gets no host resets the board into the ROM. Only the ROM's own
		 * gadget on the board's port counts: one configuration of two interfaces.
		 */
		struct hotplug_session rom = { 0 };
		struct usb_path physical_path;

		assert(device_path(as_device(&fake_rom), &physical_path));
		fake_listed = &fake_rom;
		assert(rom_is_back(&rom, &physical_path) && rom.device == as_device(&fake_rom));
		/* The SPL's gadget has the ROM's ids, and two configurations. */
		fake_listed = &fake_spl;
		assert(!rom_is_back(&rom, &physical_path));
		/* SoundTap's own gadget has the ROM's ids, and six interfaces. */
		fake_listed = &fake_rom;
		fake_rom.interfaces = 6;
		assert(!rom_is_back(&rom, &physical_path));
		fake_rom.interfaces = 2;
		fake_rom.ports[1] = 3;
		assert(!rom_is_back(&rom, &physical_path));
		fake_rom.ports[1] = 2;
		/* Waiting for it: the ROM ends the wait at once, anything else only at the deadline. */
		assert(rom_comes_back(&rom, &physical_path, 0));
		{
			/* Its RNDIS traffic is pumped on its own session's context, not libusb's default. */
			struct rndis_device rndis;

			assert(!rndis_open(&rom, &rndis));
			assert(rndis.ctx == rom.ctx && rndis.ctx != NULL && rndis.control_if == 0 && rndis.data_if == 1);
		}
		{
			/* A node udev has not opened up yet is tried again every 25 ms, for 10 s. */
			struct rndis_device rndis;
			uint64_t started = now_ms();

			fake_opens = 0;
			fake_open_access_errors = 100;
			assert(!rndis_open(&rom, &rndis) && fake_opens == 101);
			assert(now_ms() - started == 100 * 25);
			fake_opens = 0;
			fake_open_access_errors = 1000;
			started = now_ms();
			/* In numbers, not the loader's names: a shorter wait has to fail here (2 s once ran out). */
			assert(!rndis_open(&rom, &rndis) && fake_opens == 401);
			assert(now_ms() - started == 10000);
			/* The rule applied while it waited: the open that follows is taken, and the interfaces claimed. */
			fake_opens = 0;
			fake_open_access_errors = 100;
			fake_open_succeeds = true;
			fake_claims = 0;
			started = now_ms();
			assert(rndis_open(&rom, &rndis) && fake_opens == 101 && fake_claims == 2);
			assert(now_ms() - started == 100 * 25);
			assert(rndis.handle == (libusb_device_handle *)(void *)&fake_open_token);
			fake_open_succeeds = false;
			fake_opens = 0;
			fake_open_access_errors = 0;
		}
		fake_listed = &fake_spl;
		assert(!rom_comes_back(&rom, &physical_path, now_ms()));
		session_stop(&rom);
	}
	/*
	 * A watch starts the board over only with the USB SPL, while its marker is missing, for
	 * three boots in all, and never once U-Boot has asked for the file a restore writes.
	 */
	mode.usb_spl = true;
	assert(may_boot_again(1, true) && may_boot_again(2, true));
	assert(!may_boot_again(3, true));
	assert(!may_boot_again(1, false));
	watch_file_requested = true;
	assert(!may_boot_again(1, true));
	watch_file_requested = false;
	mode.usb_spl = false;
	assert(!may_boot_again(1, true));
	{
		/*
		 * The watch of a read session whose U-Boot never shows its gadget. A board back in the
		 * ROM is started over: the watch hands the ROM session back and has stopped U-Boot's.
		 */
		struct hotplug_session rom = { 0 }, spl = { 0 }, third = { 0 };
		struct usb_path physical_path;
		uint64_t served;

		assert(device_path(as_device(&fake_rom), &physical_path));
		netconsole_seconds = 240;
		mode.usb_spl = true;
		fake_rom.arrives_ms = 0;
		fake_listed = &fake_rom;
		assert(watch_uboot(&rom, &spl, &third, &physical_path, 1, "DP-end") == WATCH_BOOT_AGAIN);
		assert(rom.device == as_device(&fake_rom) && third.device == NULL && third.ctx == NULL);
		session_stop(&rom);
		assert(watch_uboot(&rom, &spl, &third, &physical_path, BOOT_ATTEMPTS - 1, "DP-end") == WATCH_BOOT_AGAIN);
		session_stop(&rom);
		/* Not on its last boot, not once U-Boot has asked for a restore's file, not without the USB SPL. */
		assert(watch_uboot(&rom, &spl, &third, &physical_path, BOOT_ATTEMPTS, "DP-end") == WATCH_FAILED);
		assert(rom.device == NULL);
		watch_file_requested = true;
		assert(watch_uboot(&rom, &spl, &third, &physical_path, 1, "RU-complete") == WATCH_FAILED);
		assert(rom.device == NULL);
		watch_file_requested = false;
		mode.usb_spl = false;
		assert(watch_uboot(&rom, &spl, &third, &physical_path, 1, "DP-end") == WATCH_FAILED);
		assert(rom.device == NULL);
		mode.usb_spl = true;
		/* A watch without a marker has nothing left to wait for. */
		assert(watch_uboot(&rom, &spl, &third, &physical_path, 1, NULL) == WATCH_FAILED);
		assert(rom.device == NULL);
		/* A ROM that comes back late is still caught, up to 90 s after u-boot.img was served. */
		served = now_ms();
		fake_rom.arrives_ms = served + ROM_BACK_WAIT_MS - 2000;
		assert(watch_uboot(&rom, &spl, &third, &physical_path, 1, "DP-end") == WATCH_BOOT_AGAIN);
		assert(rom.device == as_device(&fake_rom) && now_ms() >= fake_rom.arrives_ms);
		session_stop(&rom);
		/* One that is not back by then ends the run. */
		served = now_ms();
		fake_rom.arrives_ms = served + ROM_BACK_WAIT_MS + 1000;
		assert(watch_uboot(&rom, &spl, &third, &physical_path, 1, "DP-end") == WATCH_FAILED);
		assert(rom.device == NULL && now_ms() >= served + ROM_BACK_WAIT_MS && now_ms() < fake_rom.arrives_ms);
		session_stop(&rom);
		session_stop(&third);
		fake_rom.arrives_ms = 0;
		fake_listed = &fake_spl;
		mode.usb_spl = false;
	}
	/* A netconsole line with the watch's marker ends the watch; line breaks read as spaces. */
	assert(netconsole_says("boot\r\nsoundtap-ok\n", "soundtap-ok"));
	assert(netconsole_says("a\r\nb", "a  b"));
	assert(!netconsole_says("soundtap-", "soundtap-ok"));
	assert(!netconsole_says("soundtap-ok", NULL));
	{
		/* Each mode option: the stages the run serves, and what else it sets. */
		struct run run;

		assert(PARSED(&run, IMAGES) && mode_is(&(const struct mode){ .stages = STAGES_BOOT }));
		assert(strcmp(run.mlo_path, "/x/MLO") == 0 && strcmp(run.uboot_path, "/x/u-boot.img") == 0);
		assert(mlo_pinned_to(&run, approved_mlo_sha256) && !run.check_only && run.payload_path == NULL);
		assert(PARSED(&run, "--serialized-usbip", IMAGES) &&
		    mode_is(&(const struct mode){ .stages = STAGES_BOOT, .serialized_usbip = true }));
		assert(PARSED(&run, "--same-session-usbip", IMAGES) &&
		    mode_is(&(const struct mode){ .stages = STAGES_SAME_SESSION, .serialized_usbip = true }));
		assert(PARSED(&run, "--same-session-usb-spl", IMAGES) &&
		    mode_is(&(const struct mode){ .stages = STAGES_SAME_SESSION, .serialized_usbip = true,
		    .usb_spl = true }));
		assert(mlo_pinned_to(&run, approved_usb_spl_sha256));
		assert(PARSED(&run, "--rom-only-usbip", IMAGES) &&
		    mode_is(&(const struct mode){ .stages = STAGES_ROM_ONLY, .serialized_usbip = true }));
		assert(PARSED(&run, "--spl-only-usbip", IMAGES) &&
		    mode_is(&(const struct mode){ .stages = STAGES_SPL_ONLY, .serialized_usbip = true }));
		assert(PARSED(&run, "--uart-handoff", IMAGES) &&
		    mode_is(&(const struct mode){ .stages = STAGES_ROM_ONLY, .serialized_usbip = true,
		    .uart_handoff = true }));
		assert(PARSED(&run, "--stock-wla", IMAGES) &&
		    mode_is(&(const struct mode){ .stages = STAGES_BOOT, .serialized_usbip = true, .stock_wla = true }));
		assert(mlo_pinned_to(&run, approved_wla_mlo_sha256));
		assert(PARSED(&run, "--usb-spl", IMAGES, "--check") &&
		    mode_is(&(const struct mode){ .stages = STAGES_BOOT, .serialized_usbip = true, .usb_spl = true }));
		assert(mlo_pinned_to(&run, approved_usb_spl_sha256) && run.check_only);
		/* The three that may follow, in their order; U-Boot's PID follows --legacy-uboot. */
		assert(PARSED(&run, "--legacy-uboot", IMAGES) &&
		    mode_is(&(const struct mode){ .stages = STAGES_BOOT, .legacy_uboot = true }));
		assert(stage_usb_pid(3) == AM335X_USB_PID);
		assert(PARSED(&run, "--usb-spl", "--legacy-uboot", "--fit-payload", "--mlo-sha256", TEST_HASH,
		    IMAGES, "--payload", TEST_HASH, "/x/soundtap-ram-nand.itb") &&
		    mode_is(&(const struct mode){ .stages = STAGES_BOOT, .serialized_usbip = true, .usb_spl = true,
		    .legacy_uboot = true, .fit_payload = true }));
		assert(mlo_pinned_to(&run, TEST_HASH) && strcmp(run.payload_path, "/x/soundtap-ram-nand.itb") == 0);
		assert(PARSED(&run, "--capture-payload", IMAGES, "--payload", TEST_HASH, "/x/soundtap-ram-capture.itb") &&
		    mode_is(&(const struct mode){ .stages = STAGES_BOOT, .capture_payload = true }));
		/* A marker needs a watch of its own case: the watch tests above leave theirs set. */
		assert(!PARSED(&run, IMAGES, "--watch-marker", "DP-end"));
		mode = (struct mode){ 0 };
		assert(stage_usb_pid(3) == UBOOT_USB_PID);
	}
	fake_uboot = (struct fake_gadget){ .product = UBOOT_USB_PID, .address = 9, .bus = 1,
	    .ports = { 1, 2 }, .configurations = 1, .interfaces = 2 };
	{
		/*
		 * The payload into U-Boot's gadget, which comes up on its own time: one try a second, 45
		 * in all, for the first request. Only a payload of our own name passes a FIT run.
		 */
		const struct image payload = { .name = "payload.itb" };
		uint64_t started;

		mode = (struct mode){ 0 };
		serve_rounds = 1;
		assert(payload_served(&payload, 0) && traced(" payload.itb@third"));
		assert(strcmp(log_stage, "UBOOT") == 0 && device_wait_ms == 2500 && accept_any_filename);
		mode.fit_payload = true;
		assert(payload_served(&payload, 0) && traced(" payload.itb@third") && !accept_any_filename);
		mode.fit_payload = false;
		fake_stage_script = "nnny";
		assert(payload_served(&payload, 0) && traced(" payload.itb@third payload.itb@third"
		    " payload.itb@third payload.itb@third"));
		fake_stage_script = "y";
		assert(payload_served(&payload, 44500) && traced(" payload.itb@third"));
		started = now_ms();
		assert(!payload_served(&payload, 46000) && traced(""));
		assert(now_ms() - started == UBOOT_STAGE_ATTEMPTS * 1000);
		fake_stage_script = "n";
		assert(!payload_served(&payload, 0) && stages_served() == UBOOT_STAGE_ATTEMPTS);
		/* Each further round is one more request answered; the first round without one ends the run. */
		serve_rounds = 3;
		fake_stage_script = "y";
		assert(payload_served(&payload, 0) && traced(" payload.itb@third payload.itb@third"
		    " payload.itb@third"));
		fake_stage_script = "yn";
		started = now_ms();
		assert(payload_served(&payload, 0) && stages_served() == 1 + UBOOT_STAGE_ATTEMPTS);
		assert(now_ms() - started == 1000 + UBOOT_STAGE_ATTEMPTS * 400);
		/* Only U-Boot on the board's own port is served, in the first round and in each further one. */
		fake_stage_script = "y";
		fake_uboot.ports[1] = 3;
		assert(!payload_served(&payload, 0) && traced(""));
		fake_uboot.ports[1] = 2;
		fake_uboot_moves = true;
		assert(payload_served(&payload, 0) && traced(" payload.itb@third"));
		fake_uboot_moves = false;
		fake_uboot.ports[1] = 2;
		serve_rounds = 1;
		fake_stage_script = "y";
	}
	{
		/*
		 * The whole boot: the MLO to the ROM, which then leaves; the hand-off; u-boot.img to the
		 * SPL; then U-Boot's payload, or its watch, or neither.
		 */
		struct run run = {
			.mlo = { .name = "MLO" }, .uboot = { .name = "u-boot.img" },
			.payload = { .name = "payload.itb" }, .watch_marker = "DP-end",
		};

		mode = (struct mode){ .usb_spl = true };
		netconsole_seconds = 0;
		assert(boot_served(&run) && traced(" MLO@rom! handoff u-boot.img@spl"));
		/* A watch's result is the run's: done or failed. */
		netconsole_seconds = 240;
		fake_watched[0] = WATCH_DONE;
		assert(boot_served(&run) && traced(" MLO@rom! handoff u-boot.img@spl watch1"));
		fake_watched[0] = WATCH_FAILED;
		assert(!boot_served(&run) && traced(" MLO@rom! handoff u-boot.img@spl watch1"));
		/*
		 * A board back in its ROM gets the MLO again, BOOT_ATTEMPTS boots in all. The real watch
		 * never asks for a fourth boot (may_boot_again), so this is serve_boot's own bound.
		 */
		fake_watched[0] = WATCH_BOOT_AGAIN;
		fake_watched[1] = WATCH_DONE;
		assert(boot_served(&run) && traced(" MLO@rom! handoff u-boot.img@spl watch1"
		    " MLO@rom! handoff u-boot.img@spl watch2"));
		fake_watched[1] = WATCH_BOOT_AGAIN;
		fake_watched[2] = WATCH_BOOT_AGAIN;
		assert(!boot_served(&run) && traced(" MLO@rom! handoff u-boot.img@spl watch1"
		    " MLO@rom! handoff u-boot.img@spl watch2 MLO@rom! handoff u-boot.img@spl watch3"));
		/* A payload is served instead of a watch, and its result is the run's. */
		run.payload_path = "/x/payload.itb";
		assert(boot_served(&run) && traced(" MLO@rom! handoff u-boot.img@spl payload.itb@third"));
		fake_stage_script = "yyn";
		assert(!boot_served(&run) && stages_served() == 2 + UBOOT_STAGE_ATTEMPTS);
		run.payload_path = NULL;
		fake_watched[0] = WATCH_DONE;
		/* Each step that fails ends the run there. */
		fake_stage_script = "n";
		assert(!boot_served(&run) && traced(" MLO@rom!"));
		fake_stage_script = "yn";
		assert(!boot_served(&run) && traced(" MLO@rom! handoff u-boot.img@spl"));
		fake_stage_script = "y";
		fake_handoff_works = false;
		assert(!boot_served(&run) && traced(" MLO@rom! handoff"));
		fake_handoff_works = true;
		/* No ROM on the bus by the deadline: nothing is served, after the whole wait for it. */
		fake_rom.arrives_ms = fake_clock_ms + DEVICE_WAIT_MS + 1000;
		uint64_t waited_from = now_ms();
		assert(!boot_served(&run) && traced(""));
		assert(now_ms() - waited_from >= DEVICE_WAIT_MS);
		fake_rom.arrives_ms = 0;
		netconsole_seconds = 0;
		mode = (struct mode){ 0 };
	}
	return 0;
}
