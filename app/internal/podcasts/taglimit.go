// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"errors"
	"io"
)

// maxTag bounds one tag with its attributes. The decoder holds all of a tag's attributes at
// once, at many times their size: one tag of 9 MiB of them took 700 MiB. The longest a feed
// has is an enclosure with a signed address of a few kilobytes.
const maxTag = 64 << 10

// errTag: a tag longer than maxTag.
var errTag = errors.New("a tag longer than any feed has")

// What tagLimit is in: text, a tag, or markup whose length does not matter (a comment,
// CDATA or a processing instruction) until the sequence that ends it.
const (
	inText = iota
	inTag
	inComment
	inCDATA
	inInstruction
)

// tagLimit passes a feed on and ends it at a tag longer than maxTag. Text, notes in CDATA
// and comments may be as long as they are: the decoder keeps those as they come.
type tagLimit struct {
	src   io.Reader
	state int
	quote byte   // the quote an attribute value in the tag is open with
	tag   int    // the bytes of the tag so far
	last  uint64 // the last eight bytes, for the sequences that start and end markup
}

func (l *tagLimit) Read(out []byte) (int, error) {
	n, err := l.src.Read(out)

	for i := range n {
		if !l.step(out[i]) {
			return i, errTag
		}
	}

	return n, err //nolint:wrapcheck // io.EOF must reach the decoder as it is
}

// Byte sequences, as the last bytes read hold them.
const (
	commentOpen  = 0x3c212d2d         // <!--
	commentEnd   = 0x2d2d3e           // -->
	cdataOpen    = 0x215b43444154415b // ![CDATA[, after <
	cdataEnd     = 0x5d5d3e           // ]]>
	instructOpen = 0x3c3f             // <?
	instructEnd  = 0x3f3e             // ?>

	last2 = 0xffff     // the last two bytes
	last3 = 0xffffff   // the last three
	last4 = 0xffffffff // the last four
)

// step takes one byte; false when the tag it is in grew past maxTag.
func (l *tagLimit) step(b byte) bool {
	l.last = l.last<<8 | uint64(b)

	switch l.state {
	case inText:
		if b == '<' {
			l.state, l.tag, l.quote = inTag, 1, 0
		}
	case inTag:
		return l.tagByte(b)
	case inComment:
		l.endAt(commentEnd, last3)
	case inCDATA:
		l.endAt(cdataEnd, last3)
	default: // inInstruction
		l.endAt(instructEnd, last2)
	}

	return true
}

// tagByte takes a byte of a tag.
func (l *tagLimit) tagByte(b byte) bool {
	l.tag++

	switch {
	case l.tag == len("<?") && l.last&last2 == instructOpen:
		l.state = inInstruction
	case l.tag == len("<!--") && l.last&last4 == commentOpen:
		l.state = inComment
	case l.tag == len("<![CDATA[") && l.last == cdataOpen:
		l.state = inCDATA
	case l.quote != 0:
		if b == l.quote {
			l.quote = 0
		}
	case b == '"' || b == '\'':
		l.quote = b
	case b == '>':
		l.state = inText
	}

	return l.tag <= maxTag
}

// endAt goes back to text after the sequence that ends the markup.
func (l *tagLimit) endAt(sequence, mask uint64) {
	if l.last&mask == sequence {
		l.state = inText
	}
}
