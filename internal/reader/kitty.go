// Kitty graphics protocol support: displays the book's images inside the
// terminal using Unicode placeholders (the U=1 variant of the protocol).
//
// The image bytes are transmitted to the terminal once, tied to an image id,
// together with a "virtual placement" sized in cells. The image is then shown
// by printing ordinary text: lines of U+10EEEE placeholder cells whose
// foreground color encodes the image id and whose combining diacritics encode
// the cell's row/column within the image. Because the placeholders are plain
// text cells, they flow through Bubble Tea's renderer, lipgloss centering and
// line diffing like any other content — the terminal composites the image
// wherever those cells end up on screen.
package reader

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif" // decode support for the common EPUB image formats
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"strings"

	"github.com/atiladefreitas/verso/internal/epub"
)

// kittyGraphicsSupported reports whether the terminal is known to implement
// the kitty graphics protocol with Unicode placeholders. VERSO_IMAGES=1/0
// overrides the detection either way.
func kittyGraphicsSupported() bool {
	switch os.Getenv("VERSO_IMAGES") {
	case "0", "off", "no":
		return false
	case "1", "on", "yes":
		return true
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" {
		return true
	}
	term := os.Getenv("TERM")
	return strings.Contains(term, "kitty") || strings.Contains(term, "ghostty")
}

// imageRenderer manages one book's images inside the terminal.
type imageRenderer struct {
	book    *epub.Book
	out     io.Writer
	enabled bool
	quiet   byte // the protocol's q key: '2' silences all responses

	cellW, cellH int // pixel size of one terminal cell
	states       map[int]*imageState
	nextID       uint32
}

type imageState struct {
	id          uint32
	pxW, pxH    int // intrinsic pixel size
	cols, rows  int // size of the current virtual placement, in cells
	transmitted bool
	failed      bool // undecodable (e.g. SVG); fall back to text permanently
}

func newImageRenderer(book *epub.Book) *imageRenderer {
	r := &imageRenderer{
		book:    book,
		out:     os.Stdout,
		enabled: kittyGraphicsSupported(),
		quiet:   '2',
		states:  map[int]*imageState{},
		nextID:  1,
	}
	r.refreshCellSize()
	return r
}

// refreshCellSize re-reads the terminal's cell pixel size (it changes when
// the font size does). Called on every resize.
func (r *imageRenderer) refreshCellSize() {
	r.cellW, r.cellH = terminalCellSize()
	if r.cellW < 1 || r.cellH < 1 {
		r.cellW, r.cellH = 8, 16 // terminal didn't report pixels; assume 1:2 cells
	}
}

// lines returns the terminal lines that display image idx, fitted within
// maxCols × maxRows cells: placeholder rows when the terminal supports the
// protocol, or a dim "[image: …]" note otherwise. Transmission to the
// terminal happens lazily on first use (and again after a resize, since a
// virtual placement's cell grid is fixed at transmission time).
func (r *imageRenderer) lines(idx, maxCols, maxRows int) []string {
	if !r.enabled || idx < 0 || idx >= len(r.book.Images) {
		return r.fallback(idx, maxCols)
	}
	st := r.states[idx]
	if st == nil {
		st = &imageState{}
		r.states[idx] = st
	}
	if st.failed {
		return r.fallback(idx, maxCols)
	}

	var data []byte // PNG bytes; read at most once per call
	if st.pxW == 0 {
		var err error
		if data, err = r.pngData(idx); err != nil {
			st.failed = true
			return r.fallback(idx, maxCols)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 {
			st.failed = true
			return r.fallback(idx, maxCols)
		}
		st.pxW, st.pxH = cfg.Width, cfg.Height
	}

	cols, rows := fitCells(st.pxW, st.pxH, r.cellW, r.cellH, maxCols, maxRows)
	if !st.transmitted || cols != st.cols || rows != st.rows {
		if data == nil {
			var err error
			if data, err = r.pngData(idx); err != nil {
				st.failed = true
				return r.fallback(idx, maxCols)
			}
		}
		if st.transmitted {
			fmt.Fprintf(r.out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", st.id)
		} else {
			st.id = r.nextID
			r.nextID++
		}
		r.transmit(st.id, cols, rows, data)
		st.cols, st.rows = cols, rows
		st.transmitted = true
	}
	return placeholderLines(st.id, st.cols, st.rows)
}

// pngData returns the image as PNG bytes, converting from other formats when
// necessary (the protocol's file format is PNG only).
func (r *imageRenderer) pngData(idx int) ([]byte, error) {
	raw, err := r.book.ReadImage(idx)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(raw, []byte("\x89PNG\r\n\x1a\n")) {
		return raw, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (r *imageRenderer) fallback(idx, maxCols int) []string {
	label := "[image]"
	if idx >= 0 && idx < len(r.book.Images) {
		if alt := r.book.Images[idx].Alt; alt != "" {
			label = "[image: " + alt + "]"
		}
	}
	out := wrapText(label, maxCols)
	for i, ln := range out {
		out[i] = statusStyle.Render(ln)
	}
	return out
}

// deleteAll asks the terminal to drop every image this renderer transmitted
// (freeing the terminal's image memory). Called when the book is closed.
func (r *imageRenderer) deleteAll() {
	if !r.enabled {
		return
	}
	var b strings.Builder
	for _, st := range r.states {
		if st.transmitted {
			fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", st.id)
			st.transmitted = false
			st.cols, st.rows = 0, 0
		}
	}
	if b.Len() > 0 {
		io.WriteString(r.out, b.String())
	}
}

// fitCells sizes an image in cells: at most its native pixel size (small
// images aren't upscaled), shrunk to fit the given bounds preserving aspect.
func fitCells(pxW, pxH, cellW, cellH, maxCols, maxRows int) (cols, rows int) {
	if maxCols < 1 {
		maxCols = 1
	}
	if maxRows < 1 {
		maxRows = 1
	}
	// The row/column diacritics can only address this many cells.
	if maxCols > len(rowColDiacritics) {
		maxCols = len(rowColDiacritics)
	}
	if maxRows > len(rowColDiacritics) {
		maxRows = len(rowColDiacritics)
	}
	cols = (pxW + cellW - 1) / cellW
	if cols > maxCols {
		cols = maxCols
	}
	if cols < 1 {
		cols = 1
	}
	rows = int(float64(pxH)*(float64(cols*cellW)/float64(pxW))/float64(cellH) + 0.5)
	if rows < 1 {
		rows = 1
	}
	if rows > maxRows {
		rows = maxRows
		cols = int(float64(pxW)*(float64(rows*cellH)/float64(pxH))/float64(cellW) + 0.5)
		if cols < 1 {
			cols = 1
		}
		if cols > maxCols {
			cols = maxCols
		}
	}
	return cols, rows
}

// transmit uploads PNG data under the given image id and creates a virtual
// (U=1) placement of cols × rows cells for the placeholders to reference.
// q=2 keeps the terminal from writing responses into Bubble Tea's input.
//
// Locally the data travels as a temporary file the terminal reads and deletes
// itself (t=t): the escape code is then ~100 bytes, instead of megabytes of
// base64 streamed through the tty, where Bubble Tea's concurrent frame writes
// could interleave with (and corrupt) the chunked escapes.
func (r *imageRenderer) transmit(id uint32, cols, rows int, pngBytes []byte) {
	if os.Getenv("SSH_TTY") == "" && os.Getenv("SSH_CONNECTION") == "" {
		if f, err := os.CreateTemp("", "verso-img-*.png"); err == nil {
			_, werr := f.Write(pngBytes)
			f.Close()
			if werr == nil {
				fmt.Fprintf(r.out, "\x1b_Ga=T,U=1,q=%c,f=100,t=t,i=%d,c=%d,r=%d;%s\x1b\\",
					r.quiet, id, cols, rows,
					base64.StdEncoding.EncodeToString([]byte(f.Name())))
				return
			}
			os.Remove(f.Name())
		}
	}
	// Remote session (or temp file unavailable): stream the bytes directly.
	const chunkSize = 4096 // max escape payload the protocol allows
	payload := base64.StdEncoding.EncodeToString(pngBytes)
	var b strings.Builder
	first := true
	for len(payload) > 0 {
		n := chunkSize
		if n > len(payload) {
			n = len(payload)
		}
		chunk := payload[:n]
		payload = payload[n:]
		more := 0
		if len(payload) > 0 {
			more = 1
		}
		if first {
			fmt.Fprintf(&b, "\x1b_Ga=T,U=1,q=%c,f=100,t=d,i=%d,c=%d,r=%d,m=%d;%s\x1b\\",
				r.quiet, id, cols, rows, more, chunk)
			first = false
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
		}
	}
	// One write for the whole transmission, minimising the window in which
	// the renderer's own output could interleave with the escapes.
	io.WriteString(r.out, b.String())
}

// placeholderLines builds the rows of placeholder cells for one placement.
// Each cell is U+10EEEE plus two combining diacritics giving its row and
// column; the foreground color carries the image id (38;2;R;G;B ≡ 24 bits).
func placeholderLines(id uint32, cols, rows int) []string {
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", (id>>16)&0xff, (id>>8)&0xff, id&0xff)
	lines := make([]string, rows)
	for y := 0; y < rows; y++ {
		var b strings.Builder
		b.WriteString(fg)
		for x := 0; x < cols; x++ {
			b.WriteRune('\U0010EEEE')
			b.WriteRune(rowColDiacritics[y])
			b.WriteRune(rowColDiacritics[x])
		}
		b.WriteString("\x1b[39m")
		lines[y] = b.String()
	}
	return lines
}

// ImageTest is a diagnostic mode (verso --imgtest book.epub): it displays the
// book's first image straight on the terminal, outside the TUI, using exactly
// the same protocol path as the reader. With q=1 the terminal stays silent on
// success but echoes an APC error response if it rejects the transmission.
func ImageTest(bookPath string) error {
	book, err := epub.Open(bookPath)
	if err != nil {
		return err
	}
	defer book.Close()

	fmt.Printf("TERM=%q KITTY_WINDOW_ID=%q TMUX=%q\n",
		os.Getenv("TERM"), os.Getenv("KITTY_WINDOW_ID"), os.Getenv("TMUX"))
	fmt.Printf("graphics support detected: %v · images in book: %d\n",
		kittyGraphicsSupported(), len(book.Images))
	if len(book.Images) == 0 {
		return nil
	}

	r := newImageRenderer(book)
	r.enabled = true // force, so the test also works on undetected terminals
	r.quiet = '1'    // report protocol errors (they appear as ESC_G…ESC\ input)
	fmt.Printf("cell size: %dx%d px · image: %s\n\n", r.cellW, r.cellH, book.Images[0].Path)

	for _, ln := range r.lines(0, 60, 24) {
		fmt.Println(ln)
	}
	fmt.Println("\nIf you can read this but see no picture above, the terminal")
	fmt.Println("did not accept the image (any \x1b_G…-looking junk echoed on")
	fmt.Println("the prompt is the terminal's error response).")
	return nil
}

// rowColDiacritics is the protocol's ordered list of combining characters
// used to encode a placeholder cell's row/column number. Taken verbatim from
// kitty's gen/rowcolumn-diacritics.txt.
var rowColDiacritics = [...]rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F, 0x0346, 0x034A,
	0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357, 0x035B, 0x0363, 0x0364, 0x0365,
	0x0366, 0x0367, 0x0368, 0x0369, 0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F,
	0x0483, 0x0484, 0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
	0x0598, 0x0599, 0x059C, 0x059D, 0x059E, 0x059F, 0x05A0, 0x05A1, 0x05A8, 0x05A9,
	0x05AB, 0x05AC, 0x05AF, 0x05C4, 0x0610, 0x0611, 0x0612, 0x0613, 0x0614, 0x0615,
	0x0616, 0x0617, 0x0657, 0x0658, 0x0659, 0x065A, 0x065B, 0x065D, 0x065E, 0x06D6,
	0x06D7, 0x06D8, 0x06D9, 0x06DA, 0x06DB, 0x06DC, 0x06DF, 0x06E0, 0x06E1, 0x06E2,
	0x06E4, 0x06E7, 0x06E8, 0x06EB, 0x06EC, 0x0730, 0x0732, 0x0733, 0x0735, 0x0736,
	0x073A, 0x073D, 0x073F, 0x0740, 0x0741, 0x0743, 0x0745, 0x0747, 0x0749, 0x074A,
	0x07EB, 0x07EC, 0x07ED, 0x07EE, 0x07EF, 0x07F0, 0x07F1, 0x07F3, 0x0816, 0x0817,
	0x0818, 0x0819, 0x081B, 0x081C, 0x081D, 0x081E, 0x081F, 0x0820, 0x0821, 0x0822,
	0x0823, 0x0825, 0x0826, 0x0827, 0x0829, 0x082A, 0x082B, 0x082C, 0x082D, 0x0951,
	0x0953, 0x0954, 0x0F82, 0x0F83, 0x0F86, 0x0F87, 0x135D, 0x135E, 0x135F, 0x17DD,
	0x193A, 0x1A17, 0x1A75, 0x1A76, 0x1A77, 0x1A78, 0x1A79, 0x1A7A, 0x1A7B, 0x1A7C,
	0x1B6B, 0x1B6D, 0x1B6E, 0x1B6F, 0x1B70, 0x1B71, 0x1B72, 0x1B73, 0x1CD0, 0x1CD1,
	0x1CD2, 0x1CDA, 0x1CDB, 0x1CE0, 0x1DC0, 0x1DC1, 0x1DC3, 0x1DC4, 0x1DC5, 0x1DC6,
	0x1DC7, 0x1DC8, 0x1DC9, 0x1DCB, 0x1DCC, 0x1DD1, 0x1DD2, 0x1DD3, 0x1DD4, 0x1DD5,
	0x1DD6, 0x1DD7, 0x1DD8, 0x1DD9, 0x1DDA, 0x1DDB, 0x1DDC, 0x1DDD, 0x1DDE, 0x1DDF,
	0x1DE0, 0x1DE1, 0x1DE2, 0x1DE3, 0x1DE4, 0x1DE5, 0x1DE6, 0x1DFE, 0x20D0, 0x20D1,
	0x20D4, 0x20D5, 0x20D6, 0x20D7, 0x20DB, 0x20DC, 0x20E1, 0x20E7, 0x20E9, 0x20F0,
	0x2CEF, 0x2CF0, 0x2CF1, 0x2DE0, 0x2DE1, 0x2DE2, 0x2DE3, 0x2DE4, 0x2DE5, 0x2DE6,
	0x2DE7, 0x2DE8, 0x2DE9, 0x2DEA, 0x2DEB, 0x2DEC, 0x2DED, 0x2DEE, 0x2DEF, 0x2DF0,
	0x2DF1, 0x2DF2, 0x2DF3, 0x2DF4, 0x2DF5, 0x2DF6, 0x2DF7, 0x2DF8, 0x2DF9, 0x2DFA,
	0x2DFB, 0x2DFC, 0x2DFD, 0x2DFE, 0x2DFF, 0xA66F, 0xA67C, 0xA67D, 0xA6F0, 0xA6F1,
	0xA8E0, 0xA8E1, 0xA8E2, 0xA8E3, 0xA8E4, 0xA8E5, 0xA8E6, 0xA8E7, 0xA8E8, 0xA8E9,
	0xA8EA, 0xA8EB, 0xA8EC, 0xA8ED, 0xA8EE, 0xA8EF, 0xA8F0, 0xA8F1, 0xAAB0, 0xAAB2,
	0xAAB3, 0xAAB7, 0xAAB8, 0xAABE, 0xAABF, 0xAAC1, 0xFE20, 0xFE21, 0xFE22, 0xFE23,
	0xFE24, 0xFE25, 0xFE26, 0x10A0F, 0x10A38, 0x1D185, 0x1D186, 0x1D187, 0x1D188, 0x1D189,
	0x1D1AA, 0x1D1AB, 0x1D1AC, 0x1D1AD, 0x1D242, 0x1D243, 0x1D244,
}
