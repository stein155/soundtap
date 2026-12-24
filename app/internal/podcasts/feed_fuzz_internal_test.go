// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

package podcasts

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
)

// held is how many bytes of a tag the decoder holds in one token: a tag's names and values,
// or a directive's text. Text, comments and instructions are not tagLimit's to bound. An
// attribute without a value gets its name as one, which is not counted twice: the tag
// had it once.
func held(token xml.Token) int {
	switch token := token.(type) {
	case xml.StartElement:
		size := len(token.Name.Space) + len(token.Name.Local)
		for _, attr := range token.Attr {
			size += len(attr.Name.Space) + len(attr.Name.Local)
			if attr.Value != attr.Name.Local {
				size += len(attr.Value)
			}
		}

		return size
	case xml.EndElement:
		return len(token.Name.Space) + len(token.Name.Local)
	case xml.Directive:
		return len(token)
	default:
		return 0
	}
}

// FuzzTagLimit is tagLimit against the decoder it reads ahead of, set up as parseFeed sets
// it up: wherever the two disagree on where a tag is, a tag can grow past maxTag, and no
// token that long may come out. The seeds are what TestParseFeedStopsAtWhatNoFeedHas
// stops at, just past maxTag. `go test` runs the seeds; `go test -fuzz=FuzzTagLimit
// ./internal/podcasts` searches further.
func FuzzTagLimit(f *testing.F) {
	const long = maxTag + maxTag/8

	attributes := "<item" + strings.Repeat(" c", long/2) + ">"
	whole := feedHead + item(2) + item(1)

	var namespaces strings.Builder
	for n := range long / len(` xmlns:p0000=""`) {
		fmt.Fprintf(&namespaces, ` xmlns:p%04d=""`, n)
	}

	for _, seed := range []string{
		whole + "</channel></rss>",
		whole + strings.Repeat("<a>", long/len("<a>")),
		whole + attributes,
		whole + "<item" + strings.Repeat(` a=">"`, long/len(` a=">"`)) + ">",
		whole + "<item" + strings.Repeat(` a='<'`, long/len(` a='<'`)) + ">",
		whole + "<" + strings.Repeat("a", long) + ">",
		// Under maxTag: one attribute without a value, whose name the decoder gives twice.
		whole + "<a " + strings.Repeat("c", maxTag/2+maxTag/8) + ">",
		whole + "</" + strings.Repeat("a", long) + ">",
		// The decoder nests < and > inside a directive, and CDATA means nothing there.
		whole + "<!DOCTYPE x <y> <![CDATA[ > >" + attributes,
		whole + "<!DOCTYPE x [" + strings.Repeat("<!ENTITY a 'b'>", long/len("<!ENTITY a 'b'>")) + "]>",
		whole + "<!DOCTYPE x <!-- > --> '>' \">\" <" + strings.Repeat("y", long) + ">>",
		// <!--> opens a comment that the > does not close.
		whole + "<!--> <x ' --> <item b='>'" + attributes[len("<item"):],
		whole + "<![CDATA[ <x ]]><?x <y ?>" + attributes,
		whole + "<a" + namespaces.String() + ">",
		"<",
		"",
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		dec := xml.NewDecoder(&tagLimit{src: strings.NewReader(string(data))})
		dec.Strict = false
		dec.Entity = xml.HTMLEntity

		for {
			token, err := dec.RawToken()
			if err != nil {
				return
			}

			if size := held(token); size > maxTag {
				t.Fatalf("a %T of %d bytes came out, over %d", token, size, maxTag)
			}
		}
	})
}
