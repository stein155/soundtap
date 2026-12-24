// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package flash

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/stein155/soundtap/app/internal/modeltable"
	"github.com/stein155/soundtap/app/internal/ubootenv"
)

// mainlineTemplates are the slot boot recipes our U-Boot runs, as
// os/installer/module/installer.c carries them in mainline_env_templates and
// os/support/uboot_recipes.py writes them. That Python file explains every byte
// and is the copy to edit first; os/tests/installer/test_installer_env_recipes.py fails the build
// when the three drift apart. Index 2 takes the device tree and kernel, 3 the variant
// and module type, 4 what Bose's software calls the board.
//
// Bose's own nand_boot/nand_boot2 use nboot.e, which mainline U-Boot does not have, so
// an install that puts our bootloader in front of Bose's recipes leaves a board that
// does not boot. These run under Bose's U-Boot too, which is why they are written before
// the bootloader is: every moment in between still boots.
func mainlineTemplates() []string {
	return []string{
		"nand_boot=setenv slot Ping; setenv rmtd 8; setenv kaddr 0x280000; run slot_boot",
		"nand_boot2=setenv slot Pong; setenv rmtd 9; setenv kaddr 0x780000; run slot_boot",
		"slot_boot=if ubi part NAND.File-System-${slot} 2048; then if ubifsmount ubi0:rootfs; " +
			"then if ubifsload 0x83000000 /boot/%s; then mw.l 0x82000000 0 1; ubifsload " +
			"0x82000000 /boot/%s; if itest.l *0x82000000 == 0x56190527; then run " +
			"soundtap_args; bootm 0x82000000 - 0x83000000; fi; run stock_args; if nand read 0x80007fc0 " +
			"${kaddr} 0x500000; then if fixsig 0x80007fc0; then bootm 0x80007fc0 - 0x83000000; fi; " +
			"fi; fi; fi; fi; reset",
		"soundtap_args=setenv bootargs console=ttyGS0,115200n8 root=ubi0:rootfs ro " +
			"rootfstype=ubifs ubi.mtd=${rmtd},2048 rootwait init=/init mem=128M cma=8M panic=10 " +
			"omap_wdt.early_enable=1 variant=%s module_type=%s country=GB region=GB " +
			"soundtap.nandroot=1 ubi.mtd=NAND.Persistent-Storage,2048",
		"stock_args=setenv bootargs console=ttyO3,115200n8 quiet root=ubi0:rootfs ro " +
			"ubi.mtd=${rmtd},2048 noinitrd rootfstype=ubifs rootwait=1 ip=off variant=%s " +
			"variant_raw=${variant_raw} variant_mode=normal oled_type= country=GB region=GB",
		"mtdids=nand0=nand0",
		//nolint:lll // one U-Boot value, kept whole and byte-identical to installer.c and uboot_recipes.py.
		"mtdparts=mtdparts=nand0:0x20000@0x0(NAND.SPL),0x20000@0x20000(NAND.SPL.backup1),0x20000@0x40000(NAND.SPL.backup2),0x20000@0x60000(NAND.SPL.backup3),0x1E0000@0x80000(NAND.U-Boot),0x20000@0x260000(NAND.U-Boot-Env),0x500000@0x280000(NAND.Kernel-Ping),0x500000@0x780000(NAND.Kernel-Pong),0x6000000@0xC80000(NAND.File-System-Ping),0x6000000@0x6C80000(NAND.File-System-Pong),0x2600000@0xCC80000(NAND.Persistent-Storage),0xB80000@0xF280000(NAND.Update-Staging),0x40000@0xFE00000(NAND.Manufacturing-Data)",
	}
}

// recipeModels is the model table's boot files per variant (os/models.json, as installer.c's
// model_boots carries them): device tree, kernel, module type. A name only stock reports
// has none.
func recipeModels() map[string][3]string {
	out := map[string][3]string{}

	for i := range modeltable.Variants {
		v := &modeltable.Variants[i]
		if !v.StockOnly {
			out[v.Name] = [3]string{v.DTB, v.Kernel, v.ModuleType}
		}
	}

	return out
}

// stockAlso is what slot_boot loads for the device tree, and the variant= it starts Bose's
// software with. The other slot may hold that software, which has the board's tree under its
// own name for it. So that name is loaded first, which our image carries too, and ours only
// when no device tree came of it: a slot with a SoundTap from before 2026-12-24. The magic has
// to say so, because on our U-Boot a load that finds no file counts as done and writes zeros.
func stockAlso(variant, dtb string) (string, string) {
	board, ok := modeltable.VariantNamed(variant)
	if !ok {
		return dtb, variant
	}

	if board.StockDTB() == dtb {
		return dtb, board.StockName
	}

	trees := board.StockDTB() + "; itest.l *0x83000000 == 0xedfe0dd0 || " +
		"ubifsload 0x83000000 /boot/" + dtb

	return trees, board.StockName
}

// MainlineRecipes fills the templates for one variant, as installer.c does.
func MainlineRecipes(variant string) ([]string, error) {
	files, ok := recipeModels()[variant]
	if !ok {
		//nolint:err113 // recipes.go stays literal-identical to HEAD; this message is one of its literals.
		return nil, fmt.Errorf("no boot recipes for variant %q", variant)
	}

	templates := mainlineTemplates()
	trees, stock := stockAlso(variant, files[0])

	out := make([]string, len(templates))
	for index, template := range templates {
		switch index {
		case 2: //nolint:mnd // template index 2, as the doc comment names it; recipes.go stays literal-identical.
			out[index] = fmt.Sprintf(template, trees, files[1])
		case 3: //nolint:mnd // template index 3, as above.
			out[index] = fmt.Sprintf(template, variant, files[2])
		case 4: //nolint:mnd // template index 4, as above.
			out[index] = fmt.Sprintf(template, stock)
		default:
			out[index] = template
		}
	}

	return out, nil
}

// noConsoleWait keeps our U-Boot from looking at its console before autoboot, on every
// model. That console is UART0, and on no model is anyone at the other end: it is the
// soundbar processor's link on the ST300, the host's Bose link on the SoundTouch adapter
// and the infrared receiver's line on the ST10 and ST20, and the WLA brings no serial port out.
// With bootdelay at 0 or more, one byte there stops autoboot at a prompt nobody reaches,
// until the SPL's 120 s watchdog, which U-Boot leaves running, resets the board and U-Boot
// counts a failed boot.
// -2 boots without reading the console at all. Same entry as the on-box installer writes
// (os/installer/module/installer.c); the U-Boot binary is unchanged (ADR 0009).
const noConsoleWait = "bootdelay=-2"

// InstallMainlineRecipes writes the slot recipes for variant into NAND.U-Boot-Env,
// replacing Bose's. It refuses an environment that has no nand_boot and nand_boot2 (not
// one of ours to rewrite) and one the recipes would not fit (Encode fails closed), and
// writes nothing when they are already there.
func (in *Installer) InstallMainlineRecipes(read Reader, variant string) error {
	recipes, err := MainlineRecipes(variant)
	if err != nil {
		return err
	}

	recipes = append(recipes, noConsoleWait)

	return in.rewriteEnv(read, func(env *ubootenv.Env) (bool, error) {
		return applyRecipes(env, recipes)
	})
}

func applyRecipes(env *ubootenv.Env, recipes []string) (bool, error) {
	for _, key := range []string{"nand_boot", "nand_boot2"} {
		if _, ok := env.Get(key); !ok {
			//nolint:err113 // recipes.go stays literal-identical to HEAD; this message is one of its literals.
			return false, fmt.Errorf("the environment has no %s; refusing to install boot recipes", key)
		}
	}

	changed := false

	for _, entry := range recipes {
		key, value, _ := strings.Cut(entry, "=")
		if v, ok := env.Get(key); !ok || v != value {
			env.Set(key, value)

			changed = true
		}
	}

	return changed, nil
}

// stockSlotRecipe is Bose's own slot recipe, byte for byte as every stock environment we
// hold has it (WLA, ST10, ST20, ST300): say which slot boots, attach the slot's UBI
// partition, load this board's device tree from /boot, set the slot's kernel command line,
// read the kernel from the slot's kernel partition with nboot.e, let fixsig fix its header,
// and bootm it with that device tree. %[1]s is the partition suffix, %[2]s the slot's args
// entry, %[3]s the variable holding its kernel offset, %[4]s the slot as the echo names it.
const stockSlotRecipe = "echo Booting from nand %[4]s...; mtdparts default; ubi part NAND.File-System-%[1]s 2048; " +
	"ubifsmount ubi0; ubifsload ${loadaddr} /boot/${variant}_${module_type}.dtb; fdt addr ${loadaddr}; " +
	"run %[2]s; nboot.e ${kloadaddr} 0 ${%[3]s}; fixsig; bootm ${kloadaddr} - ${loadaddr}"

// stockRecipes are the two slot recipes the way back to stock writes.
func stockRecipes() []string {
	return []string{
		"nand_boot=" + fmt.Sprintf(stockSlotRecipe, "Ping", "nand_args", "kernel0_nand_address", "ping"),
		"nand_boot2=" + fmt.Sprintf(stockSlotRecipe, "Pong", "nand_args2", "kernel1_nand_address", "pong"),
	}
}

// EnvKeys are the environment entries this package changes through fw_setenv: the slot
// selection and its rollback, the boot recipes, the markers' args entries and the retired
// entries, which every such write removes. soundtap-root refuses a fw_setenv script that
// touches any other entry (ADR 0066); a new entry here is a new entry there. Whole-copy
// writes (RepairEnv, UseLegacyEnv) go through nandwrite and are held to the environment's
// place in NAND instead.
func EnvKeys() []string {
	keys := []string{bootcmdKey, altKey, limitKey, pendingKey, countKey, "bootdelay"}
	keys = append(keys, retiredEnvKeys()...)

	for _, slot := range []Slot{ping, pong} {
		boot, err := bootFor(slot)
		if err == nil {
			keys = append(keys, boot.cmdKey, boot.argsKey) // the markers go into the args entry
		}
	}

	for _, entry := range slices.Concat(mainlineTemplates(), stockRecipes(), stockDefaults(), stockLayout()) {
		key, _, _ := strings.Cut(entry, "=")
		keys = append(keys, key)
	}

	slices.Sort(keys)

	return slices.Compact(keys)
}

// stockArgs is Bose's nand_args and nand_args2, %d the slot's root partition. Bose's U-Boot
// sets the variables it reads that are not in stockDefaults (variant, ip_method, ...) itself
// at every boot, from the manufacturing partition.
const stockArgs = "run bootargs_defaults;setenv bootargs ${bootargs} root=ubi0:rootfs ${rootfs_perms} " +
	"ubi.mtd=%d,2048 noinitrd rootfstype=${nand_root_fs_type} ip=${ip_method} variant=${variant} " +
	"variant_raw=${variant_raw} variant_mode=${variant_mode} oled_type=${oled_type} " +
	"country=${country_code} region=${region_code}"

// stockDefaults are Bose's own entries that its slot recipes read, with the values every
// stock environment we hold has (WLA, ST10, ST20, ST300: the same on all four). An
// environment RepairEnv rebuilt has none of them, and nand_args of our own, so the way back
// puts these in before Bose's recipes (rt_stock_defaults in the USB stick's U-Boot patch).
// Our recipes are no way out there: Bose's fixsig reads only ${kloadaddr}, returns success
// without it, and bootm then refuses Bose's marked kernel and resets, for ever.
func stockDefaults() []string {
	return []string{
		"loadaddr=0x82000000",
		"kloadaddr=0x80007fc0",
		"kernel0_nand_address=0x280000",
		"kernel1_nand_address=0x780000",
		"console=ttyO3,115200n8",
		"bootargs_defaults=setenv bootargs console=${console} quiet ${optargs}",
		"rootfs_perms=ro",
		"nand_root_fs_type=ubifs rootwait=1",
		"nand_args=" + fmt.Sprintf(stockArgs, 8),  //nolint:mnd // NAND.File-System-Ping
		"nand_args2=" + fmt.Sprintf(stockArgs, 9), //nolint:mnd // NAND.File-System-Pong
	}
}

// stockLayout are the entries Bose's U-Boot reads itself rather than through its recipes,
// with the values every stock environment we hold has (WLA, ST10, ST20, ST300: the same on
// all four; rt_stock_layout in the USB stick's U-Boot patch). Its board setup reads the manufacturing data from
// ${fs_manufacturing_address} and nothing without it; then, on a board whose environment
// names no variant (the WLA and ST300 never do), the data's magic does not match and it sets
// variant=mfg ("variant not available, mfg forced"), so the slot recipe loads
// /boot/mfg_sm2.dtb, which stock does not have, and stock never comes up (the WLA after the
// way back, 2026-12-05). Its factory reset erases ${fs_persistent_*} and ${fs_swupdate_*},
// and its own USB update writes the partitions at the other addresses; without them it would
// write at offset 0. The size of the manufacturing data goes with its address. Only a missing
// one is put in (putStockDefaults): a speaker's own value stays.
func stockLayout() []string {
	return []string{
		"fs_manufacturing_address=0xfe00000",
		"fs_manufacturing_size=0x40000",
		"fs_persistent_address=0xcc80000",
		"fs_persistent_size=0x2600000",
		"fs_swupdate_address=0xf280000",
		"fs_swupdate_size=0xb80000",
		"ubi_fs0_nand_address=0xc80000",
		"ubi_fs0_nand_size=0x6000000",
		"ubi_fs1_nand_address=0x6c80000",
		"ubi_fs1_nand_size=0x6000000",
		"mlo_nand_address=0",
		"uboot_nand_address=0x80000",
		"env_nand_address=0x260000",
		"env_nand_size=0x20000",
		"baudrate=115200",
	}
}

// stockVars are the entries only Bose's own environment defines, which its slot recipes
// read (rt_stock_vars in the USB stick's U-Boot patch).
func stockVars() []string {
	vars := []string{"loadaddr", "kloadaddr", "kernel0_nand_address", "kernel1_nand_address"}

	for _, slot := range []Slot{ping, pong} {
		boot, err := bootFor(slot)
		if err == nil {
			vars = append(vars, boot.argsKey) // nand_args, nand_args2
		}
	}

	return vars
}

// legacyEnvKeys are the only entries the single 8 KiB copy Bose's U-Boot reads holds: every
// entry of Bose's own environment on the four models (NAND backups of the WLA, ST10, ST20 and
// ST300), the two its recipes read that none of them sets (ip_method, optargs), our slot
// recipes and the slot selection with its rollback. Anything else a speaker carries stays
// out: the entries our U-Boot sets again at every boot (its board row, version, control device
// tree, extra network addresses, serial number) and whatever an earlier firmware left behind,
// such as ReTouch's diagnostics, 1.2 KiB on one ST20. A stock ST10's own entries take 6486
// bytes of the copy and our recipes most of the rest, so a deny-list leaves the fit to each
// speaker's history (soundtap.recovery=-27 on an ST10 whose leftovers no list named).
// rt_env_keys in the USB stick's U-Boot patch, entry for entry.
func legacyEnvKeys() []string {
	// One string: the names of the slot recipes and their args recur in this package.
	return strings.Fields(`
		altbootcmd autoload baudrate bootargs bootargs_defaults bootcmd bootcount bootdelay bootfile
		bootlimit console country_code env_nand_address env_nand_size ethaddr fs_manufacturing_address
		fs_manufacturing_size fs_persistent_address fs_persistent_size fs_swupdate_address
		fs_swupdate_size fsfile ip_method kernel0_nand_address kernel0_nand_size kernel1_nand_address
		kernel1_nand_size kloadaddr load_MLO_from_usb load_fs_from_usb load_kernel_from_usb
		load_uboot_from_usb loadaddr memtest memtest_img_siz memtest_load memtest_nand_addr
		mlo_nand_address mlo_nand_size module_type mtdids mtdparts nand_args nand_args2 nand_boot
		nand_boot2 nand_boot_partition nand_boot_partition0 nand_boot_partition1 nand_img_siz nand_root
		nand_root_fs_type nand_root_write nand_src_addr oled_type optargs perform_uboot_update
		region_code rootfs_perms rootpath script_addr slot_boot soundtap_args spi_bus_no
		standalone_loadaddr stderr stdin stdout stock_args ubi_fs0_nand_address ubi_fs0_nand_size
		ubi_fs1_nand_address ubi_fs1_nand_size uboot_nand_address uboot_nand_size uboot_version
		ubootfile update_all update_fs update_fs0 update_fs1 update_kernel update_kernel0
		update_kernel1 update_kfs update_uboot upgrade_available usb usb_args usb_dtb_boot usb_uboot
		variant variant_mode variant_raw write_MLO_to_nand write_fs0_to_nand write_fs1_to_nand
		write_kernel0_to_nand write_kernel1_to_nand write_uboot_to_nand`)
}

// legacyEnv is env as the single 8 KiB copy holds it: the entries of legacyEnvKeys alone.
func legacyEnv(env *ubootenv.Env) *ubootenv.Env {
	keys := legacyEnvKeys()
	out := ubootenv.NewEnv()

	for _, key := range env.Keys() {
		if slices.Contains(keys, key) {
			value, _ := env.Get(key)
			out.Set(key, value)
		}
	}

	return out
}

// LegacyEnvMargin is the room the fit check keeps free in the 8 KiB copy for what the way
// back still sets after it: the slot selection and its rollback (rt_env_export(128) in the
// USB stick's U-Boot).
const LegacyEnvMargin = 128

// LegacyFit is how an environment fits the single 8 KiB copy Bose's U-Boot reads.
type LegacyFit struct {
	Used    int      // bytes the copy takes, its CRC and the empty entry that ends it included
	Left    int      // bytes of the entries left out of it, as key=value and its NUL
	LeftOut []string // the entries left out, largest first
	Retired []string // of those, the ones an earlier build left (retiredEnvKeys), largest first
	Unknown []string // of those, the ones no build of ours sets, largest first
}

// ubootRuntimeKeys are the entries our U-Boot sets again at every boot and stores with each
// save: the board row, the version, the control device tree, the ICSS mode, the network
// devices after the first and the serial number.
func ubootRuntimeKeys() []string {
	return []string{
		"rt_v", "rt_b", "rt_m", "rt_dtb", "rt_kernel", "rt_stock", "ver", "fdtcontroladdr", "ice_mii",
		"eth1addr", "eth2addr", "eth3addr", "serial#",
	}
}

// Fits reports whether the copy leaves margin bytes free.
func (f *LegacyFit) Fits(margin int) bool { return f.Used+margin <= ubootenv.LegacySize }

// LegacyFitOf measures env as the way back writes it: Bose's own entries put in when it
// lacks them (putStockDefaults), then the entries of legacyEnvKeys alone.
func LegacyFitOf(env *ubootenv.Env) LegacyFit {
	env = env.Clone()
	putStockDefaults(env)

	keys := legacyEnvKeys()
	// Used starts at the CRC and the empty entry that ends the list.
	fit := LegacyFit{Used: 4 + 1} //nolint:mnd // as above

	var left []string

	size := map[string]int{}

	for _, key := range env.Keys() {
		value, _ := env.Get(key)
		bytes := len(key) + 1 + len(value) + 1

		if slices.Contains(keys, key) {
			fit.Used += bytes

			continue
		}

		fit.Left += bytes
		size[key] = bytes
		left = append(left, key)
	}

	slices.SortStableFunc(left, func(a, b string) int { return size[b] - size[a] })
	fit.LeftOut = left

	for _, key := range left {
		switch {
		case slices.Contains(retiredEnvKeys(), key):
			fit.Retired = append(fit.Retired, key)
		case !slices.Contains(ubootRuntimeKeys(), key):
			fit.Unknown = append(fit.Unknown, key)
		default: // set again at every boot by our U-Boot
		}
	}

	return fit
}

// ErrLegacyEnvTooBig is the way back's refusal when Bose's own entries and our recipes do not
// fit the 8 KiB copy Bose's U-Boot reads, before anything of the way back is written
// (soundtap.recovery=-27 on the USB stick).
var ErrLegacyEnvTooBig = errors.New("the environment does not fit the 8 KiB Bose's U-Boot reads")

// putStockDefaults gives an environment that lacks any of Bose's own entries all of them
// (stockDefaults), and each of Bose's NAND places it lacks (stockLayout), and reports whether
// it changed anything. Our U-Boot reads none of them but baudrate, which has Bose's value.
func putStockDefaults(env *ubootenv.Env) bool {
	changed := false

	if slices.ContainsFunc(stockVars(), func(key string) bool {
		_, ok := env.Get(key)

		return !ok
	}) {
		for _, entry := range stockDefaults() {
			key, value, _ := strings.Cut(entry, "=")
			env.Set(key, value)
		}

		changed = true
	}

	for _, entry := range stockLayout() {
		key, value, _ := strings.Cut(entry, "=")
		if _, ok := env.Get(key); !ok {
			env.Set(key, value)

			changed = true
		}
	}

	return changed
}

// InstallStockRecipes is the way back: slot recipes Bose's U-Boot boots in place of ours,
// and the entries only our U-Boot reads removed, so a board back on Bose's bootloader has
// an environment that bootloader understands. Run it once Bose's bootloader is on NAND:
// the stock recipes use nboot.e, which our U-Boot does not have.
//
// An environment without Bose's own entries (RepairEnv rebuilt it after it was torn) gets
// them first (stockDefaults): Bose's U-Boot cannot boot its own kernel with our recipes. The
// USB stick does the same (rt_stock_env).
func (in *Installer) InstallStockRecipes(read Reader) error {
	return in.rewriteEnv(read, func(env *ubootenv.Env) (bool, error) {
		changed := false
		// Ours on every model (noConsoleWait); Bose's environment has 1.
		if v, ok := env.Get("bootdelay"); ok && v == "-2" {
			env.Set("bootdelay", "1")

			changed = true
		}

		if putStockDefaults(env) {
			changed = true
		}

		recipes, err := applyRecipes(env, stockRecipes())
		if err != nil {
			return false, err
		}

		changed = changed || recipes

		for _, entry := range mainlineTemplates()[2:] {
			key, _, _ := strings.Cut(entry, "=")
			if _, ok := env.Get(key); ok {
				env.Delete(key)

				changed = true
			}
		}

		return changed, nil
	})
}
