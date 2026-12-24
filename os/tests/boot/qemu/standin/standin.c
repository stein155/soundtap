/* SPDX-License-Identifier: GPL-3.0-only */
/* SPDX-FileCopyrightText: 2026 SoundTap contributors */

/*
 * What the boot test puts in the slot that holds Bose's software on a speaker: a "kernel"
 * that says on U-Boot's console (UART0) which device tree and command line U-Boot gave it,
 * and stops. No Bose file can be in the repository (ADR 0049), and this says exactly what
 * the test wants to know: the tree's model and the bootargs in /chosen.
 */
#include <stdint.h>

#define UART0_THR	(*(volatile uint32_t *)0x44e09000)
#define UART0_LSR	(*(volatile uint32_t *)0x44e09014)
#define LSR_THRE	0x20

#define FDT_MAGIC	0xd00dfeedu
#define FDT_BEGIN_NODE	1
#define FDT_END_NODE	2
#define FDT_PROP	3
#define FDT_NOP		4

static void put(const char *s)
{
	for (; *s; s++) {
		while (!(UART0_LSR & LSR_THRE))
			;
		UART0_THR = (uint8_t)*s;
	}
}

static uint32_t be32(const uint8_t *p)
{
	return (uint32_t)p[0] << 24 | (uint32_t)p[1] << 16 | (uint32_t)p[2] << 8 | p[3];
}

static int same(const char *a, const char *b)
{
	while (*a && *a == *b) {
		a++;
		b++;
	}
	return *a == *b;
}

/* cppcheck-suppress unusedFunction ; start.S calls it */
void standin(const uint8_t *fdt)
{
	const uint8_t *p, *strings;
	const char *model = "none", *bootargs = "none";
	int depth = 0, chosen = 0;

	if (be32(fdt) != FDT_MAGIC) {
		put("\r\nSTAND-IN no device tree\r\n");
		return;
	}
	p = fdt + be32(fdt + 8);
	strings = fdt + be32(fdt + 12);
	for (;;) {
		uint32_t token = be32(p);

		p += 4;
		if (token == FDT_BEGIN_NODE) {
			const char *name = (const char *)p;
			uint32_t len = 0;

			depth++;
			if (depth == 2)
				chosen = same(name, "chosen");
			while (name[len])
				len++;
			p += (len + 4) & ~3u;
		} else if (token == FDT_END_NODE) {
			depth--;
		} else if (token == FDT_PROP) {
			uint32_t len = be32(p);
			const char *name = (const char *)strings + be32(p + 4);

			p += 8;
			if (depth == 1 && same(name, "model"))
				model = (const char *)p;
			if (depth == 2 && chosen && same(name, "bootargs"))
				bootargs = (const char *)p;
			p += (len + 3) & ~3u;
		} else if (token != FDT_NOP) {
			break;
		}
	}
	put("\r\nSTAND-IN tree=");
	put(model);
	put("\r\nSTAND-IN bootargs=");
	put(bootargs);
	put("\r\nSTAND-IN end\r\n");
}
