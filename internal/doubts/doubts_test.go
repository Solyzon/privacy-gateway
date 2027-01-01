package doubts

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTheJournalNotesAPlaceOnceAndForgets(t *testing.T) {
	home, now := t.TempDir(), time.Now()
	e := Entry{At: now.UnixMilli(), Session: "s", Where: "a", Reason: "column", Kind: "NAME", Label: "contact", Shape: "Aa AA", Count: 4}
	old := e
	old.At, old.Where = now.Add(-maxAge-time.Hour).UnixMilli(), "b"
	s, err := Open(home, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(old, e); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(home, now); err != nil {
		t.Fatal(err)
	}
	other := e
	other.Where = "c"
	if err := s.Add(e, other); err != nil {
		t.Fatal(err)
	}
	all, err := Read(home)
	if err != nil || len(all) != 2 {
		t.Fatalf("%v %+v", err, all)
	}
	if info, err := os.Stat(filepath.Join(home, File)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal("the journal is for its owner only", err)
	}
	got := Merge(Group("one", all), Group("two", all[:1]))
	if len(got) != 1 || got[0].Count != 12 || got[0].Places != 3 || len(got[0].Machines) != 2 {
		t.Errorf("%+v", got)
	}
}
