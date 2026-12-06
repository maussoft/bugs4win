package report

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveListRemove(t *testing.T) {
	dir := t.TempDir()
	t0 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i, app := range []string{"note4win", "calc4win"} {
		c := Crash{App: app, Version: "0.1.0", Time: t0.Add(-time.Duration(i) * time.Hour), Message: "boom", Stack: "goroutine 1"}
		if _, err := Save(dir, c); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "junk.json"), []byte("{"), 0o600)
	os.WriteFile(filepath.Join(dir, "other.json"), []byte(`{"app":"../x"}`), 0o600)

	got, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].App != "calc4win" || got[1].App != "note4win" {
		t.Fatalf("List = %+v, want calc4win then note4win", got)
	}
	if got[1].Message != "boom" || got[1].File == "" {
		t.Errorf("crash not read back: %+v", got[1])
	}
	if err := Remove(got[0]); err != nil {
		t.Fatal(err)
	}
	if err := Remove(got[0]); err != nil {
		t.Errorf("second Remove: %v", err)
	}
	if got, _ := List(dir); len(got) != 1 {
		t.Errorf("after Remove: %d crashes, want 1", len(got))
	}
}

func TestSaveRejectsBadName(t *testing.T) {
	for _, app := range []string{"", "../evil", "Note4Win", "a b"} {
		if _, err := Save(t.TempDir(), Crash{App: app}); err == nil {
			t.Errorf("Save(%q) succeeded", app)
		}
	}
}

func TestSaveCutsLongStack(t *testing.T) {
	dir := t.TempDir()
	if _, err := Save(dir, Crash{App: "x4win", Stack: strings.Repeat("a", maxStack+100)}); err != nil {
		t.Fatal(err)
	}
	got, _ := List(dir)
	if len(got) != 1 || len(got[0].Stack) > maxStack+50 {
		t.Fatalf("stack not cut: %d bytes", len(got[0].Stack))
	}
}

func TestListMissingDir(t *testing.T) {
	got, err := List(filepath.Join(t.TempDir(), "none"))
	if err != nil || got != nil {
		t.Errorf("List = %v, %v", got, err)
	}
}
