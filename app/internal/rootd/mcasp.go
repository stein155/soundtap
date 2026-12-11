// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package rootd

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// McASP0's transmit control and its module's clock control on the AM335x.
const (
	cmPerBase       = 0x44e00000
	cmMcASP0ClkCtrl = 0x34
	mcasp0Base      = 0x48038000
	mcaspGBLCTLX    = 0xa0
	mcaspMapSize    = 0x1000
	// idleStatus is CM_PER_MCASP0_CLKCTRL's IDLEST: 0 while the module is functional.
	idleStatus = 0x30000
)

// readMcASP0 returns McASP0's GBLCTLX, or idle when the module is not clocked. An idle
// module's registers are not read: on the AM335x that read faults.
func readMcASP0() (uint32, bool, error) {
	mem, err := os.OpenFile("/dev/mem", os.O_RDONLY|os.O_SYNC, 0)
	if err != nil {
		return 0, false, fmt.Errorf("McASP: %w", err)
	}
	defer mem.Close()

	clockCtrl, err := mapWord(mem, cmPerBase, cmMcASP0ClkCtrl)
	if err != nil {
		return 0, false, fmt.Errorf("map CM_PER: %w", err)
	}

	if clockCtrl&idleStatus != 0 {
		return 0, true, nil
	}

	gblctlx, err := mapWord(mem, mcasp0Base, mcaspGBLCTLX)
	if err != nil {
		return 0, false, fmt.Errorf("map McASP0: %w", err)
	}

	return gblctlx, false, nil
}

// mapWord reads the 32-bit register at base+off through mem.
func mapWord(mem *os.File, base int64, off int) (uint32, error) {
	page, err := syscall.Mmap(int(mem.Fd()), base, mcaspMapSize, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return 0, fmt.Errorf("mmap %#x: %w", base, err)
	}
	defer func() { _ = syscall.Munmap(page) }()

	return *(*uint32)(unsafe.Pointer(&page[off])), nil
}
