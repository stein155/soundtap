/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/* Entered as U-Boot enters a kernel: r2 holds the device tree, the MMU is off. The stack
 * grows down from the load address, into the 32 KiB a kernel gets below itself. */
	.section .text.start, "ax"
	.arm
	.global _start
_start:
	ldr	sp, =_start
	mov	r0, r2
	bl	standin
1:	wfi
	b	1b
