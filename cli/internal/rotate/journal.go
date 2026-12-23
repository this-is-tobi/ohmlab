package rotate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Journal is what a run was asked for and what it has done, so that a stopped
// one can be resumed. It holds names, never values.
type Journal struct {
	Requested []string `json:"requested"`
	Done      []string `json:"done,omitempty"`
	// Clusters are the remote clusters agent-certificates still has to do.
	Clusters []string `json:"clusters,omitempty"`
	// Exposed is what leaked, when the run was asked for that way.
	Exposed []string `json:"exposed,omitempty"`
	// Owed is set from the first change until a bundle holds what changed.
	Owed    bool      `json:"owed,omitempty"`
	Started time.Time `json:"started"`
}

// Add asks for more items, and says what leaked if that is why. An item asked
// for again is no longer done.
func (j *Journal) Add(items []string, exposed string) {
	for _, name := range items {
		if !slices.Contains(j.Requested, name) {
			j.Requested = append(j.Requested, name)
		}
	}
	j.Done = slices.DeleteFunc(j.Done, func(name string) bool { return slices.Contains(items, name) })
	if exposed != "" && !slices.Contains(j.Exposed, exposed) {
		j.Exposed = append(j.Exposed, exposed)
	}
}

// AddClusters asks for more remote clusters.
func (j *Journal) AddClusters(names []string) {
	for _, name := range names {
		if !slices.Contains(j.Clusters, name) {
			j.Clusters = append(j.Clusters, name)
		}
	}
}

// Left is what was asked for and is not done.
func (j *Journal) Left() []string {
	var out []string
	for _, name := range j.Requested {
		if !slices.Contains(j.Done, name) {
			out = append(out, name)
		}
	}
	return out
}

// JournalPath is where the journal of a run on a cluster lives. The UID, of the
// namespace kube-system, tells it from another one behind the same context.
func JournalPath(kubeContext, clusterUID string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	// A context's name may hold slashes and colons.
	return filepath.Join(dir, "ohmlab", "rotate-"+url.QueryEscape(kubeContext)+"-"+url.QueryEscape(clusterUID)+".json"), nil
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
