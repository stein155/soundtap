# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""SoundTap's lab U-Boot for RAM boots: its builder, patches and check_uboot_ram.py."""
import os
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import unittest
import zlib
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
CHECK = ROOT / "os/support/check_uboot_ram.py"
DTS_CHECK = ROOT / "os/support/check_uboot_dts.py"
BOOTCOMMAND = __import__("runpy").run_path(CHECK)["BOOTCOMMAND"]
CONFIG = """CONFIG_DEFAULT_DEVICE_TREE="am335x-soundtap"
CONFIG_SPL=y
CONFIG_SPL_NET=y
CONFIG_SPL_USB_GADGET=y
CONFIG_SPL_USB_ETHER=y
CONFIG_USB_ETHER=y
CONFIG_USB_ETH_RNDIS=y
CONFIG_CMD_DHCP=y
CONFIG_SPL_TEXT_BASE=0x402f0400
CONFIG_SPL_SIZE_LIMIT=0xfc00
CONFIG_SPL_SYS_MALLOC_F_LEN=0x2000
# CONFIG_SPL_SYS_MALLOC is not set
CONFIG_USB_GADGET_DOWNLOAD=y
CONFIG_USB_FUNCTION_ACM=y
CONFIG_CMD_NAND=y
CONFIG_CMD_MTDPARTS=y
CONFIG_MTD_PARTITIONS=y
CONFIG_CMD_UBI=y
CONFIG_CMD_UBIFS=y
CONFIG_MTD_UBI=y
CONFIG_SYS_PROMPT="SoundTap> "
CONFIG_BOOTDELAY=0
CONFIG_ENV_IS_NOWHERE=y
# CONFIG_ENV_IS_IN_NAND is not set
CONFIG_BOOTCOMMAND="%s"
"""


def build_inputs(knobs: dict[str, str]) -> tuple[str, str]:
    """Run build-uboot.sh with ``knobs`` up to its docker run; return the bootcmd and the container script it passed."""
    with tempfile.TemporaryDirectory() as tmp:
        # A copy: the builder makes its cache beside itself.
        builder = Path(tmp) / "archive/os/bootloader/build-uboot.sh"
        builder.parent.mkdir(parents=True)
        shutil.copy2(ROOT / "os/bootloader/build-uboot.sh", builder)
        fake_docker = Path(tmp) / "docker"
        fake_docker.write_text('#!/bin/sh\ncase "$1" in build) exit 0;; image) printf fake;; '
                               'run) printf %s "$BOOTCOMMAND" > "$OUT_CMD"; for last; do :; done; printf %s "$last" > "$OUT_SCRIPT"; exit 47;; esac\n')
        fake_docker.chmod(0o755)
        clean = {k: v for k, v in os.environ.items() if not k.startswith(("SOUNDTAP_UBOOT_", "ST10_UBOOT_"))}
        env = {**clean, "PATH": f"{tmp}:{os.environ['PATH']}", "SOUNDTAP_REPO_REVISION": "a" * 40, "SOURCE_DATE_EPOCH": "1784143890",
               "SOUNDTAP_UBOOT_OUT": f"{tmp}/out", "OUT_CMD": f"{tmp}/cmd", "OUT_SCRIPT": f"{tmp}/script", **knobs}
        result = subprocess.run(["sh", str(builder)], check=False, env=env, text=True, capture_output=True, timeout=60)
        if result.returncode != 47:  # noqa: PLR2004 -- the fake docker run's own status
            raise AssertionError(result.stderr)
        return Path(tmp, "cmd").read_text(), Path(tmp, "script").read_text()


class UBootRamCheckTest(unittest.TestCase):
    """The lab U-Boot's builder, patches and checker helpers."""

    def test_builder_accepts_valid_archive_revision_and_rejects_invalid(self) -> None:
        """Archive builds have no .git, so supplied revision must be validated first."""
        with tempfile.TemporaryDirectory() as tmp:
            archive = Path(tmp) / "archive"
            builder = archive / "os/bootloader/build-uboot.sh"
            builder.parent.mkdir(parents=True)
            shutil.copy2(ROOT / "os/bootloader/build-uboot.sh", builder)
            fake_docker = Path(tmp) / "docker"
            fake_docker.write_text('#!/bin/sh\ncase "$1" in build) exit 0;; image) printf fake;; run) exit 47;; esac\n')
            fake_docker.chmod(0o755)
            env = {**os.environ, "PATH": f"{tmp}:{os.environ['PATH']}",
                   "SOUNDTAP_REPO_REVISION": "a" * 40,
                   "SOURCE_DATE_EPOCH": "1784143890"}
            result = subprocess.run(["sh", "os/bootloader/build-uboot.sh"], check=False, cwd=archive,
                                    env=env, text=True, capture_output=True)
            self.assertEqual(result.returncode, 47, result.stderr)
            self.assertNotIn("fatal: not a git repository", result.stderr)

            env["SOUNDTAP_REPO_REVISION"] = "a" * 39
            result = subprocess.run(["sh", "os/bootloader/build-uboot.sh"], check=False, cwd=archive,
                                    env=env, text=True, capture_output=True)
            self.assertEqual(result.returncode, 2)
            self.assertIn("SOUNDTAP_REPO_REVISION must be exactly 40 hexadecimal characters", result.stderr)

    def test_builder_takes_no_install_config_from_the_callers_environment(self) -> None:
        """Only the install knobs add install flags: a caller's own INSTALL_CONFIG never reaches the build's config."""
        _bootcmd, script = build_inputs({"INSTALL_CONFIG": "--enable CMD_FROM_THE_CALLER"})
        self.assertNotIn("CMD_FROM_THE_CALLER", script)
        _bootcmd, script = build_inputs({"SOUNDTAP_UBOOT_NAND_INSTALL": "1", "INSTALL_CONFIG": "--enable CMD_FROM_THE_CALLER"})
        self.assertNotIn("CMD_FROM_THE_CALLER", script)
        self.assertIn("./scripts/config --file .config --enable CMD_MEMORY --enable CMD_CRC32 --enable CMD_TFTPBOOT --enable CMD_TFTPPUT", script)

    def test_builder_drops_a_cached_archive_with_the_wrong_bytes(self) -> None:
        """An archive in the cache that fails its checksum stops the build and is removed, so the next build fetches it again."""
        _bootcmd, script = build_inputs({})
        fetch, check, _rest = script.partition("sha256sum -c -")
        self.assertTrue(check)
        with tempfile.TemporaryDirectory() as tmp:
            step = (fetch + check + _rest.split("\n", 1)[0]).replace("/cache/", f"{tmp}/")
            archive = next(Path(tmp, name) for name in re.findall(rf"archive={re.escape(tmp)}/(\S+)", step))
            archive.write_bytes(b"not the archive")
            result = subprocess.run(["sh", "-euc", step + "\necho went on"], check=False, text=True, capture_output=True, timeout=60)
            self.assertNotEqual(result.returncode, 0)
            self.assertNotIn("went on", result.stdout)
            self.assertFalse(archive.exists())

    def test_builder_selects_the_legacy_handoff(self) -> None:
        """The SPL hands over to a legacy uImage at 0x80100000, and the build stops when olddefconfig drops the parser.

        Read as text: these are Kconfig switches inside the Docker cross build, which only a
        full U-Boot build executes; the checker run below holds the built result to the same
        addresses.
        """
        builder = (ROOT / "os/bootloader/build-uboot.sh").read_text()
        self.assertIn("--disable SPL_LOAD_FIT --enable SPL_LEGACY_IMAGE_FORMAT", builder)
        self.assertEqual(builder.count("--enable SPL_LEGACY_IMAGE_FORMAT"), 1)
        self.assertNotIn("--disable SPL_LEGACY_IMAGE_FORMAT", builder)
        self.assertLess(builder.index("make olddefconfig < /dev/null"),
                        builder.index('grep -qx "CONFIG_SPL_LEGACY_IMAGE_FORMAT=y" .config'))
        self.assertIn("--set-val TEXT_BASE 0x80100000", builder)
        self.assertIn("-a 0x80100000 -e 0x80100000", builder)

    def test_builder_registers_dts_after_final_config(self) -> None:
        """Build wiring inside the Docker cross build, read as text for the same reason."""
        builder = (ROOT / "os/bootloader/build-uboot.sh").read_text()
        dts = (ROOT / "os/bootloader/uboot/uboot-am335x-soundtap.dts").read_text()
        self.assertIn("--disable OF_UPSTREAM", builder)
        self.assertLess(builder.index("make olddefconfig"), builder.index("cp /repo/os/bootloader/uboot/uboot-am335x-soundtap.dts"))
        self.assertIn("check_uboot_dts.py .", builder)
        self.assertIn("make dtbs", builder)
        self.assertIn("dd if=MLO of=/out/MLO bs=1 skip=520 status=none", builder)
        self.assertNotIn("--enable UBIFS", builder)
        self.assertIn("--disable EFI_LOADER --disable BOOTSTD --disable DISTRO_DEFAULTS", builder)
        self.assertIn("--disable SPI_FLASH --disable SPI", builder)
        self.assertIn("--set-val SYS_TEXT_BASE 0x80100000 --set-val TEXT_BASE 0x80100000", builder)
        self.assertIn("cp u-boot u-boot.map u-boot-dtb.bin", builder)
        self.assertIn("-T firmware -C none", builder)
        self.assertIn("-d u-boot-dtb.bin /out/u-boot.img", builder)
        self.assertIn('&usb0 {\n\tdr_mode = "peripheral";', dts)

    def test_post_env_reset_is_opt_in_and_immediately_after_env(self) -> None:
        """The post-env reset is opt-in and comes right after initr_env.

        Builder wiring and a patch only the cross build applies, read as text; the checker
        run below holds the built result.
        """
        builder = (ROOT / "os/bootloader/build-uboot.sh").read_text()
        patch = (ROOT / "os/bootloader/uboot/uboot-post-env-reset.patch").read_text()
        self.assertIn("POST_ENV_RESET=${SOUNDTAP_UBOOT_POST_ENV_RESET:-}", builder)
        self.assertIn("git apply --unidiff-zero /repo/os/bootloader/uboot/uboot-post-env-reset.patch", builder)
        self.assertIn("+\tINITCALL(initr_env);\n+\treset_cpu();", patch)

    def test_watchdog_stays_a_separate_knob(self) -> None:
        """The watchdog has its own knob, not bundled with the NAND/MMC removal.

        The watchdog is the only negative indicator this board gives; disabling it alone is
        the control for whether a reset came from it. Builder wiring, read as text; the
        checker run holds the gate.
        """
        builder = (ROOT / "os/bootloader/build-uboot.sh").read_text()
        self.assertIn("NO_WATCHDOG=${SOUNDTAP_UBOOT_NO_WATCHDOG:-}", builder)
        self.assertIn("--disable WATCHDOG_AUTOSTART", builder)
        self.assertIn("SOUNDTAP_UBOOT_NO_WATCHDOG needs exactly one reset checkpoint", builder)

    def test_rejects_wrong_dts_path_or_config(self) -> None:
        """The DTS check passes a tree with OF_UPSTREAM off and refuses one without that line."""
        with tempfile.TemporaryDirectory() as temporary:
            tree = Path(temporary)
            dts = tree / "arch/arm/dts"
            dts.mkdir(parents=True)
            (tree / ".config").write_text(
                'CONFIG_DEFAULT_DEVICE_TREE="am335x-soundtap"\n# CONFIG_OF_UPSTREAM is not set\n')
            (dts / "am335x-soundtap.dts").write_text("/dts-v1/;\n")
            (dts / "Makefile").write_text("dtb-y += am335x-soundtap.dtb\n")
            subprocess.run(["python3", DTS_CHECK, tree], check=True)
            (tree / ".config").write_text('CONFIG_DEFAULT_DEVICE_TREE="am335x-soundtap"\n')
            self.assertNotEqual(subprocess.run(["python3", DTS_CHECK, tree], check=False).returncode, 0)

    def test_bringup_patch_keeps_its_ddr_init(self) -> None:
        """The lab SPL's DDR bring-up keeps its values.

        It lives in a U-Boot patch that only the cross build compiles and only the board
        runs, so its values are read as text.
        """
        patch = (ROOT / "os/bootloader/uboot/am335x-bringup.patch").read_text()
        self.assertIn("unsigned int timeout = 100000", patch)
        self.assertIn("static void config_vtp", patch)
        self.assertIn("config_ddr(303, &ioregs_evmsk, fast_bin ? &fast : &slow, &cmd, &emif, 0);", patch)
        self.assertIn("CM_CLKMODE_DPLL_DPLL_EN_MASK", patch)
        self.assertIn("for (volatile unsigned int delay = 0; delay < 300000; delay++)", patch)
        self.assertIn("fast_bin = (readl(CTRL_BASE + 0x7fc) & 0x30000) == 0x20000", patch)
        for name, ratios in (("fast", (0x38, 0xbd, 0xfa, 0xf5)), ("slow", (0x36, 0xb8, 0xf6, 0xf9))):
            table = patch.split(f"struct ddr_data {name} = {{", 1)[1].split("};", 1)[0]
            for field, ratio in zip(("rds", "wds", "fws", "wrs"), ratios, strict=True):
                self.assertIn(f".data{field}ratio0 = {ratio:#x},", table)
        # The MPU runs at 600 MHz on every model, as stock does (docs/hardware/stock-mpu-clock.md),
        # not the ROM's 500.
        self.assertIn("(600 << CM_CLKSEL_DPLL_M_SHIFT)", patch)
        self.assertIn("writel(temp, CM_WKUP + 0x2c);", patch)

    def test_ram_spl_power_cycles_usb0_before_gadget_init(self) -> None:
        """The ROM-USB RAM SPL powers USB0 down and up again through USB_CTRL0 (CTRL_BASE + 0x620) before the gadget takes over."""
        patch = (ROOT / "os/bootloader/uboot/am335x-bringup.patch").read_text()
        self.assertIn("+\tsetbits_le32((void *)(CTRL_BASE + 0x620), 0x3);\n+\tmdelay(50);\n"
            "+\tclrbits_le32((void *)(CTRL_BASE + 0x620), 0x3);\n+\tmdelay(10);\n \tusb_ether_init();", patch)

    def test_ram_uboot_stays_off_usb_until_serviced_and_bounds_its_wait(self) -> None:
        """ROM-USB RAM U-Boot drops D+ after binding and resets when no loader frame comes in 60 s (W45).

        Both live in ether.c under the netconsole guard, so the product U-Boot (no netconsole)
        and every SPL (XPL) build compile none of it. Read as text: only the cross build compiles it.
        """
        patch = (ROOT / "os/bootloader/uboot/am335x-bringup.patch").read_text()
        guard = "+#if !defined(CONFIG_XPL_BUILD) && defined(CONFIG_NETCONSOLE)\n"
        bound_start = patch.index(guard + "+/*\n+ * ROM-USB RAM U-Boot")
        self.assertLess(bound_start, patch.index("+#define ROM_USB_HOST_WAIT_MS\t60000\n"))
        bound = patch.split("+static void rom_usb_host_wait_check(", 1)[1].split("+}\n", 1)[0]
        self.assertIn("if (rom_usb_host_heard) {", bound)
        self.assertIn("cyclic_unregister(c);", bound)
        self.assertIn("get_timer(rom_usb_host_wait_start) >= ROM_USB_HOST_WAIT_MS", bound)
        self.assertIn("reset_cpu();", bound)
        probe = patch.split(guard + "+\t{\n+\t\tint ret;\n", 1)[1]
        probe = probe.split("+#else\n \treturn usb_gadget_register_driver(&priv->eth_driver);\n+#endif\n", 1)[0]
        # The timer comes first, so a gadget that fails to register resets too, and only once.
        self.assertLess(probe.index("if (!rom_usb_host_wait_armed) {"),
                        probe.index("cyclic_register(&rom_usb_host_wait,"))
        self.assertLess(probe.index("cyclic_register(&rom_usb_host_wait,"),
                        probe.index("ret = usb_gadget_register_driver(&priv->eth_driver);"))
        self.assertLess(probe.index("if (ret)"), probe.index("usb_gadget_disconnect(priv->ethdev.gadget);"))
        # Only a frame sent to the board's own MAC counts: a host's own DHCP or IPv6 chatter on the
        # gadget is broadcast or multicast and must not keep a board that has no loader.
        recv = patch.split("static int usb_eth_recv(", 1)[1].split("\n \t\t\treturn ethdev->rx_req->length;", 1)[0]
        self.assertIn("+\tstruct eth_pdata *pdata = dev_get_plat(dev);\n", recv)
        self.assertIn("+\t\t\tif (!memcmp(*packetp, pdata->enetaddr, ETH_ALEN))\n+\t\t\t\trom_usb_host_heard = true;\n", recv)
        # A completed TFTP transfer disarms it too, whatever the frame check saw.
        self.assertIn("+void rom_usb_host_answered(void)\n+{\n"
                      "+\trom_usb_host_heard = true;\n+}\n+#endif\n", patch)
        self.assertIn("+void rom_usb_host_answered(void);\n", patch)
        tftp = patch.split("diff --git a/net/tftp.c b/net/tftp.c\n", 1)[1].split("\ndiff --git ", 1)[0]
        self.assertIn(" static void tftp_complete(void)\n {\n"
                      "+#if !defined(CONFIG_XPL_BUILD) && defined(CONFIG_USB_ETHER) && \\\n"
                      "+\tdefined(CONFIG_NETCONSOLE)\n+\trom_usb_host_answered();\n+#endif\n", tftp)

    def test_ram_spl_stops_wdt1_at_the_handoff_of_an_unwatched_build(self) -> None:
        """A netconsole RAM SPL without WATCHDOG_AUTOSTART stops WDT1 only as it hands off to U-Boot.

        WDT1 still bounds the SPL's own fetch of u-boot.img, and a RAM U-Boot without netconsole
        (the NAND boot test) keeps the timer running into the kernel, as the product SPL's does.
        """
        patch = (ROOT / "os/bootloader/uboot/am335x-bringup.patch").read_text()
        before = patch.split(" \tspl_board_prepare_for_boot();\n", 1)[0].rsplit("@@", 1)[1]
        self.assertIn("+#if defined(CONFIG_AM33XX) && defined(CONFIG_SPL_USB_ETHER) && \\\n"
                      "+\tdefined(CONFIG_WATCHDOG) && !defined(CONFIG_WATCHDOG_AUTOSTART) && \\\n"
                      "+\tdefined(CONFIG_NETCONSOLE)\n", before)
        self.assertIn("+\thw_watchdog_disable();\n+#endif\n", before)
        self.assertEqual(patch.count("+\thw_watchdog_disable();\n"), 1)

    def test_product_u_boot_has_no_netconsole(self) -> None:
        """The 60 s host bound and the D+ change in ether.c are keyed on netconsole: the product never has it.

        The product U-Boot runs the USB-stick recovery, which writes NAND for minutes with no USB host.
        """
        config = (ROOT / "os/package/soundtap-bootloaders/configs/uboot.config").read_text()
        self.assertIn("# CONFIG_NETCONSOLE is not set\n", config)

    def test_spl_pid_hunk_keeps_u_boot_product_fallback(self) -> None:
        """A patch only the cross build applies, so its structure is read as text."""
        # The lab SPL hardcodes the ROM PID so the loader can find stage 2; U-Boot proper must
        # keep its configured PID. Assert that structure, not one literal line: the hunk nests
        # the original fallback inside #else, so the CONFIG_USB_GADGET_* line stays an
        # unchanged context line and asserting "#elif" here went stale.
        patch = (ROOT / "os/bootloader/uboot/am335x-bringup.patch").read_text()
        self.assertIn("+#if defined(CONFIG_XPL_BUILD)", patch)
        self.assertIn("__constant_cpu_to_le16(0x6141)", patch)
        xpl = patch.index("+#if defined(CONFIG_XPL_BUILD)")
        rom_pid = patch.index("__constant_cpu_to_le16(0x6141)", xpl)
        alt = patch.index("+#else", rom_pid)
        fallback = patch.index(
            " #if defined(CONFIG_USB_GADGET_VENDOR_NUM) && defined(CONFIG_USB_GADGET_PRODUCT_NUM)",
            alt)
        self.assertLess(rom_pid, alt)
        self.assertLess(alt, fallback)
        self.assertIn("__constant_cpu_to_le16(CONFIG_USB_GADGET_VENDOR_NUM)", patch)
        self.assertIn("+#endif\n #endif\n \t\tsprintf(product_desc", patch)

    def test_lab_spl_keeps_simple_malloc_disabled_with_8k_early_pool(self) -> None:
        """The checker requires the 8 KiB early pool and refuses SPL_SYS_MALLOC."""
        values = __import__("runpy").run_path(CHECK)
        values["require"](CONFIG, "CONFIG_SPL_SYS_MALLOC_F_LEN=0x2000")
        values["reject"](CONFIG, "CONFIG_SPL_SYS_MALLOC=y")

    def test_bootcommand_is_inert(self) -> None:
        """The checker's expected boot command does nothing."""
        self.assertEqual(BOOTCOMMAND, "true")

    def test_product_stu_selects_fixed_ubi_boot_chain(self) -> None:
        """The product STU selects the fixed UBI boot chain.

        Build wiring across the image steps, the U-Boot builder and its checker; only a
        full build runs them, so they are read as text.
        """
        builder = (ROOT / "os/bootloader/build-uboot.sh").read_text()
        checker = (ROOT / "os/support/check_uboot_nand.py").read_text()
        post_build = (ROOT / "os/board/image/post-build.sh").read_text()
        # uImage-binky is built from zImage alone, not copied from $BINARIES_DIR/uImage:
        # that one carries an appended device tree whose own bootargs would win over the
        # slot U-Boot chose (CONFIG_ARM_APPENDED_DTB=y).
        self.assertIn('-d "${BINARIES_DIR}/zImage" "${target}/boot/uImage-rhino"', post_build)
        self.assertIn('ln -f "${target}/boot/uImage-rhino" "${target}/boot/uImage-${variant}"', post_build)
        self.assertIn("for variant in binky ginger; do", post_build)
        self.assertIn("ubi part NAND.File-System-Pong", builder)
        self.assertIn("ubifsload 0x82000000 /boot/uImage-${rt_v}", builder)
        self.assertIn("ubifsload 0x83000000 /boot/${rt_v}_${rt_m}.dtb", builder)
        board = (ROOT / "os/bootloader/uboot/uboot-2026.07-scm-nand-wp.patch").read_text()
        self.assertIn('hextoul(raw, NULL) >= 0x3100 ? "rhino" : "binky"', board)
        self.assertIn("check_uboot_nand.py", builder)
        self.assertIn("CONFIG_ENV_IS_NOWHERE=y", checker)
        self.assertIn('b"fixsig"', checker)
        self.assertIn("} > /out/PROVENANCE", builder)
        self.assertIn('printf "source_sha256=', builder)
        self.assertIn('printf "config_sha256=', builder)

    def test_legacy_uimage_rejects_bad_magic_load_and_dtb(self) -> None:
        """check_legacy_uimage accepts a good header and refuses a bad magic or load address."""
        check = __import__("runpy").run_path(CHECK)["check_legacy_uimage"]
        payload = b"soundtap-nand-pins"
        header = bytearray(64)
        __import__("struct").pack_into(">7I4B32s", header, 0, 0x27051956, 0, 0,
                                        len(payload), 0x80100000, 0x80100000,
                                        zlib.crc32(payload), 17, 2, 5, 0, b"SoundTap")
        __import__("struct").pack_into(">I", header, 4, zlib.crc32(header))
        check(bytes(header) + payload, payload)
        header[0] ^= 1
        with self.assertRaisesRegex(SystemExit, "legacy uImage"):
            check(bytes(header) + payload, payload)
        header[0] ^= 1
        __import__("struct").pack_into(">I", header, 16, 0x80800000)
        __import__("struct").pack_into(">I", header, 4, 0)
        __import__("struct").pack_into(">I", header, 4, zlib.crc32(header))
        with self.assertRaisesRegex(SystemExit, "load/entry"):
            check(bytes(header) + payload, payload)

    def test_link_checker_rejects_elf_map_or_header_mismatch(self) -> None:
        """check_uboot_link accepts matching ELF, map and header and refuses a map that differs."""
        check = __import__("runpy").run_path(CHECK)["check_uboot_link"]
        elf = bytearray(52)
        elf[:6] = b"\x7fELF\x01\x01"
        __import__("struct").pack_into("<I", elf, 24, 0x80100000)
        payload = b"x"
        header = bytearray(64)
        __import__("struct").pack_into(">7I4B32s", header, 0, 0x27051956, 0, 0, 1,
                                        0x80100000, 0x80100000, zlib.crc32(payload),
                                        17, 2, 5, 0, b"SoundTap")
        __import__("struct").pack_into(">I", header, 4, zlib.crc32(header))
        check(bytes(elf), "  80100000 __image_copy_start\n", bytes(header) + payload)
        with self.assertRaisesRegex(SystemExit, "ELF/map link"):
            check(bytes(elf), "  80800000 __image_copy_start\n", bytes(header) + payload)


def fdt_usb0(dr_mode: str) -> bytes:
    """Build a flattened device tree with one node, usb@47401000, and its dr_mode."""
    strings = b"dr_mode\0"
    value = dr_mode.encode() + b"\0"

    def pad(data: bytes) -> bytes:
        return data + b"\0" * (-len(data) % 4)

    structure = (struct.pack(">I", 1) + pad(b"\0")
                 + struct.pack(">I", 1) + pad(b"usb@47401000\0")
                 + struct.pack(">III", 3, len(value), 0) + pad(value)
                 + struct.pack(">III", 2, 2, 9))
    total = 40 + len(structure) + len(strings)
    return struct.pack(">10I", 0xD00DFEED, total, 40, 40 + len(structure), 0, 17, 16, 0,
                       len(strings), len(structure)) + structure + strings


def uimage(payload: bytes, load: int = 0x80100000) -> bytes:
    """Wrap payload in a legacy uImage header loading and entering at load."""
    header = bytearray(64)
    struct.pack_into(">7I4B32s", header, 0, 0x27051956, 0, 0, len(payload), load, load,
                     zlib.crc32(payload), 17, 2, 5, 0, b"SoundTap")
    struct.pack_into(">I", header, 4, zlib.crc32(header))
    return bytes(header) + payload


GOOD_CONFIG = """CONFIG_DEFAULT_DEVICE_TREE="am335x-soundtap"
CONFIG_SPL=y
CONFIG_SPL_NET=y
CONFIG_SPL_USB_GADGET=y
CONFIG_SPL_USB_ETHER=y
CONFIG_SPL_LEGACY_IMAGE_FORMAT=y
CONFIG_TEXT_BASE=0x80100000
CONFIG_SPL_TEXT_BASE=0x402f0400
CONFIG_SPL_SIZE_LIMIT=0xfc00
CONFIG_SPL_SYS_MALLOC_F_LEN=0x2000
# CONFIG_SPL_SYS_MALLOC is not set
CONFIG_USB_ETHER=y
CONFIG_USB_ETH_RNDIS=y
CONFIG_CMD_DHCP=y
CONFIG_SYS_PROMPT="SoundTap> "
CONFIG_BOOTDELAY=0
CONFIG_ENV_IS_NOWHERE=y
# CONFIG_ENV_IS_IN_NAND is not set
CONFIG_BOOTCOMMAND="true"
CONFIG_CMD_NAND=y
CONFIG_CMD_MTDPARTS=y
CONFIG_MTD_PARTITIONS=y
CONFIG_CMD_UBI=y
CONFIG_CMD_UBIFS=y
CONFIG_MTD_UBI=y
CONFIG_WATCHDOG=y
CONFIG_WATCHDOG_AUTOSTART=y
CONFIG_CYCLIC=y
CONFIG_USB_GADGET_DOWNLOAD=y
CONFIG_USB_FUNCTION_ACM=y
"""
GOOD_SYMBOLS = """402f0500 T spl_parse_legacy_header
402f0600 T s_init
402f0700 T board_init_f
402f0800 T sdram_init
402f0900 T spl_net_load_image_usb
"""


SPL_DISASM = ("<spl_relocate_stack_gd>:\n  mov r0, #0x100000\n\n"
              "<board_init_r>:\n  bl <spl_board_prepare_for_boot>\n\n")
# The SPL's WDT1 stop at its handoff (am335x-bringup.patch), as objdump shows the call.
SPL_DISASM_STOPS_WDT1 = SPL_DISASM.replace("<board_init_r>:\n", "<board_init_r>:\n  bl <hw_watchdog_disable>\n")


@dataclass(frozen=True)
class FakeBuild:
    """What a faked build output holds where a test changes it."""

    config: str = GOOD_CONFIG
    symbols: str = GOOD_SYMBOLS
    mlo_size: int = 0x8000
    load: int = 0x80100000
    uboot_disasm: str = "<board_nand_pinmux>:\n"
    spl_disasm: str = SPL_DISASM


class CheckerRunTest(unittest.TestCase):
    """check_uboot_ram.py run against the output of a build, faked file by file.

    The good tree passes, and each property the RAM proof rests on fails it on its own.
    """

    def check(self, env: dict[str, str] | None = None, **build: str | int) -> tuple[int, str]:
        """Run the checker on a faked build with env and these FakeBuild fields; return (exit code, output)."""
        fake = FakeBuild(**build)
        config, symbols, mlo_size, load, uboot_disasm = fake.config, fake.symbols, fake.mlo_size, fake.load, fake.uboot_disasm
        spl_disasm = fake.spl_disasm
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp)
            payload = b"soundtap-nand-pins CDC Ethernet RNDIS " + fdt_usb0("peripheral")
            elf = bytearray(52)
            elf[:6] = b"\x7fELF\x01\x01"
            struct.pack_into("<I", elf, 24, 0x80100000)
            files = {
                ".config": config.encode(), "MLO": b"\x0f\x00\x00\xea".ljust(mlo_size, b"\0"),
                "u-boot.img": uimage(payload, load), "u-boot-dtb.bin": payload,
                "u-boot": bytes(elf), "u-boot.map": b"  80100000 __image_copy_start\n",
                "spl-symbols.txt": symbols.encode(),
                "spl-disasm.txt": spl_disasm.encode(),
                "u-boot-disasm.txt": uboot_disasm.encode(), "spl-size.txt": b".text .bss\n",
            }
            for name, data in files.items():
                (out / name).write_bytes(data)
            clean = {k: v for k, v in os.environ.items()
                     if not k.startswith(("SOUNDTAP_UBOOT_", "ST10_UBOOT_"))}
            # The MLO here is not the one rom-usb-loader.c pins; the pin is a hash, not a property.
            clean.update(SOUNDTAP_UBOOT_LEGACY_SPL="1", **(env or {}))
            done = subprocess.run([sys.executable, "-B", str(CHECK), str(out)], check=False, env=clean,
                                  capture_output=True, text=True)
            return done.returncode, done.stdout + done.stderr

    def test_a_raw_dump_build_refuses_any_write_in_its_bootcmd(self) -> None:
        """A SOUNDTAP_UBOOT_NAND_DUMP_OOB build whose built bootcmd erases, writes or saves is refused, whatever the environment."""
        env = {"SOUNDTAP_UBOOT_NAND_DUMP": "mtd0.0:0x0:0x20000", "SOUNDTAP_UBOOT_NAND_DUMP_OOB": "1"}
        for command, word in (("nand erase 0 20000", "nand erase"), ("nand write 82000000 0 20000", "nand write"),
                              ("saveenv", "saveenv"), ("env save", "env save")):
            with self.subTest(command=command):
                code, out = self.check(env, config=GOOD_CONFIG.replace('CONFIG_BOOTCOMMAND="true"', f'CONFIG_BOOTCOMMAND="echo DP-start; {command}"'))
                self.assertNotEqual(code, 0)
                self.assertIn(f"has '{word}'", out)

    def blob_build(self, bootcommand: str, env: dict[str, str] | None = None) -> tuple[int, str]:
        """Run the checker on a generic-restore build whose built bootcmd is bootcommand."""
        config = GOOD_CONFIG.replace('CONFIG_BOOTCOMMAND="true"', 'CONFIG_BOOTCOMMAND="' + bootcommand.replace('"', '\\"') + '"')
        config += "".join(f"CONFIG_{name}=y\n" for name in ("HUSH_PARSER", "CRC32_VERIFY", "CMD_CRC32", "CMD_TFTPBOOT", "CMD_SOURCE",
                                                          "LEGACY_IMAGE_FORMAT", "CMD_NAND_TRIMFFS", "CMD_ITEST", "CMD_SETEXPR"))
        config = config.replace("CONFIG_BOOTDELAY=0\n", "CONFIG_BOOTDELAY=-2\n") + "CONFIG_NETCONSOLE=y\n"
        return self.check({"SOUNDTAP_UBOOT_NAND_BLOB": "1", **(env or {})}, config=config)

    def test_the_generic_restore_bootcmd_is_the_one_the_builder_makes(self) -> None:
        """The bootcmd in build-uboot.sh and the one the checker expects are the same string."""
        built, _script = build_inputs({"SOUNDTAP_UBOOT_NAND_BLOB": "1"})
        code, out = self.blob_build(built)
        self.assertEqual(code, 0, out)

    def test_the_generic_restore_refuses_a_bootcmd_that_sources_before_checking(self) -> None:
        """A blob build whose bootcmd differs from the expected one, or knobs that exclude each other, fail."""
        built, _script = build_inputs({"SOUNDTAP_UBOOT_NAND_BLOB": "1"})
        code, _ = self.blob_build(built.replace("crc32 -v", "crc32"))
        self.assertNotEqual(code, 0)
        code, _ = self.blob_build(built, {"SOUNDTAP_UBOOT_NAND_SCRIPT": "0x100:00000000"})
        self.assertNotEqual(code, 0)

    def test_writes_check_their_image_only_after_a_transfer_that_worked(self) -> None:
        """The one-blob restore and the ST10 kernel install fetch inside an `if`, as the checker expects.

        After a warm reset DDR can still hold an earlier boot's image, which a crc32 after a failed
        tftpboot would pass, and the RAM U-Boot's 60 s reset would then cut that write off.
        """
        for env, gate, kind, then in (
            ({"ST10_UBOOT_KERNEL_INSTALL": "1234abcd"}, "if tftpboot 0x82000000 st10-kernel-pong; then mark 7; if crc32 -v", "KI", ""),
            ({"SOUNDTAP_UBOOT_NAND_SCRIPT": "0x100:1234abcd"}, "if tftpboot 0x81000000 soundtap-rom-usb; then if crc32 -v", "RU", "; sleep 2; reset"),
        ):
            with self.subTest(env=env):
                built, _script = build_inputs(env)
                name, value = next(iter(env.items()))
                clean = {k: v for k, v in os.environ.items() if not k.startswith(("SOUNDTAP_UBOOT_", "ST10_UBOOT_"))}
                checker = subprocess.run([sys.executable, "-c", "import runpy,sys; "
                                          "print(runpy.run_path(sys.argv[1])['BOOTCOMMAND'], end='')", str(CHECK)],
                                         env={**clean, name: value}, capture_output=True, text=True, check=True).stdout
                self.assertEqual(built, checker)
                self.assertIn(gate, checker)
                self.assertEqual(checker.count("tftpboot "), 1)
                # A lost transfer says so, apart from a refused image.
                self.assertTrue(checker.endswith(f"else setenv stdout nc; setenv stderr nc; echo {kind}-fetch-failed{then}; fi"))

    def test_the_generic_restore_must_gate_its_checks_on_the_transfer(self) -> None:
        """The checker refuses a generic restore bootcmd that checks its blob without `if tftpboot` or the ${filesize} comparison."""
        built, _script = build_inputs({"SOUNDTAP_UBOOT_NAND_BLOB": "1"})
        self.assertIn("if tftpboot 0x81000000 soundtap-rom-usb; then setexpr", built)
        self.assertTrue(built.endswith("else setenv stdout nc; setenv stderr nc; echo RU-fetch-failed; sleep 2; reset; fi"))
        ungated = built.replace("if tftpboot 0x81000000 soundtap-rom-usb; then ", "tftpboot 0x81000000 soundtap-rom-usb; ")
        ungated = ungated.replace("; else setenv stdout nc; setenv stderr nc; echo RU-fetch-failed; sleep 2; reset; fi", "")
        unsized = built.replace("if itest 0x${filesize} -eq 0x${bl_total}; then ", "if true; then ")
        early = built.replace("soundtap-rom-usb; then ", "soundtap-rom-usb; then echo; fi; if true; then ")
        quiet = built.replace("; else setenv stdout nc; setenv stderr nc; echo RU-fetch-failed; sleep 2; reset; fi", "; fi")
        stays = built.replace("echo RU-fetch-failed; sleep 2; reset; fi", "echo RU-fetch-failed; fi")
        clean = {k: v for k, v in os.environ.items() if not k.startswith(("SOUNDTAP_UBOOT_", "ST10_UBOOT_"))}
        probe = ("import runpy,sys; g = runpy.run_path(sys.argv[1]); g['check_nand_blob'].__globals__['BOOTCOMMAND'] = sys.argv[2]; "
                 "g['check_nand_blob'](sys.stdin.read())")
        config = "".join(f"CONFIG_{name}=y\n" for name in ("HUSH_PARSER", "CRC32_VERIFY", "CMD_CRC32", "CMD_TFTPBOOT", "CMD_SOURCE",
                                                           "LEGACY_IMAGE_FORMAT", "CMD_NAND_TRIMFFS", "CMD_ITEST", "CMD_SETEXPR",
                                                           "ENV_IS_NOWHERE"))
        for bootcmd, error in ((built, ""), (ungated, "generic restore bootcmd checks its image without knowing the transfer worked"),
                               (early, "generic restore bootcmd checks its image outside its `if tftpboot`"),
                               (quiet, "generic restore bootcmd does not say RU-fetch-failed; sleep 2; reset when its transfer fails"),
                               (stays, "generic restore bootcmd does not say RU-fetch-failed; sleep 2; reset when its transfer fails"),
                               (unsized, "generic restore bootcmd checks its blob without comparing it with the transfer")):
            with self.subTest(error=error):
                done = subprocess.run([sys.executable, "-B", "-c", probe, str(CHECK), bootcmd], input=config,
                                      env={**clean, "SOUNDTAP_UBOOT_NAND_BLOB": "1"}, capture_output=True, text=True, check=False)
                self.assertEqual((done.returncode != 0, done.stderr.strip().splitlines()[-1:] if error else []),
                                 (bool(error), [error] if error else []), done.stderr)

    def test_a_good_build_passes(self) -> None:
        """A good build passes."""
        code, out = self.check()
        self.assertEqual(code, 0, out)
        self.assertIn("U-Boot RAM properties passed", out)

    def test_the_spl_must_parse_a_legacy_uimage(self) -> None:
        """An SPL without the legacy uImage format or its parser fails."""
        code, out = self.check(config=GOOD_CONFIG.replace("CONFIG_SPL_LEGACY_IMAGE_FORMAT=y\n", ""))
        self.assertEqual((code, out.strip()), (1, "missing CONFIG_SPL_LEGACY_IMAGE_FORMAT=y"))
        code, out = self.check(symbols=GOOD_SYMBOLS.replace("spl_parse_legacy_header", "other"))
        self.assertEqual((code, out.strip()), (1, "SPL legacy uImage parser is absent"))

    def test_uboot_loads_where_the_spl_jumps(self) -> None:
        """A U-Boot that loads elsewhere than the SPL jumps fails."""
        code, out = self.check(load=0x80800000)
        self.assertEqual(code, 1)
        self.assertIn("load/entry", out)

    def test_the_spl_fits_the_rom_window(self) -> None:
        """An SPL past SRAM or with a pre-DDR symbol outside the ROM window fails."""
        code, out = self.check(mlo_size=0xFC01)
        self.assertEqual(code, 1)
        self.assertIn("exceeds SRAM limit", out)
        code, out = self.check(symbols=GOOD_SYMBOLS.replace("402f0800 T sdram_init",
                                                            "40300000 T sdram_init"))
        self.assertEqual((code, out.strip()), (1, "SPL pre-DDR symbol outside ROM window: sdram_init"))

    def test_the_watchdog_follows_its_knob(self) -> None:
        """The watchdog is off exactly when its knob asks for it."""
        code, out = self.check(env={"SOUNDTAP_UBOOT_NO_WATCHDOG": "1"})
        self.assertEqual((code, out.strip()), (1, "missing # CONFIG_WATCHDOG_AUTOSTART is not set"))
        quiet = GOOD_CONFIG.replace("CONFIG_WATCHDOG_AUTOSTART=y", "# CONFIG_WATCHDOG_AUTOSTART is not set")
        self.assertEqual(self.check(env={"SOUNDTAP_UBOOT_NO_WATCHDOG": "1"}, config=quiet)[0], 0)
        self.assertEqual(self.check(config=quiet)[0], 1)

    def test_the_spl_stops_wdt1_only_before_an_unwatched_u_boot(self) -> None:
        """board_init_r() stops WDT1 exactly for a netconsole build without WATCHDOG_AUTOSTART."""
        netconsole = GOOD_CONFIG.replace("CONFIG_BOOTDELAY=0\n", "CONFIG_BOOTDELAY=-2\n") + "CONFIG_NETCONSOLE=y\n"
        unwatched = netconsole.replace("CONFIG_WATCHDOG_AUTOSTART=y", "# CONFIG_WATCHDOG_AUTOSTART is not set")
        env = {"SOUNDTAP_UBOOT_NO_WATCHDOG": "1"}
        self.assertEqual(self.check(env=env, config=unwatched, spl_disasm=SPL_DISASM_STOPS_WDT1)[0], 0)
        code, out = self.check(env=env, config=unwatched)
        self.assertEqual((code, out.strip()), (1, "SPL does not stop WDT1 before an unwatched U-Boot"))
        for config, knob in ((netconsole, {}), (GOOD_CONFIG.replace("CONFIG_WATCHDOG_AUTOSTART=y", "# CONFIG_WATCHDOG_AUTOSTART is not set"), env)):
            with self.subTest(config=config[-40:]):
                code, out = self.check(env=knob, config=config, spl_disasm=SPL_DISASM_STOPS_WDT1)
                self.assertEqual((code, out.strip()), (1, "SPL stops WDT1 before a U-Boot that keeps the watchdog"))
        # hw_watchdog_init() calls it as well, from spl_soc_init(): that call does not count.
        elsewhere = SPL_DISASM + "<hw_watchdog_init>:\n  bl <hw_watchdog_disable>\n\n"
        self.assertEqual(self.check(env=env, config=unwatched, spl_disasm=elsewhere)[0], 1)

    def test_a_netconsole_build_needs_cyclic_for_its_host_bound(self) -> None:
        """Without CYCLIC, a ROM-USB session build would wait for its host for good again (W45)."""
        config = GOOD_CONFIG.replace("CONFIG_BOOTDELAY=0\n", "CONFIG_BOOTDELAY=-2\n") + "CONFIG_NETCONSOLE=y\n"
        self.assertEqual(self.check(config=config)[0], 0)
        code, out = self.check(config=config.replace("CONFIG_CYCLIC=y\n", ""))
        self.assertEqual((code, out.strip()), (1, "missing CONFIG_CYCLIC=y"))

    def test_a_netconsole_build_never_reads_uart0_before_its_bootcmd(self) -> None:
        """At bootdelay 0 a stray byte on UART0 stopped a ROM-USB session at a prompt for good (W45)."""
        config = GOOD_CONFIG + "CONFIG_NETCONSOLE=y\n"
        code, out = self.check(config=config)
        self.assertEqual((code, out.strip()), (1, "missing CONFIG_BOOTDELAY=-2"))
        script = (ROOT / "os/bootloader/build-uboot.sh").read_text()
        netconsole = re.search(r"^(\[ -n \"[^\"]*\" \]) && MINIMAL_INIT_CONFIG=\"\$\{MINIMAL_INIT_CONFIG\} --enable NETCONSOLE ",
                               script, re.MULTILINE)
        self.assertIsNotNone(netconsole)
        self.assertIn(netconsole.group(1) + ' && [ "${NAND_INSTALL}" != 1 ] && BOOTDELAY=-2\n', script)

    def test_post_env_reset_must_be_in_board_init_r(self) -> None:
        """With the post-env reset on, board_init_r must call reset_cpu."""
        env = {"SOUNDTAP_UBOOT_POST_ENV_RESET": "1"}
        code, out = self.check(env=env)
        self.assertEqual((code, out.strip()), (1, "post-env reset call absent from board_init_r"))
        disasm = "<board_nand_pinmux>:\n\n<board_init_r>:\n  bl <reset_cpu>\n"
        self.assertEqual(self.check(env=env, uboot_disasm=disasm)[0], 0)


if __name__ == "__main__":
    unittest.main()
