package document

// The wrappers in this file are adapted from github.com/charmbracelet/x/ansi
// v0.11.9 (wrap.go: Hardwrap, Wordwrap and Wrap).
//
// Copyright (c) 2023 Charmbracelet, Inc.
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to
// deal in the Software without restriction, including without limitation the
// rights to use, copy, modify, merge, publish, distribute, sublicense, and/or
// sell copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
// FROM, OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS
// IN THE SOFTWARE.
//
// They differ from the originals only in what they take as one character: a
// whole grapheme cluster read across the escape sequences inside it (see
// ttySegments), an ASCII character together with the marks that follow it
// included, and a fragment's pad together with the cluster it guards (a pad
// the line cannot hold with it is dropped, see ttyUnstrandPads). The originals take an ASCII character alone and stop a cluster at
// an escape sequence, so they can break a line between a character and a mark
// written after a style change, leaving the mark at the start of the next
// line. A cluster that holds an escape sequence and starts with a space is a
// character, not a break opportunity: the escape sequence cannot be dropped
// with the space. Everything else, and the output for text without such
// clusters, is the originals'.

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
)

const nbsp = 0xA0

// ttyUnits looks up, in order, the grapheme cluster that starts at a position
// of the string it was built for.
type ttyUnits struct {
	s    string
	segs []ttySegment
	i    int
}

func newTTYUnits(s string, limit int) *ttyUnits {
	return &ttyUnits{s: s, segs: ttySegments(s, limit)}
}

// at returns the cluster starting at byte pos and its width.
func (u *ttyUnits) at(pos int) (string, int) {
	for u.i < len(u.segs) && u.segs[u.i].start < pos {
		u.i++
	}
	if u.i < len(u.segs) && u.segs[u.i].start == pos {
		return u.s[pos:u.segs[u.i].end], u.segs[u.i].width
	}
	return ansi.FirstGraphemeCluster(u.s[pos:], ansi.GraphemeWidth)
}

// hasEscape reports whether the cluster c holds an escape sequence.
func hasEscape(c string) bool { return strings.IndexByte(c, 0x1b) >= 0 }

// ttyHardwrap is ansi.Hardwrap that never breaks inside a grapheme cluster.
func ttyHardwrap(s string, limit int, preserveSpace bool) string {
	if limit < 1 {
		return s
	}
	units := newTTYUnits(s, limit)
	var (
		buf          strings.Builder
		curWidth     int
		forceNewline bool
		pstate       = parser.GroundState
	)
	addNewline := func() {
		buf.WriteByte('\n')
		curWidth = 0
	}
	for i := 0; i < len(s); {
		state, action := parser.Table.Transition(pstate, s[i])
		if state == parser.Utf8State {
			cluster, width := units.at(i)
			i += len(cluster)
			if curWidth+width > limit {
				addNewline()
			}
			if !preserveSpace && curWidth == 0 && len(cluster) <= 4 {
				// Skip spaces at the beginning of a line
				if r, _ := utf8.DecodeRuneInString(cluster); r != utf8.RuneError && unicode.IsSpace(r) {
					pstate = parser.GroundState
					continue
				}
			}
			buf.WriteString(cluster)
			curWidth += width
			pstate = parser.GroundState
			continue
		}
		switch action {
		case parser.PrintAction, parser.ExecuteAction:
			if s[i] == '\n' {
				addNewline()
				forceNewline = false
				break
			}
			if action == parser.PrintAction {
				if cluster, width := units.at(i); len(cluster) > 1 {
					// An ASCII character with the marks that follow it.
					if curWidth+width > limit {
						addNewline()
						forceNewline = true
					}
					if curWidth == 0 {
						forceNewline = false
					}
					buf.WriteString(cluster)
					curWidth += width
					i += len(cluster)
					pstate = parser.GroundState
					continue
				}
			}
			if curWidth+1 > limit {
				addNewline()
				forceNewline = true
			}
			// Skip spaces at the beginning of a line
			if curWidth == 0 {
				if !preserveSpace && forceNewline && unicode.IsSpace(rune(s[i])) {
					break
				}
				forceNewline = false
			}
			buf.WriteByte(s[i])
			if action == parser.PrintAction {
				curWidth++
			}
		default:
			buf.WriteByte(s[i])
		}
		if pstate != parser.Utf8State {
			pstate = state
		}
		i++
	}
	return ttyUnstrandPads(buf.String())
}

// ttyWordwrap is ansi.Wordwrap that never breaks inside a grapheme cluster.
func ttyWordwrap(s string, limit int, breakpoints string) string {
	if limit < 1 {
		return s
	}
	units := newTTYUnits(s, limit)
	var (
		buf      strings.Builder
		word     strings.Builder
		space    strings.Builder
		curWidth int
		wordLen  int
		pstate   = parser.GroundState
	)
	addSpace := func() {
		curWidth += space.Len()
		buf.WriteString(space.String())
		space.Reset()
	}
	addWord := func() {
		if word.Len() == 0 {
			return
		}
		addSpace()
		curWidth += wordLen
		buf.WriteString(word.String())
		word.Reset()
		wordLen = 0
	}
	addNewline := func() {
		buf.WriteByte('\n')
		curWidth = 0
		space.Reset()
	}
	addToWord := func(cluster string, width int) {
		word.WriteString(cluster)
		wordLen += width
		if curWidth+space.Len()+wordLen > limit && wordLen < limit {
			addNewline()
		}
	}
	for i := 0; i < len(s); {
		state, action := parser.Table.Transition(pstate, s[i])
		if state == parser.Utf8State {
			cluster, width := units.at(i)
			i += len(cluster)
			r, _ := utf8.DecodeRuneInString(cluster)
			switch {
			case r != utf8.RuneError && unicode.IsSpace(r) && r != nbsp && !hasEscape(cluster):
				addWord()
				space.WriteRune(r)
			case strings.ContainsAny(cluster, breakpoints):
				addSpace()
				addWord()
				buf.WriteString(cluster)
				curWidth++
			default:
				addToWord(cluster, width)
			}
			pstate = parser.GroundState
			continue
		}
		switch action {
		case parser.PrintAction, parser.ExecuteAction:
			r := rune(s[i])
			if action == parser.PrintAction {
				if cluster, width := units.at(i); len(cluster) > 1 {
					// An ASCII character with the marks that follow it.
					if r == '-' || runeContainsAny(r, breakpoints) {
						addSpace()
						addWord()
						buf.WriteString(cluster)
						curWidth += width
					} else {
						addToWord(cluster, width)
					}
					i += len(cluster)
					pstate = parser.GroundState
					continue
				}
			}
			switch {
			case r == '\n':
				if wordLen == 0 {
					if curWidth+space.Len() > limit {
						curWidth = 0
					} else {
						buf.WriteString(space.String())
					}
					space.Reset()
				}
				addWord()
				addNewline()
			case unicode.IsSpace(r):
				addWord()
				space.WriteByte(s[i])
			case r == '-':
				fallthrough
			case runeContainsAny(r, breakpoints):
				addSpace()
				addWord()
				buf.WriteByte(s[i])
				curWidth++
			default:
				addToWord(s[i:i+1], 1)
			}
		default:
			word.WriteByte(s[i])
		}
		if pstate != parser.Utf8State {
			pstate = state
		}
		i++
	}
	addWord()
	return ttyUnstrandPads(buf.String())
}

// ttyWrap is ansi.Wrap that never breaks inside a grapheme cluster.
func ttyWrap(s string, limit int, breakpoints string) string {
	if limit < 1 {
		return s
	}
	units := newTTYUnits(s, limit)
	var (
		buf        strings.Builder
		word       strings.Builder
		space      strings.Builder
		spaceWidth int // width of the space buffer
		curWidth   int // written width of the line
		wordLen    int // word buffer len without ANSI escape codes
		pstate     = parser.GroundState
	)
	addSpace := func() {
		if spaceWidth == 0 && space.Len() == 0 {
			return
		}
		curWidth += spaceWidth
		buf.WriteString(space.String())
		space.Reset()
		spaceWidth = 0
	}
	addWord := func() {
		if word.Len() == 0 {
			return
		}
		addSpace()
		curWidth += wordLen
		buf.WriteString(word.String())
		word.Reset()
		wordLen = 0
	}
	addNewline := func() {
		buf.WriteByte('\n')
		curWidth = 0
		space.Reset()
		spaceWidth = 0
	}
	// addCluster adds a cluster that is not ASCII alone, as the original adds
	// a multi-byte one.
	addCluster := func(cluster string, width int) {
		if wordLen+width > limit {
			// Hardwrap the word if it's too long
			addWord()
		}
		word.WriteString(cluster)
		wordLen += width
		if curWidth+wordLen+spaceWidth > limit {
			addNewline()
		}
		if wordLen == limit {
			// Hardwrap the word if it's too long
			addWord()
		}
	}
	// addASCII adds a word character, as the original adds an ASCII one. A
	// cluster wider than one cell (a digit with VS16, a keycap) is added as
	// the original adds a multi-byte one: the ASCII tests compare against
	// the limit with ==, assuming a step of one cell, and a wider step would
	// pass the limit without wrapping, writing an empty line per character.
	addASCII := func(cluster string, width int) {
		if width > 1 {
			addCluster(cluster, width)
			return
		}
		if curWidth == limit {
			addNewline()
		}
		word.WriteString(cluster)
		wordLen += width
		if wordLen == limit {
			// Hardwrap the word if it's too long
			addWord()
		}
		if curWidth+wordLen+spaceWidth > limit {
			addNewline()
		}
	}
	// addBreakpoint adds a breakpoint character.
	addBreakpoint := func(cluster string, width int) {
		addSpace()
		if curWidth+wordLen+width > limit {
			// We can't fit the breakpoint in the current line, treat
			// it as part of the word.
			word.WriteString(cluster)
			wordLen += width
		} else {
			addWord()
			buf.WriteString(cluster)
			curWidth += width
		}
	}
	for i := 0; i < len(s); {
		state, action := parser.Table.Transition(pstate, s[i])
		if state == parser.Utf8State {
			cluster, width := units.at(i)
			i += len(cluster)
			r, _ := utf8.DecodeRuneInString(cluster)
			switch {
			case r != utf8.RuneError && unicode.IsSpace(r) && r != nbsp && !hasEscape(cluster): // nbsp is a non-breaking space
				addWord()
				space.WriteRune(r)
				spaceWidth += width
			case strings.ContainsAny(cluster, breakpoints):
				addSpace()
				if curWidth+wordLen+width > limit {
					word.WriteString(cluster)
					wordLen += width
				} else {
					addWord()
					buf.WriteString(cluster)
					curWidth += width
				}
			default:
				addCluster(cluster, width)
			}
			pstate = parser.GroundState
			continue
		}
		switch action {
		case parser.PrintAction, parser.ExecuteAction:
			r := rune(s[i])
			if action == parser.PrintAction {
				if cluster, width := units.at(i); len(cluster) > 1 {
					// An ASCII character with the marks that follow it.
					if r == '-' || runeContainsAny(r, breakpoints) {
						addBreakpoint(cluster, width)
					} else {
						addASCII(cluster, width)
					}
					i += len(cluster)
					pstate = parser.GroundState
					continue
				}
			}
			switch {
			case r == '\n':
				if wordLen == 0 {
					if curWidth+spaceWidth > limit {
						curWidth = 0
					} else {
						// preserve whitespaces
						buf.WriteString(space.String())
					}
					space.Reset()
					spaceWidth = 0
				}
				addWord()
				addNewline()
			case unicode.IsSpace(r):
				addWord()
				space.WriteRune(r)
				spaceWidth++
			case r == '-':
				fallthrough
			case runeContainsAny(r, breakpoints):
				addBreakpoint(s[i:i+1], 1)
			default:
				addASCII(s[i:i+1], 1)
			}
		default:
			word.WriteByte(s[i])
		}
		if pstate != parser.Utf8State {
			pstate = state
		}
		i++
	}
	if wordLen == 0 {
		if curWidth+spaceWidth > limit {
			curWidth = 0
		} else {
			// preserve whitespaces
			buf.WriteString(space.String())
		}
		space.Reset()
		spaceWidth = 0
	}
	addWord()
	return ttyUnstrandPads(buf.String())
}

func runeContainsAny(r rune, s string) bool {
	for _, c := range s {
		if c == r {
			return true
		}
	}
	return false
}
