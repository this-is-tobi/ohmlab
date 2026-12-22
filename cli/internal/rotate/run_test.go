package rotate

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/ohmlab/cli/internal/ui"
)

var noon = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// screen is an Env writing to a buffer, at noon.
func screen() (Env, *bytes.Buffer) {
	var out bytes.Buffer
	u := ui.New(ui.Options{Out: &out, Err: &out, In: strings.NewReader(""), Mode: ui.Human})
	return Env{UI: u, Now: func() time.Time { return noon }}, &out
}

// recorder makes items that note when they run.
type recorder struct{ ran []string }

func (r *recorder) item(name string, err error) Item {
	return Item{
		Name:     name,
		Summary:  "replace " + name,
		Describe: func(context.Context, Env) ([]string, error) { return []string{"first " + name, "then " + name}, nil },
		Run: func(context.Context, Env) error {
			r.ran = append(r.ran, name)
			return err
		},
	}
}

func TestPlanRunsNothing(t *testing.T) {
	var r recorder
	env, out := screen()
	if err := Plan(t.Context(), env, []Item{r.item("a", nil), r.item("b", nil)}); err != nil {
		t.Fatal(err)
	}
	if len(r.ran) != 0 {
		t.Errorf("a plan ran %v", r.ran)
	}
	for _, want := range []string{"a: replace a", "first a", "then b"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the plan does not say %q:\n%s", want, out)
		}
	}
}

func TestRunStopsAtTheFirstFailureAndRecordsWhatIsDone(t *testing.T) {
	var r recorder
	env, _ := screen()
	path := filepath.Join(t.TempDir(), "ohmlab", "rotate.json")
	boom := errors.New("boom")
	j := &Journal{Requested: []string{"a", "b", "c"}, Started: noon}
	err := Run(t.Context(), env, []Item{r.item("a", nil), r.item("b", boom), r.item("c", nil)}, j, path)
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "b") {
		t.Errorf("error %v, want b's", err)
	}
	if want := []string{"a", "b"}; !slices.Equal(r.ran, want) {
		t.Errorf("ran %v, want %v", r.ran, want)
	}
	left, err := LoadJournal(path)
	if err != nil || left == nil {
		t.Fatalf("journal %v, %v", left, err)
	}
	if !slices.Equal(left.Done, []string{"a"}) || !slices.Equal(left.Requested, j.Requested) || !left.Started.Equal(noon) {
		t.Errorf("journal %+v", left)
	}
}

// The first item may change the cluster and die with the process: the journal
// has to be there already.
func TestTheJournalIsThereBeforeTheFirstItem(t *testing.T) {
	env, _ := screen()
	path := filepath.Join(t.TempDir(), "rotate.json")
	var during *Journal
	item := Item{Name: "a", Run: func(context.Context, Env) error {
		during, _ = LoadJournal(path)
		return nil
	}}
	if err := Run(t.Context(), env, []Item{item}, &Journal{Requested: []string{"a"}}, path); err != nil {
		t.Fatal(err)
	}
	if during == nil || !slices.Equal(during.Requested, []string{"a"}) {
		t.Errorf("journal while the first item runs: %+v", during)
	}
}

func TestResumeRunsOnlyWhatIsLeft(t *testing.T) {
	var r recorder
	env, _ := screen()
	path := filepath.Join(t.TempDir(), "rotate.json")
	j := &Journal{Requested: []string{"a", "b"}, Done: []string{"a"}}
	if err := Run(t.Context(), env, []Item{r.item("a", nil), r.item("b", nil)}, j, path); err != nil {
		t.Fatal(err)
	}
	if want := []string{"b"}; !slices.Equal(r.ran, want) {
		t.Errorf("ran %v, want %v", r.ran, want)
	}
}

// The bundle is still to write: the command ends the journal once it is.
func TestAFinishedRunKeepsItsJournal(t *testing.T) {
	var r recorder
	env, _ := screen()
	path := filepath.Join(t.TempDir(), "rotate.json")
	if err := Run(t.Context(), env, []Item{r.item("a", nil)}, &Journal{Requested: []string{"a"}}, path); err != nil {
		t.Fatal(err)
	}
	if left, err := LoadJournal(path); err != nil || left == nil || len(left.Left()) != 0 {
		t.Errorf("after a finished run: %+v, %v", left, err)
	}
}

// One item that cannot be replaced here must not hold back the others.
func TestAPlanThatFailsSaysHowToDoTheOthers(t *testing.T) {
	var r recorder
	env, _ := screen()
	broken := r.item("b", nil)
	broken.Describe = func(context.Context, Env) ([]string, error) { return nil, errors.New("no playbook") }
	err := Plan(t.Context(), env, []Item{r.item("a", nil), broken, r.item("c", nil)})
	if err == nil || !strings.Contains(err.Error(), "b: no playbook") || !strings.Contains(err.Error(), "ohmlab rotate a c") {
		t.Errorf("error %v, want b's and how to do a and c", err)
	}
	if err := Plan(t.Context(), env, []Item{broken}); err == nil || strings.Contains(err.Error(), "ohmlab rotate") {
		t.Errorf("error %v, want b's alone", err)
	}
}

func TestTheJournalIsPrivate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	path, err := JournalPath("arn:aws:eks:eu-west-3:1:cluster/prod", "uid-1")
	if err != nil {
		t.Fatal(err)
	}
	if dir := filepath.Dir(path); filepath.Base(dir) != "ohmlab" {
		t.Errorf("the journal is in %s: the context's name made a folder", dir)
	}
	if other, _ := JournalPath("arn:aws:eks:eu-west-3:1:cluster_prod", "uid-1"); other == path {
		t.Error("two contexts share a journal")
	}
	// A cluster made again keeps its context's name, and none of its secrets.
	if other, _ := JournalPath("arn:aws:eks:eu-west-3:1:cluster/prod", "uid-2"); other == path {
		t.Error("two clusters behind one context share a journal")
	}
	if err := (&Journal{Requested: []string{"a"}}).Save(path); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode %o, want 600", mode)
	}
}

func TestADamagedJournalIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rotate.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadJournal(path); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("error %v, want one naming the file", err)
	}
}

// One item asked for on its own does not make the rest of a stopped run done.
func TestARunOfOneItemKeepsWhatAnEarlierRunLeft(t *testing.T) {
	var r recorder
	env, _ := screen()
	path := filepath.Join(t.TempDir(), "rotate.json")
	j := &Journal{Requested: []string{"a", "b", "c"}, Done: []string{"a"}, Exposed: []string{"bundle"}}
	j.Add([]string{"a", "b"}, "")
	if want := []string{"a", "b", "c"}; !slices.Equal(j.Left(), want) {
		t.Fatalf("left %v, want %v: an item asked for again is not done", j.Left(), want)
	}
	if err := Run(t.Context(), env, []Item{r.item("a", nil), r.item("b", nil)}, j, path); err != nil {
		t.Fatal(err)
	}
	left, err := LoadJournal(path)
	if err != nil || left == nil {
		t.Fatalf("the journal is gone: %v", err)
	}
	if !slices.Equal(left.Left(), []string{"c"}) || !slices.Equal(left.Exposed, []string{"bundle"}) {
		t.Errorf("journal %+v", left)
	}
}
