package apps

import "testing"

func TestIsSeries(t *testing.T) {
	for name, want := range map[string]bool{
		"note4win": true, "ssha4win": true, "x4win": true,
		"4win": false, "Note4win": false, "note": false, "no te4win": false, "../4win": false,
	} {
		if got := IsSeries(name); got != want {
			t.Errorf("IsSeries(%q) = %v", name, got)
		}
	}
}

func TestMerge(t *testing.T) {
	list := Merge([]App{
		{Name: "note4win", Version: "0.1.12", Exe: `C:\n.exe`},
		{Name: "note4win", Running: true},
		{Name: "new4win", Exe: `C:\x.exe`},
		{Name: "notepad"},
	})
	if len(list) != len(Known)+1 {
		t.Fatalf("%d apps, want %d", len(list), len(Known)+1)
	}
	n, ok := Find(list, "note4win")
	if !ok || n.Version != "0.1.12" || n.Exe == "" || !n.Running {
		t.Errorf("note4win = %+v", n)
	}
	if _, ok := Find(list, "notepad"); ok {
		t.Error("notepad was taken in")
	}
	present := Present(list)
	if len(present) != 2 || present[0].Name != "new4win" || present[1].Name != "note4win" {
		t.Errorf("Present = %+v", present)
	}
	if got := n.Label(); got != "note4win 0.1.12 (running)" {
		t.Errorf("Label = %q", got)
	}
}
