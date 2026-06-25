package reader

import (
	"os"
	"path/filepath"

	"github.com/charmbracelet/bubbles/filepicker"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/atiladefreitas/verso/internal/epub"
)

// appState is the top-level mode of the program.
type appState int

const (
	statePicker appState = iota // browsing for a book
	stateReader                 // reading an open book
)

// openPickerMsg asks the app to return to the file picker (sent by the reader
// when the user presses "o").
type openPickerMsg struct{}

// OpenPicker is the tea.Cmd the reader uses to hand control back to the picker.
func OpenPicker() tea.Msg { return openPickerMsg{} }

// app is the root Bubble Tea model. It owns a file picker and, once a book is
// chosen, an embedded reader.
type app struct {
	state  appState
	picker filepicker.Model
	reader *model
	store  *progressStore

	width, height int
	err           string
}

// NewApp builds the root model. If startPath is non-empty it opens that book
// directly; otherwise it resumes the last book read, falling back to the file
// picker when nothing is in progress.
func NewApp(startPath string) tea.Model {
	store := loadProgress()
	a := &app{state: statePicker, store: store}

	if startPath == "" {
		if last := store.lastBook(); last != "" {
			if _, err := os.Stat(last); err == nil {
				startPath = last
			}
		}
	}

	if startPath != "" {
		if err := a.openBook(startPath); err != nil {
			a.err = err.Error()
		}
	}
	if a.state == statePicker {
		a.picker = newPicker()
	}
	return a
}

func newPicker() filepicker.Model {
	fp := filepicker.New()
	fp.AllowedTypes = []string{".epub"}
	fp.ShowPermissions = false
	fp.ShowSize = false
	if home, err := os.UserHomeDir(); err == nil {
		fp.CurrentDirectory = home
	}
	return fp
}

// openBook parses the book and switches into reading mode.
func (a *app) openBook(path string) error {
	book, err := epub.Open(path)
	if err != nil {
		return err
	}
	a.reader = New(book, path)
	a.reader.store = a.store // share the already-loaded store
	if a.width > 0 {
		a.reader.Update(tea.WindowSizeMsg{Width: a.width, Height: a.height})
	}
	a.state = stateReader
	a.err = ""
	return nil
}

func (a *app) Init() tea.Cmd {
	if a.state == statePicker {
		return a.picker.Init()
	}
	return nil
}

func (a *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.picker.Height = msg.Height - 4
		if a.reader != nil {
			a.reader.Update(msg)
		}
		// fall through to let the picker also process the size
	case openPickerMsg:
		a.picker = newPicker()
		a.state = statePicker
		a.picker.Height = a.height - 4
		return a, a.picker.Init()
	case tea.KeyMsg:
		if a.state == statePicker && (msg.String() == "q" || msg.String() == "ctrl+c") {
			return a, tea.Quit
		}
	}

	switch a.state {
	case stateReader:
		m, cmd := a.reader.Update(msg)
		a.reader = m.(*model)
		return a, cmd
	default:
		var cmd tea.Cmd
		a.picker, cmd = a.picker.Update(msg)
		if ok, path := a.picker.DidSelectFile(msg); ok {
			if err := a.openBook(path); err != nil {
				a.err = err.Error()
			}
			return a, nil
		}
		if ok, path := a.picker.DidSelectDisabledFile(msg); ok {
			a.err = filepath.Base(path) + " is not an .epub"
		}
		return a, cmd
	}
}

var (
	pickerTitle = lipgloss.NewStyle().Bold(true)
	pickerHint  = lipgloss.NewStyle().Faint(true)
	errStyle    = lipgloss.NewStyle().Faint(true).Italic(true)
)

func (a *app) View() string {
	if a.state == stateReader {
		return a.reader.View()
	}

	header := pickerTitle.Render("Verso") + pickerHint.Render("  — choose an .epub")
	footer := pickerHint.Render("↑/↓ move · enter open · h/l or ←/→ change dir · q quit")
	if a.err != "" {
		footer = errStyle.Render(a.err) + "\n" + footer
	}
	return header + "\n\n" + a.picker.View() + "\n" + footer
}
