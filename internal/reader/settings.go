package reader

import (
	"strings"

	"github.com/mattn/go-runewidth"
)

// settings holds the reader's global preferences (not per-book), persisted
// alongside reading progress.
//
// Typographic knobs like font size, line height and letter spacing belong to
// the terminal emulator, not to the application, so Verso does not try to fake
// them. The one thing the reader genuinely controls is how much text it shows
// at once, which the View setting selects:
//
//   - Page      → fill the screen with as many lines as fit (the classic view).
//   - Paragraph → show a single paragraph at a time, advancing one per step.
type settings struct {
	View int `json:"view"` // index into viewLabels
}

const (
	viewPage = iota
	viewParagraph
)

var viewLabels = []string{"Page", "Paragraph"}

func defaultSettings() settings {
	return settings{View: viewPage}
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

func (s settings) view() int { return clampIndex(s.View, len(viewLabels)) }

// wrapText is a greedy, display-width-aware word wrapper.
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
