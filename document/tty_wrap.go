package document

// The wrappers in this file are adapted from github.com/charmbracelet/x/ansi
// v0.12.4 (wrap.go: Hardwrap, Wordwrap and Wrap).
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
// They differ from the originals in two ways. First, in what they take as one
// character: a whole grapheme cluster read across the escape sequences inside
// it (see ttySegments), an ASCII character together with the marks that
// follow it included, and a fragment's pad together with the cluster it
// guards (a pad the line cannot hold with it is dropped, see
// ttyUnstrandPads). The originals take an ASCII character alone and stop a
// cluster at an escape sequence, so they can break a line between a
// character and a mark written after a style change, leaving the mark at the
// start of the next line. A cluster that holds an escape sequence and starts
// with a space is a character, not a break opportunity: the escape sequence
// cannot be dropped with the space; so is a space with marks after it.
//
// Second, they keep every line within the limit and write no empty line the
// input does not hold, where the originals do not: no line is wider than the
// limit unless it is one cluster wider than the limit (or, for ttyWordwrap,
// which breaks no word, one word with no space or hyphen to break at), and a
// line break for wrapping is written only between two clusters (ttyLines).
// The originals can write an empty line before a cluster wider than the limit
// (Hardwrap) and before a word that only spaces come before (Wordwrap); and
// past the end of a line, a space or a hyphen after one (Wordwrap), a space
// beside an escape sequence, and a character after a cluster wider than the
// limit (Wrap). Wherever the originals' output keeps within the limit and
// writes no such empty line, and the text has no clusters of the kinds above,
// the output is theirs, but for a space wider than the limit, which is dropped.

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

// ttyLines is the output of a wrapper. A wrap never writes an empty line
// (ansi's wrappers do, before a cluster or word wider than the limit, before a
// pending space at the very start, and where a line break in the input or
// the end of the text follows a wrap): a line break for wrapping is written
// only once the line holds a cluster and another cluster follows. Escape
// sequences written between the two go after the break, as ansi's put them;
// with no cluster after them, on the line before.
type ttyLines struct {
	b    strings.Builder
	text bool            // the current line holds a cluster
	brk  bool            // a wrap ended the line; the break is not written yet
	held strings.Builder // escape sequences written since the wrap
}

// esc writes escape sequences.
func (l *ttyLines) esc(s string) {
	if l.brk {
		l.held.WriteString(s)
	} else {
		l.b.WriteString(s)
	}
}

// put writes text holding a cluster.
func (l *ttyLines) put(s string) {
	if l.brk {
		l.b.WriteByte('\n')
		l.b.WriteString(l.held.String())
		l.held.Reset()
		l.brk = false
	}
	l.b.WriteString(s)
	l.text = true
}

// release drops a wrap no cluster followed.
func (l *ttyLines) release() {
	if l.brk {
		l.b.WriteString(l.held.String())
		l.held.Reset()
		l.brk = false
	}
}

// newline ends the current line, as a line break in the input does.
func (l *ttyLines) newline() {
	l.release()
	l.b.WriteByte('\n')
	l.text = false
}

// wrap ends the current line for wrapping, unless it holds no cluster yet,
// and reports whether it did.
func (l *ttyLines) wrap() bool {
	if !l.text {
		return false
	}
	l.brk, l.text = true, false
	return true
}

func (l *ttyLines) String() string {
	l.release()
	return l.b.String()
}

// ttyHardwrap is ansi.Hardwrap that never breaks inside a grapheme cluster
// and never writes an empty line.
func ttyHardwrap(s string, limit int, preserveSpace bool) string {
	if limit < 1 {
		return s
	}
	units := newTTYUnits(s, limit)
	var (
		buf          ttyLines
		curWidth     int
		forceNewline bool
		pstate       = parser.GroundState
	)
	// addNewline breaks the line; it returns false, and leaves the line as it
	// is, when the line holds nothing yet.
	addNewline := func() bool {
		if !buf.wrap() {
			return false
		}
		curWidth = 0
		return true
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
			buf.put(cluster)
			curWidth += width
			pstate = parser.GroundState
			continue
		}
		switch action {
		case parser.PrintAction, parser.ExecuteAction:
			if s[i] == '\n' {
				buf.newline()
				curWidth = 0
				forceNewline = false
				break
			}
			if action == parser.PrintAction {
				if cluster, width := units.at(i); len(cluster) > 1 {
					// An ASCII character with the marks that follow it.
					if curWidth+width > limit && addNewline() {
						forceNewline = true
					}
					if curWidth == 0 {
						forceNewline = false
					}
					buf.put(cluster)
					curWidth += width
					i += len(cluster)
					pstate = parser.GroundState
					continue
				}
			}
			if curWidth+1 > limit && addNewline() {
				forceNewline = true
			}
			// Skip spaces at the beginning of a line
			if curWidth == 0 {
				if !preserveSpace && forceNewline && unicode.IsSpace(rune(s[i])) {
					break
				}
				forceNewline = false
			}
			buf.put(s[i : i+1])
			if action == parser.PrintAction {
				curWidth++
			}
		default:
			buf.esc(s[i : i+1])
		}
		if pstate != parser.Utf8State {
			pstate = state
		}
		i++
	}
	return ttyUnstrandPads(buf.String())
}

// ttyWordwrap is ansi.Wordwrap that never breaks inside a grapheme cluster,
// never writes an empty line, and never makes a line wider than the limit
// unless the line is one word with no break opportunity in it (Wordwrap does
// not break words): ansi's can write a space, or a hyphen after one, past the
// end of a line.
func ttyWordwrap(s string, limit int, breakpoints string) string {
	if limit < 1 {
		return s
	}
	units := newTTYUnits(s, limit)
	var (
		buf        ttyLines
		word       strings.Builder
		space      strings.Builder
		curWidth   int // as ansi's counts it: a space by its bytes
		cells      int // the cells of the line
		spaceCells int // the cells of the space buffer
		wordLen    int
		wordText   bool // the word holds a cluster
		pstate     = parser.GroundState

		// wordStart reports whether the word has no letter or digit yet: a
		// line does not break after a hyphen there, as in "--option".
		wordStart = true
	)
	addNewline := func() {
		if buf.wrap() {
			curWidth, cells = 0, 0
		}
		space.Reset()
		spaceCells = 0
	}
	addSpace := func() {
		if space.Len() == 0 {
			return
		}
		if cells+spaceCells > limit {
			addNewline()
			return
		}
		curWidth += space.Len()
		cells += spaceCells
		buf.put(space.String())
		space.Reset()
		spaceCells = 0
	}
	addWord := func() {
		if word.Len() == 0 {
			return
		}
		if !wordText {
			// Escape sequences alone are written in place; a space that does
			// not fit waits for a line break to drop it.
			if cells+spaceCells <= limit {
				addSpace()
			}
			buf.esc(word.String())
			word.Reset()
			return
		}
		if cells+spaceCells+wordLen > limit {
			addNewline()
		}
		addSpace()
		curWidth += wordLen
		cells += wordLen
		buf.put(word.String())
		word.Reset()
		wordLen = 0
		wordText = false
	}
	addToWord := func(cluster string, width int) {
		wordStart = wordStart && !startsAlphanumeric(cluster)
		word.WriteString(cluster)
		wordLen += width
		wordText = true
		if curWidth+space.Len()+wordLen > limit && (curWidth > 0 || wordLen < limit) {
			addNewline()
		}
	}
	// addBreak adds a breakpoint, which ends the word before it: it goes on
	// the line with that word, a new one if this has no room for both.
	addBreak := func(cluster string, width int) {
		if curWidth > 0 && curWidth+space.Len()+wordLen+width > limit {
			addNewline()
		}
		word.WriteString(cluster)
		wordLen += width
		wordText = true
		addWord()
		wordStart = cluster[0] != '-'
	}
	for i := 0; i < len(s); {
		state, action := parser.Table.Transition(pstate, s[i])
		if state == parser.Utf8State {
			cluster, width := units.at(i)
			i += len(cluster)
			r, size := utf8.DecodeRuneInString(cluster)
			switch {
			case r != utf8.RuneError && unicode.IsSpace(r) && r != nbsp && size == len(cluster):
				addWord()
				space.WriteRune(r)
				spaceCells += width
				wordStart = true
			case strings.ContainsAny(cluster, breakpoints):
				addBreak(cluster, 1)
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
					if isBreakpoint(r, breakpoints, wordStart) {
						addBreak(cluster, width)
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
					if cells+spaceCells <= limit && curWidth+space.Len() <= limit && space.Len() > 0 {
						buf.put(space.String())
					}
					space.Reset()
					spaceCells = 0
				}
				addWord()
				buf.newline()
				curWidth, cells = 0, 0
				space.Reset()
				spaceCells = 0
				wordStart = true
			case unicode.IsSpace(r):
				addWord()
				space.WriteByte(s[i])
				spaceCells++
				wordStart = true
			case isBreakpoint(r, breakpoints, wordStart):
				addBreak(s[i:i+1], 1)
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

// ttyWrap is ansi.Wrap that never breaks inside a grapheme cluster and keeps
// every line within the limit, unless the line is one cluster wider than the
// limit, without writing an empty line. Where ansi's is within the limit, the
// output is ansi's; ansi's can write a space beside an escape sequence, or a
// character after a cluster wider than the limit, past the end of a line.
func ttyWrap(s string, limit int, breakpoints string) string {
	if limit < 1 {
		return s
	}
	units := newTTYUnits(s, limit)
	var (
		buf        ttyLines
		word       strings.Builder
		space      strings.Builder
		spaceWidth int  // width of the space buffer
		curWidth   int  // written width of the line
		wordLen    int  // word buffer len without ANSI escape codes
		wordText   bool // the word holds a cluster
		pstate     = parser.GroundState

		// wordStart reports whether the word has no letter or digit yet: a
		// line does not break after a hyphen there, as in "--option".
		wordStart = true
	)
	// addNewline breaks the line, dropping the pending space; on a line that
	// holds nothing yet it only drops the space.
	addNewline := func() {
		if buf.wrap() {
			curWidth = 0
		}
		space.Reset()
		spaceWidth = 0
	}
	addSpace := func() {
		if spaceWidth == 0 && space.Len() == 0 {
			return
		}
		if curWidth+spaceWidth > limit {
			// The space does not fit: the line breaks there.
			addNewline()
			return
		}
		curWidth += spaceWidth
		buf.put(space.String())
		space.Reset()
		spaceWidth = 0
	}
	addWord := func() {
		if word.Len() == 0 {
			return
		}
		if !wordText {
			// Escape sequences alone are written in place; a space that does
			// not fit waits for a line break to drop it.
			if curWidth+spaceWidth <= limit {
				addSpace()
			}
			buf.esc(word.String())
			word.Reset()
			return
		}
		if curWidth+spaceWidth+wordLen > limit {
			addNewline()
		}
		addSpace()
		buf.put(word.String())
		curWidth += wordLen
		word.Reset()
		wordLen = 0
		wordText = false
	}
	// addCluster adds a cluster to the word, as the original adds a multi-byte
	// one. No word gets wider than the limit, unless it is one cluster.
	addCluster := func(cluster string, width int) {
		wordStart = wordStart && !startsAlphanumeric(cluster)
		if wordLen+width > limit {
			// Hardwrap the word if it's too long
			addWord()
		}
		word.WriteString(cluster)
		wordLen += width
		wordText = true
		if curWidth+wordLen+spaceWidth > limit {
			addNewline()
		}
		if wordLen == limit {
			// Hardwrap the word if it's too long
			addWord()
		}
	}
	// addBreakpoint adds a breakpoint character: on the line with the pending
	// space and word if all three fit, else as part of the word, which then
	// goes on the next line without the space.
	addBreakpoint := func(cluster string, width int) {
		if curWidth+spaceWidth+wordLen+width > limit {
			addCluster(cluster, width)
			return
		}
		addSpace()
		addWord()
		buf.put(cluster)
		curWidth += width
		wordStart = cluster[0] != '-'
	}
	// flushSpace writes the pending space at a line break in the input, or
	// at its end, if it fits.
	flushSpace := func() {
		if wordLen == 0 {
			if curWidth+spaceWidth > limit {
				curWidth = 0
			} else if space.Len() > 0 {
				// preserve whitespaces
				buf.put(space.String())
			}
			space.Reset()
			spaceWidth = 0
		}
	}
	for i := 0; i < len(s); {
		state, action := parser.Table.Transition(pstate, s[i])
		if state == parser.Utf8State {
			cluster, width := units.at(i)
			i += len(cluster)
			r, size := utf8.DecodeRuneInString(cluster)
			switch {
			// nbsp is a non-breaking space; a space with marks after it is a
			// character
			case r != utf8.RuneError && unicode.IsSpace(r) && r != nbsp && size == len(cluster):
				addWord()
				space.WriteRune(r)
				spaceWidth += width
				wordStart = true
			case strings.ContainsAny(cluster, breakpoints):
				addBreakpoint(cluster, width)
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
					if isBreakpoint(r, breakpoints, wordStart) {
						addBreakpoint(cluster, width)
					} else {
						addCluster(cluster, width)
					}
					i += len(cluster)
					pstate = parser.GroundState
					continue
				}
			}
			switch {
			case r == '\n':
				flushSpace()
				addWord()
				buf.newline()
				curWidth = 0
				space.Reset()
				spaceWidth = 0
				wordStart = true
			case unicode.IsSpace(r):
				addWord()
				space.WriteRune(r)
				spaceWidth++
				wordStart = true
			case isBreakpoint(r, breakpoints, wordStart):
				addBreakpoint(s[i:i+1], 1)
			default:
				addCluster(s[i:i+1], 1)
			}
		default:
			word.WriteByte(s[i])
		}
		if pstate != parser.Utf8State {
			pstate = state
		}
		i++
	}
	flushSpace()
	addWord()
	return ttyUnstrandPads(buf.String())
}

// isBreakpoint reports whether a line can break after r. A hyphen before the
// first letter or digit of a word is part of it.
func isBreakpoint(r rune, breakpoints string, wordStart bool) bool {
	if r == '-' {
		return !wordStart
	}
	return runeContainsAny(r, breakpoints)
}

// startsAlphanumeric reports whether the cluster c starts with a letter or a
// digit.
func startsAlphanumeric(c string) bool {
	r, _ := utf8.DecodeRuneInString(c)
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

func runeContainsAny(r rune, s string) bool {
	for _, c := range s {
		if c == r {
			return true
		}
	}
	return false
}
