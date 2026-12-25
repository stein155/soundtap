// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package raop

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

// TestPTPMessages holds the messages to the layout a receiver's clock daemon reads: the
// common header, the Follow_Up's 48-bit seconds and nanoseconds and its information TLV, the
// grandmaster in Announce.
func TestPTPMessages(t *testing.T) {
	t.Parallel()

	master := &ptpMaster{id: 0x0102030405060708}
	sent := time.Unix(0x123456789a, 987654321)

	for name, msg := range map[string]struct {
		got  []byte
		want string
	}{
		"sync": {
			master.header(ptpSync, ptpSyncBytes, 7, ptpControlSync, ptpTwoStep, 0),
			"1002002c00000200" + "0000000000000000" + "00000000" + "0102030405060708" + "0001" + "0007" + "00fd" +
				"00000000000000000000",
		},
		"follow-up": {
			master.followUp(7, sent),
			"1802004c00000000" + "0000000000000000" + "00000000" + "0102030405060708" + "0001" + "0007" + "02fd" +
				"00123456789a" + "3ade68b1" + "0003" + "001c" + "0080c2" + "000001" + strings.Repeat("00", 22),
		},
		"announce": {
			master.announce(3),
			"1b02004000000008" + "0000000000000000" + "00000000" + "0102030405060708" + "0001" + "0003" + "05fe" +
				"00000000000000000000" + "0025" + "00" + "80" + "f8" + "fe" + "ffff" + "80" + "0102030405060708" +
				"0000" + "a0",
		},
	} {
		if got := hex.EncodeToString(msg.got); got != msg.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, msg.want)
		}
	}
}
