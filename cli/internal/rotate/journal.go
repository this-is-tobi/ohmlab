package rotate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// Journal is what a run was asked for and what it has done, so that a stopped
// one can be resumed. It holds names, never values.
type Journal struct {
	Requested []string  `json:"requested"`
	Done      []string  `json:"done,omitempty"`
	Started   time.Time `json:"started"`
}

// JournalPath is where the journal of a run on kubeContext lives.
func JournalPath(kubeContext string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	// A context's name may hold slashes and colons.
	return filepath.Join(dir, "ohmlab", "rotate-"+url.QueryEscape(kubeContext)+".json"), nil
}

// LoadJournal reads the journal at path, nil when there is none.
func LoadJournal(path string) (*Journal, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var j Journal
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, fmt.Errorf("the journal %s cannot be read: %w", path, err)
	}
	return &j, nil
}

// Save writes the journal at path, whole or not at all.
func (j *Journal) Save(path string) error {
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	// CreateTemp makes a 0600 file.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rotate-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(b, '\n'))
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
