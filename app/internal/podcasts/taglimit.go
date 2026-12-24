// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"errors"
	"io"
)

// maxTag bounds one tag with its attributes, and a directive. The decoder holds all of a
// tag's attributes at once, at many times their size: one tag of 9 MiB of them took 700 MiB.
// The longest a feed has is an enclosure with a signed address of a few kilobytes.
const maxTag = 64 << 10

// errTag: a tag longer than maxTag.
var errTag = errors.New("a tag longer than any feed has")

// Where tagLimit is, as encoding/xml reads markup. It has to follow the decoder exactly: a
// place where it saw text while the decoder was still in a tag would let that tag grow.
const (
	inText        = iota
	inOpen        // after <
	inBang        // after <!
	inDash        // after <!-
	inTag         // in a start or end tag
	inComment     // after <!--, until -->
	inCDATA       // after <![, until ]]>
	inInstruction // after <?, until ?>
	inDirective   // after <! and a byte that starts no comment or CDATA, until its >
	inDirectiveLT // after < in a directive, matching !--
	inDirectiveComment
)

// tagLimit passes a feed on and ends it at a tag or directive longer than maxTag. Text,
// notes in CDATA, comments and processing instructions may be as long as they are: the
// decoder keeps those as they come.
type tagLimit struct {
	src   io.Reader
	state int
	quote byte   // the quote a value is open with, 0 outside one
	depth int    // the < a directive has open, as the decoder counts them
	match int    // how much of !-- follows a < in a directive
	tag   int    // the bytes of the tag so far
	last  uint64 // the last bytes read in this state, for the sequence that ends it
}

func (l *tagLimit) Read(out []byte) (int, error) {
	count, err := l.src.Read(out)

	for i := range count {
		if !l.step(out[i]) {
			return i, errTag
		}
	}

	return count, err //nolint:wrapcheck // io.EOF must reach the decoder as it is
}

// The sequences that end markup, as last holds them, and the masks for their length.
const (
	commentEnd     = 0x2d2d3e // -->
	cdataEnd       = 0x5d5d3e // ]]>
	instructionEnd = 0x3f3e   // ?>

	last2 = 0xffff
	last3 = 0xffffff

	byteBits = 8
)

// step takes one byte; false when the tag it is in grew past maxTag.
func (l *tagLimit) step(char byte) bool {
	l.last = l.last<<byteBits | uint64(char)

	switch l.state {
	case inText:
		if char == '<' {
			l.state, l.tag = inOpen, 0
		}
	case inComment:
		l.endAt(commentEnd, last3, inText)
	case inCDATA:
		l.endAt(cdataEnd, last3, inText)
	case inInstruction:
		l.endAt(instructionEnd, last2, inText)
	default:
		l.tag++

		l.markup(char)

		return l.tag <= maxTag
	}

	return true
}

// markup takes a byte of a tag or a directive.
func (l *tagLimit) markup(char byte) {
	switch l.state {
	case inOpen:
		l.open(char)
	case inBang:
		l.bang(char)
	case inDash:
		l.begin(inComment) // the decoder stops at anything but a second -
	case inTag:
		l.tagByte(char)
	case inDirective:
		if l.quote == 0 && char == '>' && l.depth == 0 {
			l.state = inText
		} else {
			l.directive(char)
		}
	case inDirectiveLT:
		l.directiveLT(char)
	default: // inDirectiveComment
		l.endAt(commentEnd, last3, inDirective)
	}
}

func (l *tagLimit) open(char byte) {
	switch char {
	case '!':
		l.state = inBang
	case '?':
		l.begin(inInstruction)
	default: // an element's name, or / and one
		l.state, l.quote = inTag, 0
		l.tagByte(char)
	}
}

func (l *tagLimit) bang(char byte) {
	switch char {
	case '-':
		l.state = inDash
	case '[':
		l.begin(inCDATA) // CDATA[ follows, which holds no ]
	default: // the decoder takes this first byte of a directive as it is
		l.state, l.quote, l.depth = inDirective, 0, 0
	}
}

func (l *tagLimit) tagByte(char byte) {
	switch {
	case l.quote != 0:
		if char == l.quote {
			l.quote = 0
		}
	case char == '"' || char == '\'':
		l.quote = char
	case char == '>':
		l.state = inText
	default: // a name, =, space
	}
}

// directive takes a byte of a directive as the decoder does: quotes hide < and >, which
// nest outside them, and <!-- opens a comment.
func (l *tagLimit) directive(char byte) {
	switch {
	case char == l.quote:
		l.quote = 0
	case l.quote != 0: // inside a value
	case char == '"' || char == '\'':
		l.quote = char
	case char == '>':
		l.depth--
	case char == '<':
		l.state, l.match = inDirectiveLT, 0
	default: // what the directive says
	}
}

func (l *tagLimit) directiveLT(char byte) {
	if char == "!--"[l.match] {
		l.match++

		if l.match == len("!--") {
			l.begin(inDirectiveComment)
		}

		return
	}

	// A < that opens no comment nests, and the decoder takes the byte after it as any other.
	l.state = inDirective
	l.depth++
	l.directive(char)
}

// begin enters markup that ends at a sequence. The decoder looks for it only in what follows
// the opening, so <!--> is no whole comment.
func (l *tagLimit) begin(state int) {
	l.state, l.last = state, 0
}

// endAt goes on in next after the sequence that ends the markup.
func (l *tagLimit) endAt(sequence, mask uint64, next int) {
	if l.last&mask == sequence {
		l.state, l.last = next, 0
	}
}
