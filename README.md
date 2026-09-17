# Verso

A minimal, text-first EPUB reader for the terminal — built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss).

Verso gets out of the way: centered, comfortably-wide text in your terminal's
own colors, with a single faint status line showing the chapter and page.
Nothing else on screen. Read a full page at a time, or switch to **paragraph
view** to take in one paragraph at a time.

![Verso](doc/verso.png)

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
| `s` | settings (view: page or paragraph) |
| `z` | zen mode — focus one line, dim the rest |
| `o` | open another book (file browser) |
| `q` / `esc` | quit (reading position is saved) |

In **zen mode** a single line is highlighted while the rest of the page is
dimmed, for distraction-free, line-by-line reading. `enter` (or `space`/`j`)
moves to the next line, `k` to the previous — rolling over page and chapter
boundaries automatically. `z` or `esc` exits.

In settings: `j`/`k` choose a row, `h`/`l` (or `←`/`→`) change the value,
`esc` closes. Changes apply live and are saved globally.

### View: page or paragraph

A terminal app can't resize glyphs, set a real line height, or apply CSS
letter-spacing — those belong to your terminal emulator, so Verso doesn't try
to fake them. The one thing it genuinely controls is how much text you see at
once:

- **Page** → fill the screen with as many lines as fit, paged like a book
  (the default).
- **Paragraph** → show a single paragraph at a time; each step moves to the
  next paragraph, for a calmer, focused read.

The setting is stored globally in `progress.json` and applies to every book.

In the file browser: `↑`/`↓` move, `enter` opens a file or enters a folder,
`←`/`→` (or `h`/`l`) go up/into directories, `q` quits.

Your position is remembered per book in
`$XDG_CONFIG_HOME/verso/progress.json`, so reopening resumes where you left off.

## Images

In terminals that implement the [kitty graphics
protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/) with Unicode
placeholders — kitty itself and Ghostty are detected automatically — the
book's images (covers, illustrations, diagrams) are shown inline at their
place in the text, scaled to the reading column and never wider than their
native size. PNG, JPEG and GIF work; anything else (e.g. SVG) falls back to a
faint `[image: …]` note, as does any terminal without the protocol.

Set `VERSO_IMAGES=1` to force images on for an undetected terminal, or
`VERSO_IMAGES=0` to always read text-only.

## How it works

- `internal/epub` — a dependency-light EPUB parser: it reads the ZIP container,
  follows `META-INF/container.xml` → the OPF package → the spine, and renders
  each XHTML document to plain-text paragraphs. Images referenced from the
  text become marker paragraphs pointing into the book's image list.
  Chapter titles come from the NCX table of contents, falling back to the
  first heading.
- `internal/reader` — the Bubble Tea UI: it word-wraps paragraphs to a
  comfortable column width, then either paginates to the terminal height
  (**page** view) or shows one paragraph at a time (**paragraph** view), and
  centers the block. Resizing re-flows automatically.
- Images ride the kitty graphics protocol's *Unicode placeholder* mode: the
  PNG data is transmitted to the terminal once per image, and the picture is
  then anchored to ordinary text cells (`U+10EEEE` + row/column diacritics),
  so it flows through wrapping, centering and repaints like any other text.

## Name

This project is **Verso** — the typographic term for a left-hand page. Other
names considered: Folio, Glyph, Lumen, Marginalia.
