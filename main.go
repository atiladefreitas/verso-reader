// Verso — a minimal, text-first EPUB reader for the terminal.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/atiladefreitas/verso/internal/reader"
)

const usage = `verso — a minimal terminal ebook reader

usage:
  verso            resume your last book, or browse for one
  verso <book.epub>

keys (reading):
  → l space f n   next page
  ← h b p         previous page
  ↓ j             next chapter
  ↑ k             previous chapter
  g / G           start / end of chapter
  t               table of contents
  s               settings (font size, line height, letter spacing)
  z               zen mode (focus one line; enter advances)
  o               open another book (file browser)
  q / esc         quit (position is saved)
`

func main() {
	var startPath string
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-h", "--help":
			fmt.Fprint(os.Stderr, usage)
			os.Exit(0)
		case "--imgtest": // diagnostic: show a book's first image without the TUI
			if len(os.Args) < 3 {
				fmt.Fprintln(os.Stderr, "usage: verso --imgtest <book.epub>")
				os.Exit(2)
			}
			if err := reader.ImageTest(os.Args[2]); err != nil {
				fmt.Fprintf(os.Stderr, "verso: %v\n", err)
				os.Exit(1)
			}
			os.Exit(0)
		default:
			startPath = os.Args[1]
		}
	}

	p := tea.NewProgram(reader.NewApp(startPath), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "verso: %v\n", err)
		os.Exit(1)
	}
}
