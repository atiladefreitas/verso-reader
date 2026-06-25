package reader

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// settings holds the reader's typographic preferences. They are global (not
// per-book) and persisted alongside reading progress.
//
// A terminal application cannot change the real glyph size, line height or
// letter spacing — those belong to the terminal emulator — so each setting is
// applied as the closest faithful text-layout equivalent:
//
//   - FontSize      → the reading measure (characters per line). A larger size
//     reflows to fewer columns, exactly as bumping the font in an e-reader does.
//   - LineHeight    → blank lines inserted between wrapped lines.
//   - LetterSpacing → spacing rendered between letters within each word.
type settings struct {
	FontSize      int `json:"font_size"`      // index into fontMeasures
	LineHeight    int `json:"line_height"`    // index into lineLabels (extra blank lines per line)
	LetterSpacing int `json:"letter_spacing"` // index into letterLabels (spacer cells between letters)
}

var (
	fontMeasures = []int{92, 76, 60, 46}            // columns per line, widest → narrowest
	fontLabels   = []string{"Small", "Medium", "Large", "X-Large"}
	lineLabels   = []string{"1.0×", "2.0×", "3.0×"} // 0, 1, 2 blank lines between text lines
	letterLabels = []string{"None", "Wide", "Wider"}
)

func defaultSettings() settings {
	return settings{FontSize: 1, LineHeight: 0, LetterSpacing: 0}
}

func clampIndex(i, n int) int {
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}

func (s settings) measure() int  { return fontMeasures[clampIndex(s.FontSize, len(fontMeasures))] }
func (s settings) lineGap() int  { return clampIndex(s.LineHeight, len(lineLabels)) }
func (s settings) letterGap() int { return clampIndex(s.LetterSpacing, len(letterLabels)) }

// spacer is a private-use rune used as an internal letter-spacing placeholder.
// It has a display width of 1 and is not Unicode whitespace, so the word
// wrapper treats letter-spaced words as single unbreakable units. It is swapped
// for a real space only at render time (see despace).
const spacer = ''

func despace(s string) string { return strings.ReplaceAll(s, string(spacer), " ") }

// spaceLetters inserts n spacer cells between every letter of every word while
// keeping each word an unbreakable unit for wrapping.
func spaceLetters(text string, n int) string {
	if n <= 0 {
		return text
	}
	sep := strings.Repeat(string(spacer), n)
	words := strings.Fields(text)
	for i, w := range words {
		rs := []rune(w)
		if len(rs) < 2 {
			continue
		}
		var b strings.Builder
		for j, r := range rs {
			if j > 0 {
				b.WriteString(sep)
			}
			b.WriteRune(r)
		}
		words[i] = b.String()
	}
	return strings.Join(words, " ")
}

// wrapText is a greedy, display-width-aware word wrapper. It replaces reflow's
// wordwrap so the letter-spacing placeholder is measured (width 1) but never
// treated as a break point.
func wrapText(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	var lines []string
	var cur strings.Builder
	curw := 0
	flush := func() {
		lines = append(lines, cur.String())
		cur.Reset()
		curw = 0
	}
	place := func(word string, ww int) {
		if ww <= width {
			cur.WriteString(word)
			curw = ww
			return
		}
		// Word wider than the whole line: hard-break it.
		for _, chunk := range chunkByWidth(word, width) {
			if curw > 0 {
				flush()
			}
			cur.WriteString(chunk)
			curw = runewidth.StringWidth(chunk)
			flush()
		}
	}
	for _, word := range strings.Fields(text) {
		ww := runewidth.StringWidth(word)
		switch {
		case curw == 0:
			place(word, ww)
		case curw+1+ww <= width:
			cur.WriteByte(' ')
			cur.WriteString(word)
			curw += 1 + ww
		default:
			flush()
			place(word, ww)
		}
	}
	if cur.Len() > 0 || curw > 0 {
		flush()
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

func chunkByWidth(s string, width int) []string {
	var out []string
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if w+rw > width && w > 0 {
			out = append(out, b.String())
			b.Reset()
			w = 0
		}
		b.WriteRune(r)
		w += rw
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}
