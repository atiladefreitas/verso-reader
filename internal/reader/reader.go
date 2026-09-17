// Package reader implements the Verso reading UI on top of Bubble Tea.
package reader

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/reflow/truncate"

	"github.com/atiladefreitas/verso/internal/epub"
)

const (
	minColumns = 24
	// defaultMeasure is the reading measure (columns per line). Glyph size is
	// the terminal's business; Verso just keeps lines a comfortable width.
	defaultMeasure = 76
)

type model struct {
	book     *epub.Book
	bookPath string
	store    *progressStore
	set      settings
	img      *imageRenderer

	width, height int
	chapter       int
	page          int
	pages         [][]string // current chapter, split into pages of wrapped lines

	showTOC bool
	tocTop  int // first visible TOC row (for scrolling)
	tocCur  int // highlighted TOC row

	showSettings bool
	settingsRow  int // 0=view (only row for now)

	zen     bool
	zenLine int // index (within the current page) of the focused line

	ready bool
}

// New builds the reader program model for an opened book.
func New(book *epub.Book, bookPath string) *model {
	store := loadProgress()
	m := &model{
		book:     book,
		bookPath: bookPath,
		store:    store,
		set:      store.settings(),
		img:      newImageRenderer(book),
		tocCur:   0,
	}
	if pos, ok := m.store.get(bookPath); ok {
		if pos.Chapter >= 0 && pos.Chapter < len(book.Chapters) {
			m.chapter = pos.Chapter
			m.page = pos.Page // clamped after first layout
		}
	}
	return m
}

func (m *model) Init() tea.Cmd { return nil }

// --- layout ---------------------------------------------------------------

func (m *model) contentWidth() int {
	w := defaultMeasure
	if max := m.width - 8; w > max {
		w = max // never wider than the terminal allows (with breathing room)
	}
	if w < minColumns {
		w = minColumns
	}
	return w
}

func (m *model) pageHeight() int {
	h := m.height - 4 // top/bottom margin + status line
	if h < 1 {
		h = 1
	}
	return h
}

// relayout re-wraps the current chapter for the current terminal size and
// clamps the page index into range.
func (m *model) relayout() {
	if m.chapter < 0 || m.chapter >= len(m.book.Chapters) {
		m.pages = [][]string{{""}}
		m.page = 0
		return
	}
	paras := m.book.Chapters[m.chapter].Paragraphs
	width := m.contentWidth()
	if m.set.view() == viewParagraph {
		// One paragraph per "page": each non-empty paragraph becomes its own
		// page, so all the page navigation works unchanged and a step moves
		// exactly one paragraph.
		m.pages = nil
		for _, p := range paras {
			var lines []string
			if idx, ok := epub.ParseImageMarker(p); ok {
				lines = m.img.lines(idx, width, m.pageHeight())
			} else {
				if strings.TrimSpace(p) == "" {
					continue
				}
				lines = wrapText(p, width)
			}
			// Almost every paragraph is one page; only split the rare
			// paragraph too tall for the screen so it can't be clipped.
			if len(lines) > m.pageHeight() {
				m.pages = append(m.pages, chunk(lines, m.pageHeight())...)
			} else {
				m.pages = append(m.pages, lines)
			}
		}
	} else {
		lines := m.layoutParagraphs(paras, width)
		m.pages = chunk(lines, m.pageHeight())
	}
	if len(m.pages) == 0 {
		m.pages = [][]string{{""}}
	}
	if m.page >= len(m.pages) {
		m.page = len(m.pages) - 1
	}
	if m.page < 0 {
		m.page = 0
	}
	if m.zenLine >= len(m.pages[m.page]) {
		m.zenLine = firstNonBlank(m.pages[m.page])
	}
}

// layoutParagraphs turns the chapter's paragraphs into display lines: text is
// word-wrapped, image markers expand to the image's placeholder rows (or a
// textual fallback when the terminal can't show images).
func (m *model) layoutParagraphs(paras []string, width int) []string {
	var lines []string
	for i, p := range paras {
		if idx, ok := epub.ParseImageMarker(p); ok {
			lines = append(lines, m.img.lines(idx, width, m.pageHeight())...)
		} else {
			lines = append(lines, wrapText(p, width)...)
		}
		if i < len(paras)-1 {
			lines = append(lines, "") // blank line between paragraphs
		}
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

func chunk(lines []string, size int) [][]string {
	if size < 1 {
		size = 1
	}
	var out [][]string
	for i := 0; i < len(lines); i += size {
		end := i + size
		if end > len(lines) {
			end = len(lines)
		}
		out = append(out, lines[i:end])
	}
	return out
}

// --- navigation -----------------------------------------------------------

func (m *model) nextPage() {
	if m.page < len(m.pages)-1 {
		m.page++
		return
	}
	if m.chapter < len(m.book.Chapters)-1 {
		m.chapter++
		m.page = 0
		m.relayout()
	}
}

func (m *model) prevPage() {
	if m.page > 0 {
		m.page--
		return
	}
	if m.chapter > 0 {
		m.chapter--
		m.relayout()
		m.page = len(m.pages) - 1
	}
}

func (m *model) nextChapter() {
	if m.chapter < len(m.book.Chapters)-1 {
		m.chapter++
		m.page = 0
		m.relayout()
	}
}

func (m *model) prevChapter() {
	if m.chapter > 0 {
		m.chapter--
		m.page = 0
		m.relayout()
	}
}

func (m *model) jumpTo(chapter int) {
	if chapter >= 0 && chapter < len(m.book.Chapters) {
		m.chapter = chapter
		m.page = 0
		m.relayout()
	}
}

func (m *model) persist() {
	m.store.save(m.bookPath, position{Chapter: m.chapter, Page: m.page})
}

// close saves progress and releases the images held by the terminal. Called
// on every path that leaves this reader (quit or opening another book).
func (m *model) close() {
	m.persist()
	m.img.deleteAll()
}

// --- update ---------------------------------------------------------------

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ready = true
		m.img.refreshCellSize() // cell pixel size changes with the font size
		m.relayout()
		return m, nil

	case tea.KeyMsg:
		switch {
		case m.showSettings:
			return m.updateSettings(msg)
		case m.showTOC:
			return m.updateTOC(msg)
		case m.zen:
			return m.updateZen(msg)
		default:
			return m.updateReading(msg)
		}
	}
	return m, nil
}

func (m *model) updateReading(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c", "esc":
		m.close()
		return m, tea.Quit
	case "right", "l", " ", "pgdown", "f", "n":
		m.nextPage()
	case "left", "h", "pgup", "b", "p":
		m.prevPage()
	case "down", "j", "J":
		m.nextChapter()
	case "up", "k", "K":
		m.prevChapter()
	case "g", "home":
		m.page = 0
	case "G", "end":
		m.page = len(m.pages) - 1
	case "t", "tab":
		m.showTOC = true
		m.tocCur = m.chapter
		m.syncTOCScroll()
	case "s":
		m.showSettings = true
		m.settingsRow = 0
	case "z":
		m.zen = true
		m.zenLine = firstNonBlank(m.currentPageLines())
	case "o":
		m.close()
		return m, OpenPicker // back to the library / file picker
	}
	m.persist()
	return m, nil
}

// updateZen handles keys while in zen (single-line focus) mode.
func (m *model) updateZen(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		m.close()
		return m, tea.Quit
	case "z", "esc":
		m.zen = false
	case "enter", " ", "down", "j", "right", "l", "n":
		m.zenStep(1)
	case "up", "k", "left", "h", "p":
		m.zenStep(-1)
	case "t":
		m.zen = false
		m.showTOC = true
		m.tocCur = m.chapter
		m.syncTOCScroll()
	}
	m.persist()
	return m, nil
}

// zenStep moves the focused line by dir (±1), skipping blank lines and rolling
// over to the neighbouring page (or chapter) at the edges.
func (m *model) zenStep(dir int) {
	lines := m.currentPageLines()
	i := m.zenLine + dir
	for i >= 0 && i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i += dir
	}
	switch {
	case i < 0:
		page, chap := m.page, m.chapter
		m.prevPage()
		if m.page != page || m.chapter != chap {
			m.zenLine = lastNonBlank(m.currentPageLines())
		}
	case i >= len(lines):
		page, chap := m.page, m.chapter
		m.nextPage()
		if m.page != page || m.chapter != chap {
			m.zenLine = firstNonBlank(m.currentPageLines())
		}
	default:
		m.zenLine = i
	}
}

func (m *model) currentPageLines() []string {
	if m.page >= 0 && m.page < len(m.pages) {
		return m.pages[m.page]
	}
	return nil
}

func firstNonBlank(lines []string) int {
	for i, l := range lines {
		if strings.TrimSpace(l) != "" {
			return i
		}
	}
	return 0
}

func lastNonBlank(lines []string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return i
		}
	}
	return 0
}

func (m *model) updateSettings(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		m.close()
		return m, tea.Quit
	case "esc", "s":
		m.showSettings = false
	case "up", "k":
		if m.settingsRow > 0 {
			m.settingsRow--
		}
	case "down", "j", "tab":
		if m.settingsRow < len(settingsRows)-1 {
			m.settingsRow++
		}
	case "left", "h", "-", "_":
		m.adjust(-1)
	case "right", "l", "+", "=", " ", "enter":
		m.adjust(1)
	}
	return m, nil
}

// adjust changes the value of the currently selected setting and re-flows the
// page immediately so the change is visible behind the dialog.
func (m *model) adjust(d int) {
	switch m.settingsRow {
	case 0:
		old := m.set.View
		m.set.View = clampIndex(m.set.View+d, len(viewLabels))
		if m.set.View != old {
			// Page and paragraph indices aren't interchangeable, so restart
			// the current chapter rather than land on an unrelated spot.
			m.page = 0
		}
	}
	m.relayout()
	m.store.setSettings(m.set)
}

func (m *model) updateTOC(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		m.close()
		return m, tea.Quit
	case "esc", "t", "tab":
		m.showTOC = false
	case "down", "j":
		if m.tocCur < len(m.book.Chapters)-1 {
			m.tocCur++
			m.syncTOCScroll()
		}
	case "up", "k":
		if m.tocCur > 0 {
			m.tocCur--
			m.syncTOCScroll()
		}
	case "enter", "l", "right", " ":
		m.jumpTo(m.tocCur)
		m.showTOC = false
		m.persist()
	}
	return m, nil
}

func (m *model) tocRows() int {
	r := m.height - 4
	if r < 1 {
		r = 1
	}
	return r
}

func (m *model) syncTOCScroll() {
	rows := m.tocRows()
	if m.tocCur < m.tocTop {
		m.tocTop = m.tocCur
	}
	if m.tocCur >= m.tocTop+rows {
		m.tocTop = m.tocCur - rows + 1
	}
	if m.tocTop < 0 {
		m.tocTop = 0
	}
}

// --- view -----------------------------------------------------------------

var (
	statusStyle = lipgloss.NewStyle().Faint(true)
	titleStyle  = lipgloss.NewStyle().Italic(true)
	tocCurStyle = lipgloss.NewStyle().Reverse(true)
	tocDimStyle = lipgloss.NewStyle().Faint(true)
	dialogStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			Padding(1, 3)
	setRowStyle   = lipgloss.NewStyle().Reverse(true)
	zenFocusStyle = lipgloss.NewStyle().Bold(true)
	zenDimStyle   = lipgloss.NewStyle().Faint(true)
)

// settingsRows lists the rows shown in the settings dialog, top to bottom.
var settingsRows = []string{"View"}

func (m *model) View() string {
	if !m.ready {
		return "opening…"
	}
	switch {
	case m.showSettings:
		return m.viewSettings()
	case m.showTOC:
		return m.viewTOC()
	default:
		return m.viewReading()
	}
}

func (m *model) viewReading() string {
	cw := m.contentWidth()
	lines := m.currentPageLines()

	var body string
	if m.zen {
		styled := make([]string, len(lines))
		for i, ln := range lines {
			if i == m.zenLine {
				styled[i] = zenFocusStyle.Render(ln)
			} else {
				styled[i] = zenDimStyle.Render(ln)
			}
		}
		body = lipgloss.NewStyle().Width(cw).Render(strings.Join(styled, "\n"))
	} else {
		body = lipgloss.NewStyle().Width(cw).Render(strings.Join(lines, "\n"))
	}

	content := lipgloss.Place(
		m.width, m.height-1,
		lipgloss.Center, lipgloss.Center,
		body,
	)
	return content + "\n" + m.statusBar()
}

func (m *model) statusBar() string {
	ch := m.book.Chapters[m.chapter]
	total := len(m.pages)
	left := titleStyle.Render(ch.Title)
	if m.zen {
		left = "zen · enter ▸ next line · z exit"
	}
	unit := "p"
	if m.set.view() == viewParagraph {
		unit = "¶"
	}
	right := fmt.Sprintf("ch %d/%d · %s %d/%d",
		m.chapter+1, len(m.book.Chapters), unit, m.page+1, total)

	// Truncate the title so the bar always fits on one line.
	gap := 3
	avail := m.width - lipgloss.Width(right) - gap
	if avail < 4 {
		avail = 4
	}
	left = truncate.StringWithTail(left, uint(avail), "…")

	spaces := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if spaces < 1 {
		spaces = 1
	}
	bar := left + strings.Repeat(" ", spaces) + right
	return statusStyle.Render(bar)
}

func (m *model) viewTOC() string {
	rows := m.tocRows()
	var b strings.Builder
	for i := m.tocTop; i < len(m.book.Chapters) && i < m.tocTop+rows; i++ {
		title := m.book.Chapters[i].Title
		line := fmt.Sprintf("  %s", title)
		line = truncate.StringWithTail(line, uint(m.contentWidth()), "…")
		if i == m.tocCur {
			b.WriteString(tocCurStyle.Render("▸ " + strings.TrimLeft(line, " ")))
		} else {
			b.WriteString(tocDimStyle.Render(line))
		}
		b.WriteByte('\n')
	}

	header := titleStyle.Render(m.book.Title) + "  " + statusStyle.Render("— contents")
	block := header + "\n\n" + strings.TrimRight(b.String(), "\n")
	centered := lipgloss.Place(
		m.width, m.height-1,
		lipgloss.Center, lipgloss.Center,
		block,
	)
	hint := statusStyle.Render("j/k move · enter open · esc back · q quit")
	return centered + "\n" + lipgloss.PlaceHorizontal(m.width, lipgloss.Center, hint)
}

func (m *model) viewSettings() string {
	rows := []struct{ label, value string }{
		{"View", viewLabels[m.set.view()]},
	}

	var b strings.Builder
	b.WriteString(titleStyle.Render("Settings"))
	b.WriteString("\n\n")
	for i, r := range rows {
		line := fmt.Sprintf(" %-15s ‹ %-9s › ", r.label, r.value)
		if i == m.settingsRow {
			b.WriteString(setRowStyle.Render(line))
		} else {
			b.WriteString(line)
		}
		b.WriteByte('\n')
	}

	// A short explanation of what the selected view does.
	var note string
	if m.set.view() == viewParagraph {
		note = "One paragraph on screen at a time; each step moves to the next."
	} else {
		note = "As many lines as fit the screen, paged like a book."
	}
	b.WriteString("\n")
	for _, ln := range wrapText(note, 44) {
		b.WriteString(statusStyle.Render(ln))
		b.WriteByte('\n')
	}

	dialog := dialogStyle.Render(strings.TrimRight(b.String(), "\n"))
	centered := lipgloss.Place(m.width, m.height-1, lipgloss.Center, lipgloss.Center, dialog)
	hint := statusStyle.Render("j/k row · h/l change · esc close · q quit")
	return centered + "\n" + lipgloss.PlaceHorizontal(m.width, lipgloss.Center, hint)
}
