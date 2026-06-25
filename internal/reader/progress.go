package reader

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// progressStore persists reading state across runs at
// $XDG_CONFIG_HOME/verso/progress.json: a per-book last position plus the path
// of the most recently opened book (so the TUI can resume it on launch).
type progressStore struct {
	path string
	data progressData
}

type progressData struct {
	Last     string              `json:"last"`               // absolute path of the last book opened
	Books    map[string]position `json:"books"`              // keyed by a hash of the book's path
	Settings *settings           `json:"settings,omitempty"` // global typography preferences
}

type position struct {
	Chapter int `json:"chapter"`
	Page    int `json:"page"`
}

func storePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "verso", "progress.json")
}

func loadProgress() *progressStore {
	s := &progressStore{
		path: storePath(),
		data: progressData{Books: map[string]position{}},
	}
	if data, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(data, &s.data)
		if s.data.Books == nil {
			s.data.Books = map[string]position{}
		}
	}
	return s
}

func absPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func key(bookPath string) string {
	sum := sha1.Sum([]byte(absPath(bookPath)))
	return hex.EncodeToString(sum[:])
}

func (s *progressStore) get(bookPath string) (position, bool) {
	p, ok := s.data.Books[key(bookPath)]
	return p, ok
}

// lastBook returns the absolute path of the most recently opened book, or ""
// if none has been recorded yet.
func (s *progressStore) lastBook() string { return s.data.Last }

// settings returns the stored typography preferences, seeding defaults the
// first time.
func (s *progressStore) settings() settings {
	if s.data.Settings == nil {
		d := defaultSettings()
		s.data.Settings = &d
	}
	return *s.data.Settings
}

func (s *progressStore) setSettings(set settings) {
	s.data.Settings = &set
	s.write()
}

func (s *progressStore) save(bookPath string, p position) {
	s.data.Last = absPath(bookPath)
	s.data.Books[key(bookPath)] = p
	s.write()
}

func (s *progressStore) write() {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return
	}
	if data, err := json.MarshalIndent(s.data, "", "  "); err == nil {
		_ = os.WriteFile(s.path, data, 0o644)
	}
}
