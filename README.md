# Verso

A minimal, text-first EPUB reader for the terminal — built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss).

Verso gets out of the way: centered, comfortably-wide text in your terminal's
own colors, with a single faint status line showing the chapter and page.
Nothing else on screen.

```
                    It was the best of times, it was the
                    worst of times, it was the age of
                    wisdom, it was the age of foolishness…


 A Tale of Two Cities — Book the First            ch 1/45 · p 3/12
```

## Install

### Arch Linux (AUR)

The package is **`verso-reader`** (the name `verso` was already taken on the
AUR); the installed command is still `verso`.

```sh
yay -S verso-reader          # or: paru -S verso-reader
```

Or build the package straight from this repo:

```sh
makepkg -si
```

### From source

Requires Go 1.22+ (`sudo pacman -S go` on Arch).

```sh
cd verso
go mod tidy     # fetches Bubble Tea, Lip Gloss, Bubbles, reflow, x/net (needs internet once)

go run .                    # resume your last book, or browse for one
go run . path/to/book.epub  # open a specific book
```

Build a standalone binary:

```sh
go build -o verso .
./verso                 # resume / browse
./verso path/book.epub  # open directly
```

Run with **no argument** and Verso resumes the last book you were reading. If
you've never opened one, it drops you into a small file browser (filtered to
`.epub`). Press `o` while reading to open the browser again.

## Keys

| Key | Action |
| --- | --- |
| `→` `l` `space` `f` `n` | next page |
| `←` `h` `b` `p` | previous page |
| `↓` `j` | next chapter |
| `↑` `k` | previous chapter |
| `g` / `G` | start / end of chapter |
| `t` / `tab` | table of contents |
| `s` | settings (font size, line height, letter spacing) |
| `z` | zen mode — focus one line, dim the rest |
| `o` | open another book (file browser) |
| `q` / `esc` | quit (reading position is saved) |

In **zen mode** a single line is highlighted while the rest of the page is
dimmed, for distraction-free, line-by-line reading. `enter` (or `space`/`j`)
moves to the next line, `k` to the previous — rolling over page and chapter
boundaries automatically. `z` or `esc` exits.

In settings: `j`/`k` choose a row, `h`/`l` (or `←`/`→`) change the value,
`esc` closes. Changes apply live and are saved globally.

### A note on the typographic settings

A terminal app can't resize glyphs, set a real line height, or apply CSS
letter-spacing — those belong to your terminal emulator. Verso therefore maps
each control to the closest faithful *text-layout* equivalent, the same way an
e-reader reflows text:

- **Font size** → the reading **measure** (characters per line). A larger size
  reflows to fewer columns, just like bumping the font in Kindle.
- **Line height** → blank lines inserted between wrapped lines (1× / 2× / 3×).
- **Letter spacing** → spacing rendered between letters within each word.

Settings are stored globally in `progress.json` and apply to every book.

In the file browser: `↑`/`↓` move, `enter` opens a file or enters a folder,
`←`/`→` (or `h`/`l`) go up/into directories, `q` quits.

Your position is remembered per book in
`$XDG_CONFIG_HOME/verso/progress.json`, so reopening resumes where you left off.

## How it works

- `internal/epub` — a dependency-light EPUB parser: it reads the ZIP container,
  follows `META-INF/container.xml` → the OPF package → the spine, and renders
  each XHTML document to plain-text paragraphs. Chapter titles come from the
  NCX table of contents, falling back to the first heading.
- `internal/reader` — the Bubble Tea UI: it word-wraps paragraphs to a
  comfortable column width, paginates to the terminal height, and centers the
  block. Resizing re-flows automatically.

## Name

This project is **Verso** — the typographic term for a left-hand page. Other
names considered: Folio, Glyph, Lumen, Marginalia.
