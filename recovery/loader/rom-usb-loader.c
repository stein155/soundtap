/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

#define _POSIX_C_SOURCE 200809L
#ifdef __APPLE__
#define _DARWIN_C_SOURCE
#endif

#include "protocol.h"

#include <libusb.h>

#ifdef __APPLE__
#include <CommonCrypto/CommonDigest.h>
#else
#include <openssl/evp.h>
#endif

#include <limits.h>
#include <errno.h>
#include <fcntl.h>
#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>

#define TI_VID 0x0451
#define AM335X_USB_PID 0x6141
/* The SPL shares the ROM's PID; U-Boot proper uses its configured TI gadget PID. */
#define UBOOT_USB_PID 0xd022
#define MLO_MAX_SIZE (128U * 1024U)
#define UBOOT_MAX_SIZE (2U * 1024U * 1024U)
#define PAYLOAD_MAX_SIZE (32U * 1024U * 1024U)
#define UBOOT_STAGE_ATTEMPTS 45
/*
 * Boots of one board per run. RAM U-Boot resets into the ROM when no host answers it within
 * 60 s, and a dump resets when an upload fails (am335x-bringup.patch, build-uboot.sh); the
 * watch then starts the board over from the MLO, this many boots in all.
 */
#define BOOT_ATTEMPTS 3
/*
 * How long after u-boot.img was served a watch that never saw U-Boot's gadget waits for the
 * board to come back to the ROM. RAM U-Boot's 60 s run from its gadget's probe at board init, a
 * few seconds after the handoff, and the gadget watch gives up after about 50 s.
 */
#define ROM_BACK_WAIT_MS 90000
/*
 * udev sets a node's group a moment after the device appears, and a new stage's gadget is opened
 * at once: an access error then is that race. How long to wait for the rule to apply (2 s once
 * ran out on a busy host), and how often to try the open again meanwhile.
 */
#define UDEV_WAIT_MS 10000
#define UDEV_RETRY_MS 25
#define USB_COMMAND_TIMEOUT_MS 250
#define USB_BULK_TIMEOUT_MS 120
/*
 * How long to wait for the board's mask ROM to turn up. Ten seconds assumed someone
 * had just plugged it in; a run that power-cycles the board into the loader has to
 * start the loader first, and the board takes a few seconds to come back after the
 * switch, which landed on the wrong side of ten. Waiting longer costs only the time a
 * run with no board attached takes to give up.
 */
#define DEVICE_WAIT_MS 60000
#define SPL_HANDOFF_WAIT_MS 60000
#define DEPARTURE_WAIT_MS 20000
#define REQUEST_DEADLINE_MS 15000
#define MLO_TRANSFER_DEADLINE_MS 10000
#define UBOOT_TRANSFER_DEADLINE_MS 30000
#define TFTP_RETRIES 5
#define TFTP_TIMEOUT_MS 180
#define RNDIS_MAX_TRANSFER 16384
/* Consecutive netconsole read failures tolerated before the watch gives up. */
/*
 * How long a run of failing reads may last before the watch gives up. Time, not a
 * count: the errors return immediately, so any count is really a measure of how fast
 * the host is.
 */
#define WATCH_READ_ERROR_GRACE_MS 30000
/* A gadget that stays gone this long was halted by a U-Boot net command: look for its next generation. */
#define WATCH_REATTACH_AFTER_MS 1500
/*
 * Once U-Boot has been seen, its next gadget may be this far away. Measured on a Wireless Link: the gadget
 * stays down 30-50 s at a time while a restore session erases and writes, so 45 quick tries are not enough.
 */
#define WATCH_NEXT_GADGET_GRACE_MS 120000
/*
 * An upload is only abandoned when the board goes quiet, not on a clock: a rootfs
 * partition is tens of megabytes and there is no useful upper bound on how long that
 * takes. Silence for this long means the transfer really has stopped.
 */
#define UPLOAD_IDLE_TIMEOUT_MS 20000

static const char approved_mlo_sha256[] =
	"7d272c4653c978eb3fe8ddc23a7f12216ab0ae17a42594c937ce4d91f323271b";
static const char approved_uart_mlo_sha256[] =
	"9c235f3b591717d3cb90750dd8929d68625186d40fce34b6619802ff136d3b69";
/*
 * Mainline 2026.07 USB SPL, built by os/bootloader/build-uboot.sh.
 * Pin exact reviewed build bytes before ROM transport.
 */
static const char approved_usb_spl_sha256[] =
	"b012182f304bfc0bbb155b43ce9c54f5a63f0f5db4fc6a7f9d245db84fb5345e";
/*
 * The Wireless Link's own stock MLO, from the hash-pinned WLA package, and
 * verified byte-identical to what NAND holds on the board it is served to. Bose
 * MLO knows NAND; chain-loading it over USB is how a cabled board can still boot
 * what is installed in flash, since the ROM always prefers USB while the cable
 * is in. Selected with --stock-wla.
 */
static const char approved_wla_mlo_sha256[] =
	"d49f1081a4066f281775ffc2b5a25c792105b982c606a366c0382bba30d20a7f";
static const uint8_t host_mac[6] = { 0x02, 0x00, 0x00, 0x00, 0x00, 0x01 };
static const uint8_t server_ip[4] = { 192, 168, 2, 1 };
static const uint8_t client_ip[4] = { 192, 168, 2, 2 };
static const uint8_t broadcast_ip[4] = { 255, 255, 255, 255 };
static const uint8_t broadcast_mac[6] = { 0xff, 0xff, 0xff, 0xff, 0xff, 0xff };

struct image {
	const char *name;
	uint8_t *data;
	size_t size;
};

/*
 * One extra file, served only while watching netconsole. U-Boot cannot fetch
 * anything after the SPL hands off -- watch mode answered ARP and nothing else --
 * so an install bootcmd had no way to get an image into RAM. Hash-pinned and
 * name-pinned like every other artifact this loader touches.
 */
/*
 * How long a bulk write to the board may take. The stage peers -- ROM and SPL --
 * always have an OUT buffer queued, so 120 ms is generous there. U-Boot's own
 * gadget re-arms more lazily, and a 602-byte TFTP data block times out at that
 * figure every time while an 86-byte ARP reply goes straight through.
 */
static unsigned rndis_write_timeout_ms = USB_BULK_TIMEOUT_MS;

static struct image watch_file;
static bool have_watch_file;
/* U-Boot asked for the watch file: from here a restore may be writing NAND, so no new boot. */
static bool watch_file_requested;
/* Where an uploaded file lands, if uploads were enabled at all. NULL means refuse. */
static const char *upload_dir;


struct usb_path {
	uint8_t bus;
	uint8_t ports[8];
	int depth;
};

struct hotplug_session {
	libusb_context *ctx;
	libusb_hotplug_callback_handle callback;
	libusb_device *device;
	struct usb_path path;
	const struct usb_path *expected_path;
	uint8_t previous_address;
	bool callback_registered;
	bool departed;
	bool rejected;
	unsigned arrivals;
	unsigned number;
};

struct rndis_device {
	libusb_device_handle *handle;
	libusb_context *ctx;
	uint8_t status_ep;
	uint8_t bulk_in;
	uint8_t bulk_out;
	uint8_t control_if;
	uint8_t data_if;
	uint8_t data_alt;
	uint32_t request_id;
};

struct notification {
	bool complete;
	enum libusb_transfer_status status;
	int actual_length;
	uint8_t bytes[64];
};

static uint64_t started_ms;
static const char *log_stage = "startup";
static unsigned log_session;

/* The stages a run serves. Each value but STAGES_BOOT stops after the stages it names. */
enum stages {
	STAGES_BOOT,		/* the MLO to the ROM, the SPL hand-off, u-boot.img, then U-Boot's watch or payload */
	STAGES_ROM_ONLY,	/* the MLO to the ROM */
	STAGES_SPL_ONLY,	/* u-boot.img to an SPL that is already running */
	STAGES_SAME_SESSION,	/* the MLO and u-boot.img, both over the ROM's RNDIS session */
};

/* What the options ahead of the hashes ask for; mode_options lists them. */
struct mode {
	enum stages stages;
	bool serialized_usbip;
	bool uart_handoff;
	bool usb_spl;
	bool stock_wla;
	/* Stale 68ff… U-Boot uses SPL's 6141 PID and two configurations. */
	bool legacy_uboot;
	bool fit_payload;
	bool capture_payload;
};

static struct mode mode;
static unsigned netconsole_seconds;
static unsigned serve_rounds = 1;
static uint16_t expected_usb_pid = AM335X_USB_PID;
static bool stage_two;
static bool accept_any_filename;
static uint64_t device_wait_ms = DEVICE_WAIT_MS;
static bool stage_three_rejection_seen;
static uint8_t stage_three_rejection_bus;
static uint8_t stage_three_rejection_address;
static uint16_t stage_three_rejection_vid;
static uint16_t stage_three_rejection_pid;

static bool
uses_spl_rndis_notification(void)
{
	return stage_two || log_session == 3;
}

static bool
tftp_filename_allowed(const char *requested, const struct image *image)
{
	return accept_any_filename || strcmp(requested, image->name) == 0;
}

static uint16_t
stage_usb_pid(unsigned number)
{
	return number == 3 && !mode.legacy_uboot ? UBOOT_USB_PID : AM335X_USB_PID;
}

static bool
stage_device_matches(unsigned number, uint8_t previous_address,
	uint8_t address, uint16_t vendor, uint16_t product)
{
	return vendor == TI_VID && product == stage_usb_pid(number) &&
	    (number != 2 || address != previous_address);
}

static bool
stage_accepts_configurations(unsigned number, uint8_t configurations)
{
	return configurations == 1 ||
	    (configurations == 2 && (number == 2 || number == 3));
}

/*
 * The ROM's gadget has one configuration of two interfaces, RNDIS control and data. SoundTap's own
 * gadget (os/overlay/etc/init.d/gadget-console) carries the ROM's ids on purpose, with two serial
 * functions ahead of RNDIS: taken for the ROM, it is spoken to until the request deadline, and the
 * real ROM that a reboot then brings is turned away as a second arrival.
 */
static bool
stage_accepts_interfaces(unsigned number, uint8_t interfaces)
{
	return number != 1 || interfaces == 2;
}

static bool
needs_rom_departure(bool usb_spl_mode)
{
	return !usb_spl_mode;
}

static uint64_t
now_ms(void)
{
	struct timespec ts;

	(void)clock_gettime(CLOCK_MONOTONIC, &ts);
	return (uint64_t)ts.tv_sec * 1000 + (uint64_t)ts.tv_nsec / 1000000;
}

static void
log_line(const char *format, ...)
{
	va_list ap;

	fprintf(stderr, "[%6llums] stage=%s session=%u ",
	    (unsigned long long)(now_ms() - started_ms), log_stage, log_session);
	va_start(ap, format);
	vfprintf(stderr, format, ap);
	va_end(ap);
	fputc('\n', stderr);
}

static bool
device_has_stage_layout(libusb_device *device, unsigned number)
{
	struct libusb_config_descriptor *config = NULL;
	bool ok;

	if (number != 1)
		return true;
	if (libusb_get_config_descriptor(device, 0, &config) != LIBUSB_SUCCESS || config == NULL)
		return false;
	ok = stage_accepts_interfaces(number, config->bNumInterfaces);
	if (!ok)
		log_line("ignored a %u-interface 0451:6141 (SoundTap's own gadget, not the ROM)", config->bNumInterfaces);
	libusb_free_config_descriptor(config);
	return ok;
}

static void
put_le32(uint8_t *p, uint32_t value)
{
	p[0] = (uint8_t)value;
	p[1] = (uint8_t)(value >> 8);
	p[2] = (uint8_t)(value >> 16);
	p[3] = (uint8_t)(value >> 24);
}

static uint32_t
get_le32(const uint8_t *p)
{
	return (uint32_t)p[0] | (uint32_t)p[1] << 8 |
	    (uint32_t)p[2] << 16 | (uint32_t)p[3] << 24;
}

static bool
sha256(const uint8_t *data, size_t size, uint8_t digest[32])
{
#ifdef __APPLE__
	if (size > UINT32_MAX)
		return false;
	return CC_SHA256(data, (CC_LONG)size, digest) != NULL;
#else
	EVP_MD_CTX *context;
	unsigned int digest_size = 0;
	bool ok;

	context = EVP_MD_CTX_new();
	if (context == NULL)
		return false;
	ok = EVP_DigestInit_ex(context, EVP_sha256(), NULL) == 1 &&
	    EVP_DigestUpdate(context, data, size) == 1 &&
	    EVP_DigestFinal_ex(context, digest, &digest_size) == 1 &&
	    digest_size == 32;
	EVP_MD_CTX_free(context);
	return ok;
#endif
}

static bool
patch_uart_boot_device(struct image *mlo)
{
	static const size_t offset = 0x1678;
	static const uint8_t instruction[] = { 0x41, 0x00, 0x54, 0xe3 };
	uint8_t actual[32], expected[32];

	if (mlo->size < offset + sizeof(instruction) ||
	    memcmp(mlo->data + offset, instruction, sizeof(instruction)) != 0 ||
	    !parse_sha256(approved_uart_mlo_sha256, expected)) {
		log_line("stock MLO UART boot-device instruction mismatch");
		return false;
	}
	mlo->data[offset] = 0x44; /* BOOT_DEVICE_UART -> BOOT_DEVICE_USBETH */
	if (!sha256(mlo->data, mlo->size, actual) ||
	    memcmp(actual, expected, sizeof(actual)) != 0) {
		log_line("patched UART MLO SHA-256 mismatch");
		return false;
	}
	log_line("verified RAM-only UART MLO patch offset=0x%zx sha256=%s",
	    offset, approved_uart_mlo_sha256);
	return true;
}

static bool
same_path(const struct usb_path *a, const struct usb_path *b)
{
	return a->bus == b->bus && a->depth == b->depth &&
	    memcmp(a->ports, b->ports, (size_t)a->depth) == 0;
}

static bool
device_path(libusb_device *device, struct usb_path *path)
{
	int depth;

	memset(path, 0, sizeof(*path));
	path->bus = libusb_get_bus_number(device);
	depth = libusb_get_port_numbers(device, path->ports,
	    (int)sizeof(path->ports));
	if (depth <= 0 || depth > (int)sizeof(path->ports))
		return false;
	path->depth = depth;
	return true;
}

static void
format_path(const struct usb_path *path, char *out, size_t capacity)
{
	size_t used;
	int i;

	used = (size_t)snprintf(out, capacity, "%u", path->bus);
	for (i = 0; i < path->depth && used < capacity; i++)
		used += (size_t)snprintf(out + used, capacity - used, ".%u",
		    path->ports[i]);
}

static int LIBUSB_CALL
hotplug_callback(libusb_context *ctx, libusb_device *device,
	libusb_hotplug_event event, void *user_data)
{
	struct hotplug_session *session = user_data;
	struct usb_path path;

	(void)ctx;
	if (!device_path(device, &path)) {
		session->rejected = true;
		return 0;
	}
	if (event == LIBUSB_HOTPLUG_EVENT_DEVICE_LEFT) {
		if (session->device == device)
			session->departed = true;
		return 0;
	}
	if (session->number == 2 &&
	    libusb_get_device_address(device) == session->previous_address)
		return 0;
	if (!device_has_stage_layout(device, session->number))
		return 0;
	session->arrivals++;
	if (accept_any_filename)
		log_line("hotplug arrival %u path=%u.%u.%u", session->arrivals,
		    path.bus, path.ports[0], path.ports[1]);
	if (session->arrivals > 1 || session->device != NULL ||
	    (session->expected_path != NULL &&
	    !same_path(&path, session->expected_path))) {
		session->rejected = true;
		return 0;
	}
	session->path = path;
	session->device = libusb_ref_device(device);
	return 0;
}

static bool
pump_events_until(struct hotplug_session *session, bool wait_for_departure,
	uint64_t deadline)
{
	while (!(wait_for_departure ? session->departed : session->device != NULL) &&
	    !session->rejected && now_ms() < deadline) {
		struct timeval timeout = { .tv_sec = 0, .tv_usec = 10000 };
		int rc = libusb_handle_events_timeout(session->ctx, &timeout);
		if (rc != LIBUSB_SUCCESS && rc != LIBUSB_ERROR_INTERRUPTED) {
			log_line("libusb event error: %s", libusb_error_name(rc));
			return false;
		}
	}
	return (wait_for_departure ? session->departed : session->device != NULL) &&
	    !session->rejected;
}

/*
 * A fresh session for stage `number`: the PID it waits for, and the stage that the log and the
 * RNDIS notification rules follow.
 */
static void
session_begin(struct hotplug_session *session, unsigned number,
	const struct usb_path *expected_path, uint8_t previous_address)
{
	memset(session, 0, sizeof(*session));
	session->number = number;
	stage_two = number == 2;
	expected_usb_pid = stage_usb_pid(number);
	session->expected_path = expected_path;
	session->previous_address = previous_address;
	log_session = number;
}

/*
 * libusb's hotplug stops reporting arrivals in a third context in the
 * same process, and U-Boot's gadget appears while its predecessor's node is
 * still settling. Scanning the device list once is enough here: the device is
 * already on the bus by the time we look.
 */
static bool
session_attach_present(struct hotplug_session *session, unsigned number,
	const struct usb_path *expected_path, uint8_t previous_address)
{
	libusb_device **list = NULL;
	ssize_t count, i;
	int rc;

	session_begin(session, number, expected_path, previous_address);
	rc = libusb_init(&session->ctx);
	if (rc != LIBUSB_SUCCESS) {
		log_line("libusb init failed: %s", libusb_error_name(rc));
		return false;
	}
	count = libusb_get_device_list(session->ctx, &list);
	if (count < 0) {
		log_line("device list failed: %s", libusb_error_name((int)count));
		return false;
	}
	for (i = 0; i < count; i++) {
		struct libusb_device_descriptor descriptor;
		struct usb_path path;

		if (libusb_get_device_descriptor(list[i], &descriptor) != LIBUSB_SUCCESS ||
		    !device_path(list[i], &path))
			continue;
		if (number == 3 && expected_path != NULL &&
		    same_path(&path, expected_path) &&
		    (descriptor.idVendor != TI_VID ||
		    descriptor.idProduct != expected_usb_pid) &&
		    (!stage_three_rejection_seen ||
		    stage_three_rejection_bus != path.bus ||
		    stage_three_rejection_address != libusb_get_device_address(list[i]) ||
		    stage_three_rejection_vid != descriptor.idVendor ||
		    stage_three_rejection_pid != descriptor.idProduct)) {
			log_line("rejected USB device %04x:%04x on expected path before %04x:%04x matcher",
			    descriptor.idVendor, descriptor.idProduct, TI_VID,
			    expected_usb_pid);
			stage_three_rejection_seen = true;
			stage_three_rejection_bus = path.bus;
			stage_three_rejection_address = libusb_get_device_address(list[i]);
			stage_three_rejection_vid = descriptor.idVendor;
			stage_three_rejection_pid = descriptor.idProduct;
		}
		if (!stage_device_matches(number, previous_address,
		    libusb_get_device_address(list[i]), descriptor.idVendor,
		    descriptor.idProduct) ||
		    !stage_accepts_configurations(number, descriptor.bNumConfigurations) ||
		    (expected_path != NULL && !same_path(&path, expected_path)) ||
		    !device_has_stage_layout(list[i], number))
			continue;
		session->path = path;
		session->device = libusb_ref_device(list[i]);
		break;
	}
	libusb_free_device_list(list, 1);
	if (session->device == NULL) {
		log_line("no %04x:%04x on the expected port yet", TI_VID,
		    expected_usb_pid);
		return false;
	}
	return true;
}

static bool
session_start(struct hotplug_session *session, unsigned number,
	const struct usb_path *expected_path, uint8_t previous_address)
{
	int rc;
	char path_text[40];

	session_begin(session, number, expected_path, previous_address);
	rc = libusb_init(&session->ctx);
	if (rc != LIBUSB_SUCCESS) {
		log_line("libusb init failed: %s", libusb_error_name(rc));
		return false;
	}
	if (!libusb_has_capability(LIBUSB_CAP_HAS_HOTPLUG)) {
		log_line("libusb hotplug capability is required");
		return false;
	}
	rc = libusb_hotplug_register_callback(session->ctx,
	    LIBUSB_HOTPLUG_EVENT_DEVICE_ARRIVED | LIBUSB_HOTPLUG_EVENT_DEVICE_LEFT,
	    LIBUSB_HOTPLUG_ENUMERATE, TI_VID, expected_usb_pid,
	    LIBUSB_HOTPLUG_MATCH_ANY, hotplug_callback, session,
	    &session->callback);
	if (rc != LIBUSB_SUCCESS) {
		log_line("hotplug registration failed: %s", libusb_error_name(rc));
		return false;
	}
	session->callback_registered = true;
	if (!pump_events_until(session, false, now_ms() + device_wait_ms)) {
		log_line(session->rejected ?
		    "rejected multiple devices or physical path change" :
		    "timed out waiting for expected TI USB generation");
		return false;
	}
	format_path(&session->path, path_text, sizeof(path_text));
	log_line("device arrived path=%s", path_text);
	return true;
}

static void
session_stop(struct hotplug_session *session)
{
	if (session->callback_registered)
		libusb_hotplug_deregister_callback(session->ctx, session->callback);
	if (session->device != NULL)
		libusb_unref_device(session->device);
	if (session->ctx != NULL)
		libusb_exit(session->ctx);
	memset(session, 0, sizeof(*session));
}

static bool
read_image(const char *path, const char *required_name, size_t maximum,
	const uint8_t expected_hash[32], struct image *image)
{
	struct stat st;
	uint8_t actual_hash[32];
	char actual_text[65];
	const char *base;
	int fd;
	size_t offset = 0;

	base = strrchr(path, '/');
	base = base == NULL ? path : base + 1;
	if (strcmp(base, required_name) != 0) {
		log_line("artifact basename must be exactly %s", required_name);
		return false;
	}
	fd = open(path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW);
	if (fd < 0) {
		log_line("cannot open %s: %s", required_name, strerror(errno));
		return false;
	}
	if (fstat(fd, &st) != 0 || !S_ISREG(st.st_mode) || st.st_size <= 0 ||
	    (uint64_t)st.st_size > maximum) {
		log_line("%s must be a nonempty regular file no larger than %zu bytes",
		    required_name, maximum);
		close(fd);
		return false;
	}
	image->data = malloc((size_t)st.st_size);
	if (image->data == NULL) {
		log_line("out of memory reading %s", required_name);
		close(fd);
		return false;
	}
	image->name = required_name;
	image->size = (size_t)st.st_size;
	while (offset < image->size) {
		ssize_t count = read(fd, image->data + offset, image->size - offset);
		if (count <= 0) {
			log_line("failed reading %s: %s", required_name,
			    count == 0 ? "unexpected EOF" : strerror(errno));
			close(fd);
			free(image->data);
			image->data = NULL;
			return false;
		}
		offset += (size_t)count;
	}
	close(fd);
	if (!sha256(image->data, image->size, actual_hash)) {
		log_line("failed hashing %s", required_name);
		free(image->data);
		image->data = NULL;
		return false;
	}
	if (memcmp(actual_hash, expected_hash, sizeof(actual_hash)) != 0) {
		format_sha256(actual_hash, actual_text);
		log_line("%s SHA-256 mismatch: got %s", required_name, actual_text);
		free(image->data);
		image->data = NULL;
		return false;
	}
	format_sha256(actual_hash, actual_text);
	log_line("verified %s size=%zu sha256=%s", required_name, image->size,
	    actual_text);
	return true;
}

static bool
parse_rndis_configuration(const struct libusb_config_descriptor *config,
	struct rndis_device *rndis)
{
	bool found_control = false, found_data = false;
	bool found_union = false;
	uint8_t union_master = 0, union_slave = 0;
	int i, j, k;

	if (config->bNumInterfaces < 2)
		return false;
	for (i = 0; i < config->bNumInterfaces; i++) {
		const struct libusb_interface *iface = &config->interface[i];
		for (j = 0; j < iface->num_altsetting; j++) {
			const struct libusb_interface_descriptor *alt =
			    &iface->altsetting[j];
			if (alt->bInterfaceClass == 0x02 &&
			    alt->bInterfaceSubClass == 0x02 &&
			    alt->bInterfaceProtocol == 0xff) {
				if (found_control || alt->bNumEndpoints != 1 ||
				    (alt->endpoint[0].bmAttributes & 3) !=
				    LIBUSB_TRANSFER_TYPE_INTERRUPT ||
				    (alt->endpoint[0].bEndpointAddress & LIBUSB_ENDPOINT_DIR_MASK)
				    != LIBUSB_ENDPOINT_IN ||
				    (alt->endpoint[0].wMaxPacketSize != 8 &&
				    alt->endpoint[0].wMaxPacketSize != 16)) {
					return false;
				}
				for (k = 0; k < alt->extra_length;) {
					int descriptor_len = alt->extra[k];

					if (alt->extra_length - k < 3 || descriptor_len < 3 ||
					    descriptor_len >
					    alt->extra_length - k)
						return false;
					if (alt->extra[k + 1] == 0x24 &&
					    alt->extra[k + 2] == 0x06) {
						if (found_union || descriptor_len != 5)
							return false;
						found_union = true;
						union_master = alt->extra[k + 3];
						union_slave = alt->extra[k + 4];
					}
					k += descriptor_len;
				}
				found_control = true;
				rndis->control_if = alt->bInterfaceNumber;
				rndis->status_ep = alt->endpoint[0].bEndpointAddress;
			}
		}
	}
	if (!found_control || !found_union ||
	    union_master != rndis->control_if)
		return false;
	for (i = 0; i < config->bNumInterfaces; i++) {
		const struct libusb_interface *iface = &config->interface[i];
		for (j = 0; j < iface->num_altsetting; j++) {
			const struct libusb_interface_descriptor *alt =
			    &iface->altsetting[j];
			if (alt->bInterfaceNumber == union_slave &&
			    alt->bInterfaceClass == 0x0a &&
			    alt->bInterfaceSubClass == 0 &&
			    alt->bInterfaceProtocol == 0 &&
			    alt->bNumEndpoints == 2) {
				uint8_t in = 0, out = 0;
				for (k = 0; k < 2; k++) {
					const struct libusb_endpoint_descriptor *ep =
					    &alt->endpoint[k];
					if ((ep->bmAttributes & 3) != LIBUSB_TRANSFER_TYPE_BULK ||
					    (ep->wMaxPacketSize != 64 &&
					    ep->wMaxPacketSize != 512))
						return false;
					if (ep->bEndpointAddress & LIBUSB_ENDPOINT_IN)
						in = ep->bEndpointAddress;
					else
						out = ep->bEndpointAddress;
				}
				if (found_data || in == 0 || out == 0) {
					return false;
				}
				found_data = true;
				rndis->data_if = alt->bInterfaceNumber;
				rndis->data_alt = alt->bAlternateSetting;
				rndis->bulk_in = in;
				rndis->bulk_out = out;
			}
		}
	}
	if (!found_data ||
	    rndis->control_if == rndis->data_if ||
	    union_slave != rndis->data_if) {
		return false;
	}
	return true;
}

static bool
has_unique_rndis_configuration(unsigned matches)
{
	return matches == 1;
}

static void
format_rndis_descriptor(char *text, size_t size,
	const struct libusb_config_descriptor *config, uint8_t index)
{
	size_t used = 0;
	int i, j, k;

#define APPEND(...) do { \
	if (used < size) { \
		int written = snprintf(text + used, size - used, __VA_ARGS__); \
		if (written > 0) \
			used += (size_t)written < size - used ? (size_t)written : size - used; \
	} \
} while (0)
	APPEND("config[%u] value=%u interfaces=%u attributes=%02x max-power=%u",
	    index, config->bConfigurationValue, config->bNumInterfaces,
	    config->bmAttributes, config->MaxPower);
	for (i = 0; i < config->bNumInterfaces; i++) {
		const struct libusb_interface *iface = &config->interface[i];

		for (j = 0; j < iface->num_altsetting; j++) {
			const struct libusb_interface_descriptor *alt =
			    &iface->altsetting[j];

			APPEND("; if=%u alt=%u class=%02x subclass=%02x protocol=%02x endpoints=%u extra=%d",
			    alt->bInterfaceNumber, alt->bAlternateSetting,
			    alt->bInterfaceClass, alt->bInterfaceSubClass,
			    alt->bInterfaceProtocol, alt->bNumEndpoints, alt->extra_length);
			for (k = 0; k < alt->bNumEndpoints; k++)
				APPEND(" ep=%02x/%02x/%u", alt->endpoint[k].bEndpointAddress,
				    alt->endpoint[k].bmAttributes,
				    alt->endpoint[k].wMaxPacketSize);
			for (k = 0; k < alt->extra_length; k++)
				APPEND("%s%02x", k == 0 ? " raw=" : "",
				    alt->extra[k]);
			for (k = 0; k + 5 <= alt->extra_length; k += alt->extra[k]) {
				if (alt->extra[k] < 3)
					break;
				if (alt->extra[k] == 5 && alt->extra[k + 1] == 0x24 &&
				    alt->extra[k + 2] == 0x06)
					APPEND(" union=%u:%u", alt->extra[k + 3], alt->extra[k + 4]);
			}
		}
	}
#undef APPEND
}

static void
log_rndis_descriptor_diagnostics(libusb_device *device, uint8_t configurations)
{
	struct libusb_config_descriptor *config;
	char text[1024];
	uint8_t i;

	for (i = 0; i < configurations; i++) {
		config = NULL;
		if (libusb_get_config_descriptor(device, i, &config) != LIBUSB_SUCCESS ||
		    config == NULL)
			continue;
		format_rndis_descriptor(text, sizeof(text), config, i);
		log_line("RNDIS descriptor rejection: %s", text);
		libusb_free_config_descriptor(config);
	}
}

static bool
parse_rndis_descriptors(libusb_device *device, struct rndis_device *rndis,
	uint8_t *configuration)
{
	struct libusb_device_descriptor descriptor;
	struct libusb_config_descriptor *config;
	struct rndis_device candidate;
	unsigned matches = 0;
	uint8_t i;

	if (libusb_get_device_descriptor(device, &descriptor) != LIBUSB_SUCCESS ||
	    descriptor.idVendor != TI_VID || descriptor.idProduct != expected_usb_pid ||
	    !stage_accepts_configurations(log_session, descriptor.bNumConfigurations) ||
	    (mode.legacy_uboot && log_session == 3 && descriptor.bNumConfigurations != 2)) {
		log_line("device descriptor is not the expected AM335x RNDIS device");
		return false;
	}
	for (i = 0; i < descriptor.bNumConfigurations; i++) {
		config = NULL;
		if (libusb_get_config_descriptor(device, i, &config) != LIBUSB_SUCCESS ||
		    config == NULL)
			continue;
		/* USB permits empty configurations; they cannot be RNDIS candidates. */
		if (config->bNumInterfaces == 0) {
			libusb_free_config_descriptor(config);
			continue;
		}
		memset(&candidate, 0, sizeof(candidate));
		if (parse_rndis_configuration(config, &candidate)) {
			*rndis = candidate;
			*configuration = config->bConfigurationValue;
			matches++;
		}
		libusb_free_config_descriptor(config);
	}
	if (!has_unique_rndis_configuration(matches)) {
		log_line("device must expose exactly one two-interface RNDIS configuration");
		log_rndis_descriptor_diagnostics(device, descriptor.bNumConfigurations);
		return false;
	}
	return true;
}

static bool
rndis_open(struct hotplug_session *session, struct rndis_device *rndis)
{
	uint8_t configuration;
	int active = 0, rc;

	memset(rndis, 0, sizeof(*rndis));
	if (!parse_rndis_descriptors(session->device, rndis, &configuration))
		return false;
	/*
	 * After the parse, which overwrites the whole struct: with no context, libusb pumps its
	 * implicit default one, the first context still open, which after a restart from the ROM
	 * is already gone (W45).
	 */
	rndis->ctx = session->ctx;
	/* An access error is udev's rule not applied to the node yet: wait for it (UDEV_WAIT_MS). */
	rc = libusb_open(session->device, &rndis->handle);
	unsigned waits = 0;
	for (; rc == LIBUSB_ERROR_ACCESS && waits < UDEV_WAIT_MS / UDEV_RETRY_MS; waits++) {
		nanosleep(&(struct timespec){ .tv_nsec = UDEV_RETRY_MS * 1000000L }, NULL);
		rc = libusb_open(session->device, &rndis->handle);
	}
	if (waits > 0)
		log_line("waited %u ms for udev to open up the node", waits * UDEV_RETRY_MS);
	if (rc != LIBUSB_SUCCESS) {
		log_line("cannot open USB device: %s", libusb_error_name(rc));
		if (rc == LIBUSB_ERROR_ACCESS)
			log_line("install recovery/loader/70-soundtap-rom-usb.rules and reload udev rules");
		return false;
	}
	log_line("USB handle opened");
	rc = libusb_set_auto_detach_kernel_driver(rndis->handle, 1);
	if (rc != LIBUSB_SUCCESS && rc != LIBUSB_ERROR_NOT_SUPPORTED) {
		log_line("cannot enable kernel-driver detach: %s", libusb_error_name(rc));
		return false;
	}
	if (libusb_get_configuration(rndis->handle, &active) != LIBUSB_SUCCESS ||
	    (active != configuration &&
	    libusb_set_configuration(rndis->handle, configuration) != LIBUSB_SUCCESS)) {
		log_line("cannot select exact RNDIS configuration %u", configuration);
		return false;
	}
	log_line("RNDIS configuration %u active", configuration);
	/*
	 * The host's own rndis_host may be binding this same new device at this very moment, and the claim
	 * then fails once or twice. A gadget that is only there for a moment (U-Boot's last words before it
	 * resets) has to be caught on the first try, so retry here, for far less time than that moment lasts.
	 */
	for (unsigned try = 0;; try++) {
		int claimed = libusb_claim_interface(rndis->handle, rndis->control_if);

		if (claimed == LIBUSB_SUCCESS)
			claimed = libusb_claim_interface(rndis->handle, rndis->data_if);
		if (claimed == LIBUSB_SUCCESS && rndis->data_alt != 0)
			claimed = libusb_set_interface_alt_setting(rndis->handle, rndis->data_if, rndis->data_alt);
		if (claimed == LIBUSB_SUCCESS)
			break;
		(void)libusb_release_interface(rndis->handle, rndis->data_if);
		(void)libusb_release_interface(rndis->handle, rndis->control_if);
		if (try >= 20) {
			log_line("cannot claim exact RNDIS interfaces: %s", libusb_error_name(claimed));
			return false;
		}
		nanosleep(&(struct timespec){ .tv_nsec = 25000000L }, NULL);
	}
	log_line("RNDIS endpoints control-if=%u data-if=%u status=0x%02x in=0x%02x out=0x%02x",
	    rndis->control_if, rndis->data_if, rndis->status_ep,
	    rndis->bulk_in, rndis->bulk_out);
	return true;
}

static void
rndis_close(struct rndis_device *rndis)
{
	if (rndis->handle != NULL) {
		(void)libusb_release_interface(rndis->handle, rndis->data_if);
		(void)libusb_release_interface(rndis->handle, rndis->control_if);
		libusb_close(rndis->handle);
	}
	memset(rndis, 0, sizeof(*rndis));
}

static void LIBUSB_CALL
notification_complete(struct libusb_transfer *transfer) /* cppcheck-suppress constParameterCallback ; libusb fixes the callback type */
{
	struct notification *notification = transfer->user_data;

	notification->status = transfer->status;
	notification->actual_length = transfer->actual_length;
	notification->complete = true;
}

static bool
valid_rndis_notification(const struct rndis_device *rndis,
	const struct notification *notification)
{
	bool cdc_notification;
	bool spl_notification;

	/* libusb API enum: status 6 is overflow, not a valid RNDIS notification. */
	cdc_notification = notification->status == LIBUSB_TRANSFER_COMPLETED &&
	    notification->actual_length == 8 && notification->bytes[0] == 0xa1 &&
	    notification->bytes[1] == 0x01 && notification->bytes[2] == 0 &&
	    notification->bytes[3] == 0 &&
	    notification->bytes[4] == rndis->control_if &&
	    notification->bytes[5] == 0 && notification->bytes[6] == 0 &&
	    notification->bytes[7] == 0;
	spl_notification = uses_spl_rndis_notification() &&
	    notification->status == LIBUSB_TRANSFER_COMPLETED &&
	    notification->actual_length == 8 && notification->bytes[0] == 1 &&
	    notification->bytes[1] == 0 && notification->bytes[2] == 0 &&
	    notification->bytes[3] == 0 && notification->bytes[4] == 0 &&
	    notification->bytes[5] == 0 && notification->bytes[6] == 0 &&
	    notification->bytes[7] == 0;
	return cdc_notification || spl_notification;
}

static bool
rndis_command(struct rndis_device *rndis, const uint8_t *command,
	size_t command_len, uint8_t *response, size_t response_capacity,
	int *response_len)
{
	struct notification notification = {0};
	struct libusb_transfer *transfer;
	uint64_t deadline;
	bool submitted = false;
	int rc;

	transfer = libusb_alloc_transfer(0);
	if (transfer == NULL)
		return false;
	libusb_fill_interrupt_transfer(transfer, rndis->handle, rndis->status_ep,
	    notification.bytes, sizeof(notification.bytes), notification_complete,
	    &notification, USB_COMMAND_TIMEOUT_MS);
	if (!mode.serialized_usbip) {
		rc = libusb_submit_transfer(transfer);
		if (rc != LIBUSB_SUCCESS) {
			log_line("cannot arm RNDIS status endpoint: %s", libusb_error_name(rc));
			libusb_free_transfer(transfer);
			return false;
		}
		submitted = true;
	}
	rc = libusb_control_transfer(rndis->handle, 0x21, 0x00, 0,
	    rndis->control_if, (unsigned char *)(uintptr_t)command,
	    (uint16_t)command_len, USB_COMMAND_TIMEOUT_MS);
	if (mode.serialized_usbip && rc == (int)command_len) {
		int submit_rc = libusb_submit_transfer(transfer);
		if (submit_rc != LIBUSB_SUCCESS) {
			log_line("cannot read queued RNDIS status: %s",
			    libusb_error_name(submit_rc));
			libusb_free_transfer(transfer);
			return false;
		}
		submitted = true;
	}
	if (rc != (int)command_len) {
		log_line("RNDIS command send failed: %s", rc < 0 ?
		    libusb_error_name(rc) : "short control transfer");
		if (!submitted) {
			libusb_free_transfer(transfer);
			return false;
		}
		(void)libusb_cancel_transfer(transfer);
	}
	deadline = now_ms() + USB_COMMAND_TIMEOUT_MS;
	while (!notification.complete && now_ms() < deadline) {
		struct timeval timeout = { .tv_sec = 0, .tv_usec = 5000 };
		(void)libusb_handle_events_timeout(rndis->ctx, &timeout);
	}
	if (!notification.complete) {
		uint64_t cancel_deadline = now_ms() + 100;

		(void)libusb_cancel_transfer(transfer);
		/* cppcheck-suppress knownConditionTrueFalse ; notification_complete sets it inside libusb_handle_events_timeout */
		while (!notification.complete && now_ms() < cancel_deadline) {
			struct timeval timeout = { .tv_sec = 0, .tv_usec = 5000 };
			(void)libusb_handle_events_timeout(rndis->ctx, &timeout);
		}
		/* cppcheck-suppress knownConditionTrueFalse ; as above */
		if (!notification.complete) {
			log_line("RNDIS status cancellation did not complete within 100ms; terminating safely");
			_exit(EXIT_FAILURE);
		}
	}
	if (rc != (int)command_len ||
	    !valid_rndis_notification(rndis, &notification)) {
		if (!(mode.serialized_usbip && strcmp(log_stage, "ROM") == 0 &&
		    rc == (int)command_len)) {
			log_line("invalid RNDIS notification send=%d status=%d length=%d bytes=%02x%02x%02x%02x%02x%02x%02x%02x:%02x%02x%02x%02x%02x%02x%02x%02x",
			    rc, notification.status, notification.actual_length,
			    notification.bytes[0], notification.bytes[1],
			    notification.bytes[2], notification.bytes[3],
			    notification.bytes[4], notification.bytes[5],
			    notification.bytes[6], notification.bytes[7],
			    notification.bytes[8], notification.bytes[9],
			    notification.bytes[10], notification.bytes[11],
			    notification.bytes[12], notification.bytes[13],
			    notification.bytes[14], notification.bytes[15]);
			libusb_free_transfer(transfer);
			return false;
		}
		log_line("ROM omitted status notification; polling encapsulated response");
	}
	libusb_free_transfer(transfer);
	/* GET is intentionally issued only after the async notification is consumed. */
	rc = libusb_control_transfer(rndis->handle, 0xa1, 0x01, 0,
	    rndis->control_if, response, (uint16_t)response_capacity,
	    USB_COMMAND_TIMEOUT_MS);
	if (rc <= 0) {
		log_line("RNDIS response GET failed: %s", libusb_error_name(rc));
		return false;
	}
	*response_len = rc;
	return true;
}

static bool
rndis_initialize(struct rndis_device *rndis)
{
	uint8_t command[32] = {0}, response[128] = {0};
	uint32_t request_id;
	int length;

	request_id = ++rndis->request_id;
	put_le32(command, 2);
	put_le32(command + 4, 24);
	put_le32(command + 8, request_id);
	put_le32(command + 12, 1);
	put_le32(command + 16, 0);
	put_le32(command + 20, RNDIS_MAX_TRANSFER);
	if (!rndis_command(rndis, command, 24, response, sizeof(response), &length) ||
	    length < 52 || get_le32(response) != 0x80000002 ||
	    get_le32(response + 4) < 52 || get_le32(response + 4) > (uint32_t)length ||
	    get_le32(response + 8) != request_id || get_le32(response + 12) != 0 ||
	    get_le32(response + 28) != 0 || get_le32(response + 32) < 1 ||
	    get_le32(response + 36) < 576) {
		log_line("invalid RNDIS initialize completion");
		return false;
	}
	memset(command, 0, sizeof(command));
	request_id = ++rndis->request_id;
	put_le32(command, 5);
	put_le32(command + 4, 32);
	put_le32(command + 8, request_id);
	put_le32(command + 12, 0x0001010e); /* OID_GEN_CURRENT_PACKET_FILTER */
	put_le32(command + 16, 4);
	put_le32(command + 20, 20);
	put_le32(command + 28, 0x0f);
	if (!rndis_command(rndis, command, 32, response, sizeof(response), &length) ||
	    length < 16 || get_le32(response) != 0x80000005 ||
	    get_le32(response + 4) != 16 ||
	    get_le32(response + 8) != request_id || get_le32(response + 12) != 0) {
		log_line("invalid RNDIS packet-filter completion");
		return false;
	}
	log_line("RNDIS initialized packet-filter=0x0f");
	return true;
}

static bool
rndis_send_ethernet(struct rndis_device *rndis, const uint8_t *packet,
	size_t packet_len)
{
	uint8_t transfer[44 + 1600] = {0};
	int actual, rc;

	if (packet_len > sizeof(transfer) - 44)
		return false;
	put_le32(transfer, 1);
	put_le32(transfer + 4, (uint32_t)(44 + packet_len));
	put_le32(transfer + 8, 36);
	put_le32(transfer + 12, (uint32_t)packet_len);
	memcpy(transfer + 44, packet, packet_len);
	rc = libusb_bulk_transfer(rndis->handle, rndis->bulk_out, transfer,
	    (int)(44 + packet_len), &actual, rndis_write_timeout_ms);
	if (rc != LIBUSB_SUCCESS || actual != (int)(44 + packet_len)) {
		log_line("RNDIS bulk write failed: %s", libusb_error_name(rc));
		return false;
	}
	return true;
}

static int
rndis_receive_ethernet(struct rndis_device *rndis, uint8_t *packet,
	size_t capacity, unsigned timeout_ms)
{
	uint8_t transfer[RNDIS_MAX_TRANSFER];
	static unsigned skipped_messages;
	size_t data_offset, data_len;
	enum rndis_message kind;
	int actual, rc;

	rc = libusb_bulk_transfer(rndis->handle, rndis->bulk_in, transfer,
	    sizeof(transfer), &actual, timeout_ms);
	if (rc == LIBUSB_ERROR_TIMEOUT)
		return 0;
	if (rc != LIBUSB_SUCCESS) {
		log_line("RNDIS bulk read failed: %s", libusb_error_name(rc));
		return -1;
	}
	kind = rndis_parse_message(transfer, (size_t)actual, capacity, &data_offset, &data_len);
	if (kind == RNDIS_PACKET) {
		memcpy(packet, transfer + data_offset, data_len);
		return (int)data_len;
	}
	/*
	 * Not a packet: skipped like a read that timed out, so an upload goes on and the board
	 * resends what was not acknowledged. This used to be a read error, which ended an upload
	 * silently in the middle of a piece.
	 */
	if (skipped_messages++ < 16)
		log_line("RNDIS message skipped: %d bytes, type 0x%x, kind %d", actual,
		    actual >= 4 ? get_le32(transfer) : 0, (int)kind);
	return 0;
}

static bool
send_udp(struct rndis_device *rndis, const uint8_t dst_mac[6],
	const uint8_t src_ip[4], const uint8_t dst_ip[4], uint16_t src_port,
	uint16_t dst_port, const uint8_t *payload, size_t payload_len,
	uint16_t *ip_id)
{
	uint8_t frame[1600];
	size_t frame_len = build_udp_frame(frame, sizeof(frame), dst_mac, host_mac,
	    src_ip, dst_ip, src_port, dst_port, payload, payload_len, (*ip_id)++);
	return frame_len != 0 && rndis_send_ethernet(rndis, frame, frame_len);
}

static bool
serve_image(struct rndis_device *rndis, const struct image *image)
{
	uint8_t packet[1600], payload[600], peer_mac[6] = {0};
	struct udp_frame frame;
	struct bootp_request request;
	uint16_t ip_id = 1, client_port = 0, block = 1, ack;
	uint64_t request_deadline = now_ms() + REQUEST_DEADLINE_MS;
	uint64_t transfer_deadline;
	size_t offset = 0, payload_len;
	unsigned retries = 0;
	bool have_peer = false, rrq_received = false;
	char filename[128];

	while (!rrq_received && now_ms() < request_deadline) {
		int length = rndis_receive_ethernet(rndis, packet, sizeof(packet),
		    USB_BULK_TIMEOUT_MS);
		struct arp_request arp;

		if (length < 0)
			return false;
		if (length == 0)
			continue;
		if (parse_arp_request(packet, (size_t)length, &arp)) {
			if (!have_peer || memcmp(peer_mac, arp.sender_mac, 6) != 0 ||
			    memcmp(arp.sender_ip, client_ip, 4) != 0 ||
			    memcmp(arp.target_ip, server_ip, 4) != 0)
				return false;
			size_t arp_reply_len = build_arp_reply(packet, sizeof(packet), &arp,
			    host_mac, server_ip);

			if (arp_reply_len == 0 ||
			    !rndis_send_ethernet(rndis, packet, arp_reply_len))
				return false;
			log_line("ARP reply for boot server");
			continue;
		}
		if (!parse_udp_frame(packet, (size_t)length, &frame))
			continue;
		if (frame.dst_port == 67 && frame.src_port == 68 &&
		    parse_bootp_request(frame.payload, frame.payload_len, &request)) {
			uint8_t reply_type = request.dhcp_type == 1 ? 2 :
			    request.dhcp_type == 3 ? 5 : 0;
			if (request.hardware_len != 6 ||
			    memcmp(request.client_mac, frame.src_mac, 6) != 0) {
				log_line("BOOTP hardware identity does not match Ethernet source");
				return false;
			}
			if (request.dhcp_type != 0 && reply_type == 0) {
				log_line("unsupported DHCP message type %u", request.dhcp_type);
				return false;
			}
			if (have_peer && memcmp(peer_mac, frame.src_mac, 6) != 0) {
				log_line("BOOTP client changed during stage");
				return false;
			}
			memcpy(peer_mac, frame.src_mac, 6);
			have_peer = true;
			payload_len = build_bootp_reply(payload, sizeof(payload), &request,
			    server_ip, client_ip, image->name, reply_type);
			if (payload_len == 0 || !send_udp(rndis, broadcast_mac, server_ip,
			    broadcast_ip, 67, 68, payload, payload_len, &ip_id))
				return false;
			log_line("BOOTP reply file=%s%s", image->name,
			    reply_type == 2 ? " offer" : reply_type == 5 ? " ack" : "");
			continue;
		}
		/* U-Boot's netconsole, if the image was told to use it: the only way to
		 * read what a U-Boot on this board is doing, since the WLA has no UART. */
		if (frame.dst_port == 6666 && frame.payload_len > 0) {
			char line[513];
			size_t n = frame.payload_len < sizeof(line) - 1 ?
			    frame.payload_len : sizeof(line) - 1;

			memcpy(line, frame.payload, n);
			line[n] = '\0';
			for (size_t i = 0; i < n; i++)
				if (line[i] == '\r' || line[i] == '\n')
					line[i] = ' ';
			log_line("uboot: %s", line);
			continue;
		}
		if (frame.dst_port == 69 && parse_tftp_rrq(frame.payload,
		    frame.payload_len, filename, sizeof(filename))) {
			if (accept_any_filename && strcmp(filename, image->name) != 0)
				log_line("serving %s for requested file=%s",
				    image->name, filename);
			if (!have_peer || memcmp(peer_mac, frame.src_mac, 6) != 0 ||
			    !tftp_filename_allowed(filename, image) ||
			    memcmp(frame.src_ip, client_ip, 4) != 0 ||
			    memcmp(frame.dst_ip, server_ip, 4) != 0 ||
			    memcmp(frame.dst_mac, host_mac, 6) != 0) {
				log_line("rejected unexpected TFTP RRQ");
				return false;
			}
			client_port = frame.src_port;
			rrq_received = true;
		}
	}
	if (!rrq_received) {
		log_line("request deadline expired before exact %s RRQ",
		    image->name);
		return false;
	}
	log_line("TFTP RRQ accepted file=%s size=%zu", image->name, image->size);
	/* A multi-megabyte payload (kernel FIT) needs a deadline that grows with
	 * it: the measured rate is ~700 blocks/s, so 5 ms per block is a floor of
	 * ~100 KB/s with room to spare. */
	transfer_deadline = now_ms() + (strcmp(image->name, "MLO") == 0 ?
	    MLO_TRANSFER_DEADLINE_MS :
	    UBOOT_TRANSFER_DEADLINE_MS + 5 * (image->size / 512 + 1));
	for (;;) {
		if (now_ms() >= transfer_deadline) {
			log_line("whole-transfer deadline reached at block=%u", block);
			return false;
		}
		size_t chunk = image->size - offset;
		if (chunk > 512)
			chunk = 512;
		payload_len = build_tftp_data(payload, sizeof(payload), block,
		    image->data + offset, chunk);
		if (!send_udp(rndis, peer_mac, server_ip, client_ip, 69, client_port,
		    payload, payload_len, &ip_id))
			return false;
		for (;;) {
			int length = rndis_receive_ethernet(rndis, packet, sizeof(packet),
			    TFTP_TIMEOUT_MS);
			if (now_ms() >= transfer_deadline) {
				log_line("whole-transfer deadline reached waiting for block=%u",
				    block);
				return false;
			}
			if (length < 0)
				return false;
			if (length > 0 && parse_udp_frame(packet, (size_t)length, &frame) &&
			    frame.src_port == client_port && frame.dst_port == 69 &&
			    memcmp(frame.src_mac, peer_mac, 6) == 0 &&
			    memcmp(frame.src_ip, client_ip, 4) == 0 &&
			    memcmp(frame.dst_mac, host_mac, 6) == 0 &&
			    memcmp(frame.dst_ip, server_ip, 4) == 0 &&
			    parse_tftp_ack(frame.payload, frame.payload_len, &ack)) {
				if (ack == block)
					break;
				if (ack != (uint16_t)(block - 1)) {
					log_line("invalid TFTP ACK block=%u expected=%u", ack, block);
					return false;
				}
			}
			if (++retries > TFTP_RETRIES) {
				log_line("TFTP retry limit reached at block=%u", block);
				return false;
			}
			if (!send_udp(rndis, peer_mac, server_ip, client_ip, 69,
			    client_port, payload, payload_len, &ip_id))
				return false;
		}
		retries = 0;
		offset += chunk;
		if (chunk < 512)
			break;
		if (block == UINT16_MAX) {
			log_line("TFTP block number overflow");
			return false;
		}
		block++;
	}
	log_line("TFTP complete file=%s blocks=%u bytes=%zu", image->name,
	    block, offset);
	return true;
}

static bool
wait_for_stage_disconnect(struct rndis_device *rndis)
{
	uint8_t buffer[64];
	int actual = 0;
	int rc;

	rc = libusb_bulk_transfer(rndis->handle, rndis->bulk_in, buffer,
	    sizeof(buffer), &actual, SPL_HANDOFF_WAIT_MS);
	if (rc == LIBUSB_ERROR_NO_DEVICE || rc == LIBUSB_ERROR_IO ||
	    rc == LIBUSB_ERROR_PIPE) {
		log_line("stage USB session disconnected after transfer");
		return true;
	}
	log_line("stage did not disconnect after transfer: %s",
	    rc == LIBUSB_SUCCESS ? "unexpected data" : libusb_error_name(rc));
	return false;
}

/*
 * Serve watch_file once, to whoever just asked for it by name. Unlike the stage
 * transfer this has no pre-agreed peer: the requester is whatever U-Boot's netconsole
 * session is, so the reply goes back to the RRQ's own MAC and port.
 */
/*
 * The first block of a watch-mode transfer reliably hits one bulk-write timeout:
 * U-Boot has just sent its RRQ and has no OUT buffer queued yet. The stage path
 * never sees this because its peer is the ROM or the SPL, both of which sit
 * waiting. Retry rather than abandon the transfer.
 */
static bool
send_udp_retrying(struct rndis_device *rndis, const uint8_t *peer_mac,
	uint16_t client_port, const uint8_t *payload, size_t payload_len,
	uint16_t *ip_id)
{
	for (unsigned attempt = 0; attempt < 8; attempt++) {
		if (send_udp(rndis, peer_mac, server_ip, client_ip, 69, client_port,
		    payload, payload_len, ip_id))
			return true;
	}
	return false;
}

static bool
serve_watch_file(struct rndis_device *rndis, const struct udp_frame *rrq)
{
	uint8_t payload[600];
	uint8_t packet[1600];
	uint8_t peer_mac[6];
	uint16_t client_port = rrq->src_port;
	uint16_t block = 1;
	uint16_t ip_id = 0x3000;
	size_t offset = 0;
	unsigned retries = 0;
	uint64_t deadline = now_ms() + UBOOT_TRANSFER_DEADLINE_MS +
	    5 * (watch_file.size / 512 + 1);

	memcpy(peer_mac, rrq->src_mac, sizeof(peer_mac));
	watch_file_requested = true;
	log_line("TFTP RRQ accepted (netconsole) file=%s size=%zu", watch_file.name,
	    watch_file.size);
	for (;;) {
		struct udp_frame frame;
		size_t chunk;
		size_t payload_len;
		uint16_t ack;

		if (now_ms() >= deadline) {
			log_line("watch-file deadline reached at block=%u", block);
			return false;
		}
		chunk = watch_file.size - offset;
		if (chunk > 512)
			chunk = 512;
		payload_len = build_tftp_data(payload, sizeof(payload), block,
		    watch_file.data + offset, chunk);
		if (!send_udp_retrying(rndis, peer_mac, client_port, payload,
		    payload_len, &ip_id))
			return false;
		for (;;) {
			int length = rndis_receive_ethernet(rndis, packet, sizeof(packet),
			    TFTP_TIMEOUT_MS);

			if (now_ms() >= deadline) {
				log_line("watch-file deadline reached waiting for block=%u",
				    block);
				return false;
			}
			if (length < 0)
				return false;
			if (length > 0 && parse_udp_frame(packet, (size_t)length, &frame) &&
			    frame.src_port == client_port && frame.dst_port == 69 &&
			    memcmp(frame.src_mac, peer_mac, 6) == 0 &&
			    memcmp(frame.dst_mac, host_mac, 6) == 0 &&
			    parse_tftp_ack(frame.payload, frame.payload_len, &ack)) {
				if (ack == block)
					break;
				if (ack != (uint16_t)(block - 1)) {
					log_line("invalid watch-file ACK block=%u expected=%u",
					    ack, block);
					return false;
				}
			}
			if (++retries > TFTP_RETRIES) {
				log_line("watch-file retry limit reached at block=%u", block);
				return false;
			}
			if (!send_udp_retrying(rndis, peer_mac, client_port, payload,
			    payload_len, &ip_id))
				return false;
		}
		retries = 0;
		offset += chunk;
		if (chunk < 512)
			break;
		if (block == UINT16_MAX) {
			log_line("watch-file block number overflow");
			return false;
		}
		block++;
	}
	log_line("TFTP complete (netconsole) file=%s blocks=%u bytes=%zu",
	    watch_file.name, block, offset);
	return true;
}

/*
 * Receive one file the board sends us with `tftpput`, and write it to upload_dir.
 *
 * This exists because netconsole is a bad way to move megabytes: `md.b` and reassembling
 * hex from the log is too slow for a rootfs partition. U-Boot can put a region of RAM
 * straight to a TFTP server instead; this is that server.
 *
 * Writing is deliberately narrow: only when --upload-dir was given, only a plain file
 * name, and only inside that directory. The board is not a trusted peer.
 */
static bool
receive_upload(struct rndis_device *rndis, const struct udp_frame *wrq,
	const char *filename)
{
	uint8_t payload[16];
	uint8_t packet[1600];
	uint8_t peer_mac[6];
	char path[PATH_MAX];
	uint16_t client_port = wrq->src_port;
	uint16_t block = 0;
	uint16_t ip_id = 0x4000;
	size_t total = 0;
	unsigned retries = 0;
	uint64_t idle_deadline;
	FILE *out;
	bool done = false;

	if (filename[0] == '\0' || strchr(filename, '/') != NULL ||
	    strcmp(filename, ".") == 0 || strcmp(filename, "..") == 0) {
		log_line("refusing upload of unsafe file name");
		return true;
	}
	if ((size_t)snprintf(path, sizeof(path), "%s/%s", upload_dir, filename) >=
	    sizeof(path)) {
		log_line("refusing upload: path too long");
		return true;
	}
	out = fopen(path, "wb");
	if (out == NULL) {
		log_line("cannot open %s for upload: %s", path, strerror(errno));
		return true;
	}
	memcpy(peer_mac, wrq->src_mac, sizeof(peer_mac));
	log_line("TFTP WRQ accepted file=%s -> %s", filename, path);
	/*
	 * Acknowledge block 0 to open the transfer, then every data block. The board
	 * retransmits when an ACK is lost, so a repeat of the block just written is
	 * answered again rather than treated as an error.
	 */
	idle_deadline = now_ms() + UPLOAD_IDLE_TIMEOUT_MS;
	if (build_tftp_ack(payload, sizeof(payload), 0) == 0 ||
	    !send_udp_retrying(rndis, peer_mac, client_port, payload, 4, &ip_id)) {
		fclose(out);
		return false;
	}
	while (!done) {
		struct udp_frame frame;
		const uint8_t *data;
		size_t data_len;
		uint16_t got;
		int length;

		if (now_ms() >= idle_deadline) {
			log_line("upload idle timeout after %zu bytes", total);
			fclose(out);
			return false;
		}
		length = rndis_receive_ethernet(rndis, packet, sizeof(packet),
		    TFTP_TIMEOUT_MS);
		if (length < 0) {
			fclose(out);
			return false;
		}
		if (length == 0 || !parse_udp_frame(packet, (size_t)length, &frame) ||
		    frame.src_port != client_port || frame.dst_port != 69 ||
		    memcmp(frame.src_mac, peer_mac, 6) != 0 ||
		    memcmp(frame.dst_mac, host_mac, 6) != 0 ||
		    !parse_tftp_data(frame.payload, frame.payload_len, &got, &data,
		    &data_len)) {
			if (length == 0 && ++retries > TFTP_RETRIES) {
				log_line("upload stalled at block=%u", block);
				fclose(out);
				return false;
			}
			continue;
		}
		retries = 0;
		idle_deadline = now_ms() + UPLOAD_IDLE_TIMEOUT_MS;
		if (got == (uint16_t)(block + 1)) {
			if (data_len != 0 && fwrite(data, 1, data_len, out) != data_len) {
				log_line("write to %s failed: %s", path, strerror(errno));
				fclose(out);
				return false;
			}
			block = got;
			total += data_len;
			/* A block shorter than 512 bytes is the end of the file. */
			done = data_len < 512;
		} else if (got != block) {
			log_line("out-of-order upload block=%u expected=%u", got,
			    (uint16_t)(block + 1));
			continue;
		}
		if (build_tftp_ack(payload, sizeof(payload), got) == 0 ||
		    !send_udp_retrying(rndis, peer_mac, client_port, payload, 4,
		    &ip_id)) {
			fclose(out);
			return false;
		}
	}
	if (fclose(out) != 0) {
		log_line("closing %s failed: %s", path, strerror(errno));
		return false;
	}
	log_line("TFTP upload complete file=%s bytes=%zu", filename, total);
	return true;
}

/* Log one netconsole datagram as one line; whether it holds `marker`, the line that ends a watch. */
static bool
log_netconsole(const uint8_t *payload, size_t length, const char *marker)
{
	char line[513];
	size_t n = length < sizeof(line) - 1 ? length : sizeof(line) - 1;

	memcpy(line, payload, n);
	line[n] = '\0';
	for (size_t i = 0; i < n; i++)
		if (line[i] == '\r' || line[i] == '\n')
			line[i] = ' ';
	log_line("uboot: %s", line);
	return marker != NULL && strstr(line, marker) != NULL;
}

/*
 * Read frames from a stage that has nothing left to serve, purely to print what
 * the board says. U-Boot on this hardware has no UART, so its netconsole over
 * this same gadget is the only way to watch a bootcmd succeed or fail.
 */
static bool
watch_netconsole(struct hotplug_session *session, uint64_t deadline,
	const char *marker, bool *gone)
{
	struct rndis_device rndis;
	uint8_t packet[1600];
	unsigned read_errors = 0;
	uint64_t first_read_error = 0;
	uint64_t last_read_error_log = 0;
	bool found = false;

	if (!rndis_open(session, &rndis)) {
		rndis_close(&rndis);
		return false;
	}
	if (!rndis_initialize(&rndis)) {
		rndis_close(&rndis);
		return false;
	}
	/* U-Boot's gadget, not the ROM's: give a write room to be re-armed. */
	rndis_write_timeout_ms = 2000;
	log_line("watching netconsole for %us",
	    (unsigned)((deadline - now_ms()) / 1000));
	while (now_ms() < deadline) {
		struct udp_frame frame;
		struct arp_request arp;
		int length = rndis_receive_ethernet(&rndis, packet, sizeof(packet),
		    USB_BULK_TIMEOUT_MS);

		/*
		 * A read error must not end a long capture silently: ride out a burst of
		 * them and say so; give up only if they keep coming.
		 */
		if (length < 0) {
			uint64_t now = now_ms();

			if (read_errors == 0)
				first_read_error = now;
			read_errors++;
			if (gone != NULL && now - first_read_error > WATCH_REATTACH_AFTER_MS) {
				log_line("netconsole gadget gone after %ums: waiting for its next generation",
				    (unsigned)(now - first_read_error));
				*gone = true;
				break;
			}
			if (now - first_read_error > WATCH_READ_ERROR_GRACE_MS) {
				log_line("netconsole read failing for %ums (%u errors); giving up",
				    (unsigned)(now - first_read_error), read_errors);
				break;
			}
			/*
			 * These come back instantly, so counting them is meaningless: a
			 * gadget busy right after a transfer produced 65 in 35 ms and ended
			 * a backup that was working. What matters is how long the failure
			 * lasts, and not spinning while it does.
			 */
			if (read_errors == 1 || now - last_read_error_log >= 2000) {
				log_line("netconsole read errors for %ums (%u so far), retrying",
				    (unsigned)(now - first_read_error), read_errors);
				last_read_error_log = now;
			}
			nanosleep(&(struct timespec){ .tv_nsec = 1000000L }, NULL);
			continue;
		}
		if (read_errors != 0)
			log_line("netconsole recovered after %u read errors", read_errors);
		read_errors = 0;
		if (length == 0)
			continue;
		/*
		 * U-Boot's netconsole has to resolve ncip before it can send a single
		 * byte, so a watcher that only listens hears nothing. Answer ARP for
		 * the boot server exactly as the transfer path does.
		 */
		if (parse_arp_request(packet, (size_t)length, &arp)) {
			size_t reply_len;

			if (memcmp(arp.target_ip, server_ip, IPV4_ADDR_LEN) != 0)
				continue;
			reply_len = build_arp_reply(packet, sizeof(packet), &arp,
			    host_mac, server_ip);
			if (reply_len == 0 ||
			    !rndis_send_ethernet(&rndis, packet, reply_len))
				break;
			log_line("ARP reply for boot server (netconsole)");
			continue;
		}
		if (!parse_udp_frame(packet, (size_t)length, &frame))
			continue;
		if (upload_dir != NULL && frame.dst_port == 69) {
			char filename[128];

			if (parse_tftp_wrq(frame.payload, frame.payload_len, filename,
			    sizeof(filename))) {
				if (!receive_upload(&rndis, &frame, filename))
					break;
				continue;
			}
		}
		if (have_watch_file && frame.dst_port == 69) {
			char filename[128];

			if (parse_tftp_rrq(frame.payload, frame.payload_len, filename,
			    sizeof(filename))) {
				if (strcmp(filename, watch_file.name) != 0) {
					log_line("watch-file RRQ for unknown file=%s", filename);
					continue;
				}
				if (!serve_watch_file(&rndis, &frame))
					break;
				continue;
			}
		}
		/* The marker ends the watch; nothing after it is waited for. */
		if (frame.dst_port == 6666 && frame.payload_len > 0 &&
		    log_netconsole(frame.payload, frame.payload_len, marker)) {
			found = true;
			break;
		}
	}
	rndis_write_timeout_ms = USB_BULK_TIMEOUT_MS;
	rndis_close(&rndis);
	if (gone != NULL && *gone)
		return false;
	return marker == NULL || found;
}

/*
 * From the ROM, which has the MLO, to the SPL on the same port: the ROM's gadget leaves the bus
 * (an SPL that takes USB over in place keeps it), and the SPL's arrives at a new address.
 * Mainline SPL can take over 20 seconds to re-enumerate after the ROM leaves. Poll for its
 * gadget, as stage 3 does: hotplug arrivals do not reach a container outside the host's network
 * namespace, and once the SPL power-cycles the PHY its gadget arrives after this session starts.
 */
static bool
spl_handoff(struct hotplug_session *rom, struct hotplug_session *spl,
	const struct usb_path *physical_path)
{
	uint8_t rom_address = libusb_get_device_address(rom->device);
	uint64_t deadline;
	bool found = false;
	char path_text[40];

	if (needs_rom_departure(mode.usb_spl) &&
	    !pump_events_until(rom, true, now_ms() + DEPARTURE_WAIT_MS)) {
		log_line("ROM device did not depart after MLO");
		return false;
	}
	log_line("closing ROM libusb session after handoff");
	session_stop(rom);
	if (mode.usb_spl)
		nanosleep(&(struct timespec){ .tv_nsec = 500000000L }, NULL);
	/* The SPL gets a new Darwin/libusb session, while retaining the port pin. */
	log_stage = "SPL";
	deadline = now_ms() + SPL_HANDOFF_WAIT_MS;
	while (!found && now_ms() < deadline) {
		session_stop(spl);
		found = session_attach_present(spl, 2, physical_path, rom_address);
		if (!found)
			nanosleep(&(struct timespec){ .tv_sec = 1 }, NULL);
	}
	if (!found) {
		log_line("timed out waiting for expected TI USB generation");
		return false;
	}
	format_path(&spl->path, path_text, sizeof(path_text));
	log_line("device present path=%s", path_text);
	return true;
}

/*
 * Whether the board is back in its mask ROM, on the port it started on: RAM U-Boot resets
 * there when it gets no host, or when a dump's upload fails. Only the ROM's own layout counts,
 * so the SPL's gadget, with the same ids, is never taken for it.
 */
static bool
rom_is_back(struct hotplug_session *rom, const struct usb_path *physical_path)
{
	session_stop(rom);
	return session_attach_present(rom, 1, physical_path, 0);
}

/*
 * Wait until deadline for a board that never showed U-Boot's gadget to come back to the ROM.
 */
static bool
rom_comes_back(struct hotplug_session *rom, const struct usb_path *physical_path, uint64_t deadline)
{
	for (;;) {
		if (rom_is_back(rom, physical_path))
			return true;
		if (now_ms() >= deadline)
			return false;
		nanosleep(&(struct timespec){ .tv_sec = 1 }, NULL);
	}
}

/*
 * Whether a watch that lost U-Boot may start the board over: only for the USB SPL, only while
 * the marker it waits for is still missing, and never once U-Boot has asked for the watch file,
 * because a restore that has its blob may already be writing NAND.
 */
static bool
may_boot_again(unsigned boot, bool marker_wanted)
{
	return mode.usb_spl && marker_wanted && !watch_file_requested && boot < BOOT_ATTEMPTS;
}

enum uboot_watch { WATCH_DONE, WATCH_BOOT_AGAIN, WATCH_FAILED };

/*
 * Nothing to serve: U-Boot was told to boot from NAND or to dump it, and all we want is to read
 * its netconsole, to the marker, while it runs. WATCH_BOOT_AGAIN when it never got going and the
 * board is back in its ROM, which may_boot_again() allows for this boot: rom then holds the ROM
 * session again and third is stopped.
 */
static enum uboot_watch
watch_uboot(struct hotplug_session *rom, struct hotplug_session *spl, struct hotplug_session *third,
	const struct usb_path *physical_path, unsigned boot, const char *watch_marker)
{
	unsigned attempt = 0;
	bool marker_found = watch_marker == NULL;
	uint64_t watch_end = now_ms() + (uint64_t)netconsole_seconds * 1000;
	bool again = false;
	bool seen = false;
	bool rom_back = false;
	uint64_t last_contact = now_ms();
	uint64_t uboot_served = last_contact;

	log_stage = "UBOOT";
	device_wait_ms = 2500;
	session_stop(spl);
	/*
	 * Every net command in U-Boot halts the ethernet device, so each upload ends
	 * this generation of the gadget: attach to the next one and keep watching,
	 * to the one deadline, until the marker is seen.
	 */
	while (now_ms() < watch_end && watch_may_retry(attempt, UBOOT_STAGE_ATTEMPTS, seen, now_ms() - last_contact,
	    WATCH_NEXT_GADGET_GRACE_MS)) {
		bool gone = false;

		nanosleep(&(struct timespec){ .tv_sec = again ? 0 : 1,
		    .tv_nsec = again ? 300000000L : 0 }, NULL);
		session_stop(third);
		if (session_attach_present(third, 3, physical_path, 0)) {
			seen = true;
			if (watch_netconsole(third, watch_end, watch_marker, &gone)) {
				marker_found = true;
				break;
			}
			last_contact = now_ms();
			if (gone) {
				again = true;
				attempt = 0;
				continue;
			}
			attempt++;
			continue;
		}
		attempt++;
		log_line("attempt %u did not reach U-Boot's gadget", attempt);
		if (may_boot_again(boot, !marker_found) && rom_is_back(rom, physical_path)) {
			rom_back = true;
			break;
		}
	}
	if (!seen && !rom_back && may_boot_again(boot, !marker_found)) {
		log_line("waiting for the board to come back to the ROM");
		rom_back = rom_comes_back(rom, physical_path, uboot_served + ROM_BACK_WAIT_MS);
	}
	if (rom_back) {
		session_stop(third);
		return WATCH_BOOT_AGAIN;
	}
	if (!seen) {
		log_line("U-Boot's gadget never came up");
		return WATCH_FAILED;
	}
	if (!marker_found) {
		log_line("required netconsole marker not observed: %s", watch_marker);
		return WATCH_FAILED;
	}
	return WATCH_DONE;
}

static bool
run_stage(struct hotplug_session *session, const struct image *image,
	bool expect_disconnect)
{
	struct rndis_device rndis;
	bool ok;

	if (!rndis_open(session, &rndis)) {
		rndis_close(&rndis);
		return false;
	}
	ok = rndis_initialize(&rndis) && serve_image(&rndis, image);
	if (ok && expect_disconnect)
		ok = wait_for_stage_disconnect(&rndis);
	rndis_close(&rndis);
	return ok;
}

static bool
run_same_session(struct hotplug_session *session, const struct image *mlo,
	const struct image *uboot)
{
	struct rndis_device rndis;
	bool ok;

	if (!rndis_open(session, &rndis)) {
		rndis_close(&rndis);
		return false;
	}
	ok = rndis_initialize(&rndis) && serve_image(&rndis, mlo);
	if (ok) {
		log_stage = "SPL";
		log_session = 1;
		log_line("same-session transition; retaining initialized RNDIS data path");
		ok = serve_image(&rndis, uboot);
	}
	rndis_close(&rndis);
	return ok;
}

static void
usage(const char *program)
{
	fprintf(stderr,
    "usage: %s [--serialized-usbip|--same-session-usbip|--same-session-usb-spl|--rom-only-usbip|--spl-only-usbip|--uart-handoff|--usb-spl|--stock-wla] [--fit-payload|--capture-payload] [--legacy-uboot] [--mlo-sha256 HEX] --uboot-sha256 HEX /path/to/MLO /path/to/u-boot.img [--payload HEX /path/to/file] [--watch SECONDS] [--watch-file NAME HEX /path/to/NAME] [--watch-marker TEXT] [--upload-dir DIR] [--rounds N] [--check]\n",
	    program);
}

/*
 * The options that set the mode, ahead of everything else, and only in this order: one of rank
 * 0, then --legacy-uboot, then --fit-payload, then --capture-payload. parse_mode walks the table
 * once, so it stays sorted by rank. The two payload aliases have ranks of their own, so both are
 * taken and parse_args refuses the pair, its usage naming --capture-payload. Every rank 0 option
 * takes the serialized RNDIS notification order.
 */
static const struct mode_option {
	const char *flag;
	unsigned rank;
	struct mode mode;
} mode_options[] = {
	{ "--serialized-usbip", 0, { .serialized_usbip = true } },
	{ "--same-session-usbip", 0, { .stages = STAGES_SAME_SESSION, .serialized_usbip = true } },
	{ "--same-session-usb-spl", 0,
	  { .stages = STAGES_SAME_SESSION, .serialized_usbip = true, .usb_spl = true } },
	{ "--rom-only-usbip", 0, { .stages = STAGES_ROM_ONLY, .serialized_usbip = true } },
	{ "--spl-only-usbip", 0, { .stages = STAGES_SPL_ONLY, .serialized_usbip = true } },
	{ "--uart-handoff", 0,
	  { .stages = STAGES_ROM_ONLY, .serialized_usbip = true, .uart_handoff = true } },
	{ "--stock-wla", 0, { .serialized_usbip = true, .stock_wla = true } },
	{ "--usb-spl", 0, { .serialized_usbip = true, .usb_spl = true } },
	{ "--legacy-uboot", 1, { .legacy_uboot = true } },
	{ "--fit-payload", 2, { .fit_payload = true } },
	{ "--capture-payload", 3, { .capture_payload = true } },
};

static void
mode_add(struct mode *to, const struct mode *from)
{
	if (from->stages != STAGES_BOOT)
		to->stages = from->stages;
	to->serialized_usbip = to->serialized_usbip || from->serialized_usbip;
	to->uart_handoff = to->uart_handoff || from->uart_handoff;
	to->usb_spl = to->usb_spl || from->usb_spl;
	to->stock_wla = to->stock_wla || from->stock_wla;
	to->legacy_uboot = to->legacy_uboot || from->legacy_uboot;
	to->fit_payload = to->fit_payload || from->fit_payload;
	to->capture_payload = to->capture_payload || from->capture_payload;
}

/* Adds the mode options at the front of argv, after the program name, to mode; returns how many. */
static int
parse_mode(int argc, char **argv)
{
	unsigned rank = 0;
	int taken = 0;

	for (size_t i = 0; i < sizeof(mode_options) / sizeof(mode_options[0]); i++) {
		const struct mode_option *option = &mode_options[i];

		if (option->rank < rank || taken + 1 >= argc ||
		    strcmp(argv[taken + 1], option->flag) != 0)
			continue;
		mode_add(&mode, &option->mode);
		rank = option->rank + 1;
		taken++;
	}
	return taken;
}

/* What the command line names, and the images read for it. */
struct run {
	const char *mlo_path;
	const char *uboot_path;
	const char *payload_path;
	const char *watch_marker;
	uint8_t mlo_hash[32];
	uint8_t uboot_hash[32];
	uint8_t payload_hash[32];
	bool check_only;
	struct image mlo;
	struct image uboot;
	struct image payload;
};

/*
 * The command line, into mode, run and the watch and upload settings. Everything but the mode
 * options is found by its place, from both ends. It stats the --upload-dir and reads and checks
 * the --watch-file. A command line it refuses gets the usage or a line saying why, and false.
 */
static bool
parse_args(int argc, char **argv, struct run *run)
{
	int taken = parse_mode(argc, argv);

	argv += taken;
	argc -= taken;
	if (mode.fit_payload && mode.capture_payload) {
		usage(argv[0]);
		return false;
	}
	if (argc > 1 && strcmp(argv[argc - 1], "--check") == 0) {
		run->check_only = true;
		argc--;
	}
	/*
	 * Uploads are off unless a directory is named, so a board can never write to
	 * this host by simply asking. Taken from the end, before the option pairs
	 * below, so it composes with --watch and --watch-file in either order.
	 */
	if (argc > 3 && strcmp(argv[argc - 2], "--upload-dir") == 0) {
		struct stat st;

		if (stat(argv[argc - 1], &st) != 0 || !S_ISDIR(st.st_mode)) {
			log_line("--upload-dir must name an existing directory");
			return false;
		}
		upload_dir = argv[argc - 1];
		argc -= 2;
	}
	if (argc > 2 && strcmp(argv[1], "--mlo-sha256") == 0) {
		if (!mode.usb_spl || !parse_sha256(argv[2], run->mlo_hash)) {
			usage(argv[0]);
			return false;
		}
		argv += 2;
		argc -= 2;
	} else if (!parse_sha256(mode.usb_spl ? approved_usb_spl_sha256 :
	    mode.stock_wla ? approved_wla_mlo_sha256 : approved_mlo_sha256, run->mlo_hash)) {
		usage(argv[0]);
		return false;
	}
	if (argc == 10 && strcmp(argv[8], "--rounds") == 0) {
		serve_rounds = (unsigned)strtoul(argv[9], NULL, 10);
		if (serve_rounds == 0 || serve_rounds > 32) {
			usage(argv[0]);
			return false;
		}
		argc -= 2;
	}
	if (argc >= 7 && strcmp(argv[argc - 2], "--watch-marker") == 0) {
		if (argv[argc - 1][0] == '\0') {
			usage(argv[0]);
			return false;
		}
		run->watch_marker = argv[argc - 1];
		argc -= 2;
	}
	if (argc >= 9 && strcmp(argv[argc - 4], "--watch-file") == 0) {
		uint8_t hash[32];

		if (!parse_sha256(argv[argc - 2], hash)) {
			usage(argv[0]);
			return false;
		}
		/*
		 * A restore serves one NAND piece back to the board, and those are 16 MiB,
		 * so a watch file gets the payload ceiling.
		 */
		if (!read_image(argv[argc - 1], argv[argc - 3], PAYLOAD_MAX_SIZE, hash,
		    &watch_file))
			return false;
		have_watch_file = true;
		argc -= 4;
	}
	if (argc == 7 && strcmp(argv[5], "--watch") == 0) {
		netconsole_seconds = (unsigned)strtoul(argv[6], NULL, 10);
		/*
		 * Ten minutes was enough while a watch only read netconsole. Carrying a
		 * 96 MiB partition off the board takes longer than that, so the ceiling
		 * is an hour; a watch still ends the moment its seconds are up.
		 */
		if (netconsole_seconds == 0 || netconsole_seconds > 3600) {
			usage(argv[0]);
			return false;
		}
		argc -= 2;
	}
	if (run->watch_marker != NULL && netconsole_seconds == 0) {
		usage(argv[0]);
		return false;
	}
	if (argc == 8 && strcmp(argv[5], "--payload") == 0) {
		if (!parse_sha256(argv[6], run->payload_hash)) {
			usage(argv[0]);
			return false;
		}
		run->payload_path = argv[7];
		argc = 5;
	}
	if (argc != 5 || strcmp(argv[1], "--uboot-sha256") != 0 ||
	    !parse_sha256(argv[2], run->uboot_hash)) {
		usage(argv[0]);
		return false;
	}
	run->mlo_path = argv[3];
	run->uboot_path = argv[4];
	return true;
}

/* The MLO, u-boot.img and any payload, each checked against its hash; the MLO patched for UART. */
static bool
read_images(struct run *run)
{
	if (!read_image(run->mlo_path, "MLO", MLO_MAX_SIZE, run->mlo_hash, &run->mlo) ||
	    !read_image(run->uboot_path, "u-boot.img", UBOOT_MAX_SIZE, run->uboot_hash, &run->uboot))
		return false;
	if (run->payload_path != NULL) {
		const char *name = mode.fit_payload ? "soundtap-ram-nand.itb" :
		    mode.capture_payload ? "soundtap-ram-capture.itb" : strrchr(run->payload_path, '/');

		name = (mode.fit_payload || mode.capture_payload) ? name :
		    (name == NULL ? run->payload_path : name + 1);
		if (!read_image(run->payload_path, name, PAYLOAD_MAX_SIZE,
		    run->payload_hash, &run->payload))
			return false;
	}
	return !mode.uart_handoff || patch_uart_boot_device(&run->mlo);
}

/*
 * The steps serve_payload and serve_boot take, under these names so that test_stage.c can put
 * scripted fakes in their place. In the loader each name is the function itself.
 */
#ifndef RUN_STAGE
#define RUN_STAGE run_stage
#endif
#ifndef SPL_HANDOFF
#define SPL_HANDOFF spl_handoff
#endif
#ifndef WATCH_UBOOT
#define WATCH_UBOOT watch_uboot
#endif

/*
 * The payload, into the U-Boot now in RAM. That U-Boot brings up its own gadget, so it arrives
 * as a third generation on the same port. It, not us, picks the filename it asks for.
 */
static bool
serve_payload(struct hotplug_session *spl, struct hotplug_session *third,
	const struct usb_path *physical_path, const struct image *payload)
{
	unsigned attempt, round;
	bool served = false;

	log_stage = "UBOOT";
	accept_any_filename = !mode.fit_payload;
	device_wait_ms = 2500;
	session_stop(spl);
	/*
	 * U-Boot re-registers its gadget on the same MUSB session, so
	 * the device does not always leave the bus. Re-open and retry
	 * until its own RNDIS instance answers.
	 */
	for (attempt = 1; attempt <= UBOOT_STAGE_ATTEMPTS; attempt++) {
		nanosleep(&(struct timespec){ .tv_sec = 1 }, NULL);
		session_stop(third);
		if (session_attach_present(third, 3, physical_path, 0) &&
		    RUN_STAGE(third, payload, false)) {
			served = true;
			break;
		}
		log_line("attempt %u did not reach U-Boot's gadget", attempt);
	}
	if (!served)
		return false;
	log_line("payload %s served into RAM; no flash or reset performed",
	    payload->name);
	/*
	 * Every net command in U-Boot halts the ethernet device, so the gadget
	 * leaves the bus and returns as a fresh generation for the next one.
	 * Re-attach between rounds: a bootcmd that reports its progress by
	 * asking for differently named files needs each request answered.
	 */
	for (round = 2; round <= serve_rounds; round++) {
		bool again = false;

		for (attempt = 1; attempt <= UBOOT_STAGE_ATTEMPTS; attempt++) {
			nanosleep(&(struct timespec){ .tv_nsec = 400000000L }, NULL);
			session_stop(third);
			if (session_attach_present(third, 3, physical_path, 0) &&
			    RUN_STAGE(third, payload, false)) {
				again = true;
				break;
			}
		}
		if (!again) {
			log_line("no further request after round %u", round - 1);
			break;
		}
	}
	return true;
}

/*
 * The board from its ROM: the MLO, the hand-off to the SPL, u-boot.img, then U-Boot's payload or
 * its watch. A watch that finds the board back in its ROM starts it over from the MLO.
 */
static bool
serve_boot(const struct run *run, struct hotplug_session *rom, struct hotplug_session *spl,
	struct hotplug_session *third)
{
	struct usb_path physical_path;

	if (!session_start(rom, 1, NULL, 0))
		return false;
	physical_path = rom->path;
	/* watch_uboot asks for another boot only while boot < BOOT_ATTEMPTS (may_boot_again). */
	for (unsigned boot = 1; boot <= BOOT_ATTEMPTS; boot++) {
		enum uboot_watch watched;

		if (!RUN_STAGE(rom, &run->mlo, true))
			return false;
		if (!SPL_HANDOFF(rom, spl, &physical_path) || !RUN_STAGE(spl, &run->uboot, false))
			return false;
		log_line("TFTP serving complete for u-boot.img; board copy and branch unproven");
		if (run->payload_path != NULL)
			return serve_payload(spl, third, &physical_path, &run->payload);
		if (netconsole_seconds == 0)
			return true;
		watched = WATCH_UBOOT(rom, spl, third, &physical_path, boot, run->watch_marker);
		if (watched != WATCH_BOOT_AGAIN)
			return watched == WATCH_DONE;
		log_stage = "ROM";
		log_line("board is back in the ROM; serving the MLO again, boot %u of %u",
		    boot + 1, BOOT_ATTEMPTS);
	}
	return false;
}

/* The stages mode.stages names; stops every session it opened. */
static bool
serve(const struct run *run)
{
	struct hotplug_session rom = {0}, spl = {0}, third = {0};
	bool ok = false;

	log_stage = "ROM";
	switch (mode.stages) {
	case STAGES_ROM_ONLY:
		ok = session_start(&rom, 1, NULL, 0) && run_stage(&rom, &run->mlo, false);
		if (ok)
			log_line("ROM-only MLO transfer complete; host must release generation");
		break;
	case STAGES_SPL_ONLY:
		log_stage = "SPL";
		ok = session_start(&spl, 2, NULL, 0) && run_stage(&spl, &run->uboot, false);
		if (ok)
			log_line("SPL-only TFTP serving complete for u-boot.img; board copy and branch unproven");
		break;
	case STAGES_SAME_SESSION:
		ok = session_start(&rom, 1, NULL, 0) && run_same_session(&rom, &run->mlo, &run->uboot);
		if (ok)
			log_line("same-session TFTP serving complete for u-boot.img; board copy and branch unproven");
		break;
	case STAGES_BOOT:
		ok = serve_boot(run, &rom, &spl, &third);
		break;
	}
	session_stop(&third);
	session_stop(&spl);
	session_stop(&rom);
	return ok;
}

int
main(int argc, char **argv) /* cppcheck-suppress unusedFunction ; test_stage.c renames main to loader_main */
{
	struct run run = {0};
	int result = EXIT_FAILURE;

	started_ms = now_ms();
	if (!parse_args(argc, argv, &run))
		return EXIT_FAILURE;
	if (mode.serialized_usbip)
		log_line("using serialized USB/IP RNDIS notification order");
	if (read_images(&run)) {
		if (run.check_only)
			log_line("image checks complete; no USB access requested");
		if (run.check_only || serve(&run))
			result = EXIT_SUCCESS;
	}
	free(run.payload.data);
	free(run.uboot.data);
	free(run.mlo.data);
	return result;
}
