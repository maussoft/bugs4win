package incident

import (
	"archive/zip"
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)

// line makes a line as a program sends it, ms after the start.
func line(ms int, level, msg, attrs string) string {
	if attrs != "" {
		attrs = "," + attrs
	}
	return fmt.Sprintf(`{"time":%q,"level":%q,"source":{"function":"f","file":"/x/note4win/internal/ui/files.go","line":243},"msg":%q%s}`+"\n",
		t0.Add(time.Duration(ms)*time.Millisecond).Format(time.RFC3339Nano), level, msg, attrs)
}

func picture(ms int, name string) string {
	return line(ms, "INFO", "picture", `"same":false,"data":"`+base64.StdEncoding.EncodeToString([]byte(name))+`"`)
}

func record(t *testing.T, lines ...string) *Recording {
	t.Helper()
	dir := t.TempDir()
	in, err := NewReceiver(dir)
	if err != nil {
		t.Fatal(err)
	}
	in.Events(bufio.NewReader(strings.NewReader(strings.Join(lines, ""))))
	in.Close()
	r, err := Open(dir, Meta{App: "note4win", Complaint: "Save does nothing", Windows: "Windows 11", Started: t0, Ended: t0.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Write(); err != nil {
		t.Fatal(err)
	}
	return r
}

func read(t *testing.T, r *Recording, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.Dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSilentError(t *testing.T) {
	r := record(t,
		line(0, "INFO", "recording", `"app":"note4win","version":"0.1.12"`),
		picture(10, "first"),
		// The text is logged after it was typed, but began before the key.
		line(3000, "INFO", "key", `"key":"Ctrl+S"`),
		line(3001, "INFO", "typed", `"text":"hello","began":"`+t0.Add(time.Second).Format(time.RFC3339Nano)+`"`),
		line(3010, "INFO", "command", `"id":3,"text":"&Save"`),
		line(3020, "ERROR", "save failed", `"path":"C:\\a.txt","err":"access denied"`),
		line(3400, "INFO", "picture", `"same":true`),
		line(4000, "INFO", "mark", ""),
	)
	if len(r.Steps) != 3 || r.Steps[1].Did != `type "hello"` || r.Steps[2].Did != `press Ctrl+S → command "Save"` {
		t.Fatalf("steps: %+v", r.Steps)
	}
	s := read(t, r, "summary.md")
	for _, want := range []string{"> Save does nothing", "A1, S02: ERROR save failed", "no message was shown", "internal/ui/files.go:243", "after S02", "note4win 0.1.12"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if read(t, r, "steps/S00/after.png") != "first" {
		t.Error("the picture is not with its step")
	}
}

func TestNothingHappened(t *testing.T) {
	step := func(did string, pic string) string {
		return read(t, record(t, line(0, "INFO", "recording", ""), line(1000, "INFO", "key", `"key":"Ctrl+S"`),
			line(1001, "INFO", "command", `"id":3,"text":"`+did+`"`), pic), "summary.md")
	}
	const nothing = "nothing changed on the screen and nothing was logged"
	if s := step("Save", line(1400, "INFO", "picture", `"same":true`)); !strings.Contains(s, nothing) {
		t.Errorf("not found:\n%s", s)
	}
	if s := step("Save", line(1400, "WARN", "no picture", "")); strings.Contains(s, "nothing changed") {
		t.Errorf("told without a picture:\n%s", s)
	}
	if s := step("Save", picture(1400, "other")); strings.Contains(s, "nothing changed") {
		t.Errorf("told while it changed:\n%s", s)
	}
}

func TestHang(t *testing.T) {
	stacks := `"why":"hang","text":"goroutine 5 [running]:\nx\n\ngoroutine 1 [running]:\nstrings.Index(...)\n\t/usr/lib/go/x.go:1 +0x1\ngithub.com/maussoft/note4win/internal/doc.(*Doc).Find(0xc0)\n\t/home/u/note4win/internal/doc/find.go:88 +0x2\n\ngoroutine 6 [select]:\ny"`
	s := read(t, record(t, line(0, "INFO", "recording", ""), line(1000, "INFO", "key", `"key":"F3"`),
		line(1600, "WARN", "window does not answer", ""), line(1601, "INFO", "stacks", stacks),
		line(3000, "WARN", "window answers again", `"ms":2000`)), "summary.md")
	if !strings.Contains(s, "did not answer for 2000 ms; its thread was in internal/doc.(*Doc).Find (internal/doc/find.go:88)") {
		t.Errorf("summary:\n%s", s)
	}
}

func TestRepeatsAreOneLine(t *testing.T) {
	lines := []string{line(0, "INFO", "recording", "")}
	for i := range 40 {
		lines = append(lines, line(1000+i*1000, "INFO", "key", `"key":"Down"`))
	}
	if s := read(t, record(t, lines...), "timeline.md"); !strings.Contains(s, "press Down  ×40, to S40") || strings.Count(s, "press Down") != 1 {
		t.Errorf("timeline:\n%s", s)
	}
}

func TestDropAndZip(t *testing.T) {
	r := record(t, line(0, "INFO", "recording", ""), picture(5, "fine"),
		line(1000, "INFO", "typed", `"text":"my secret"`), picture(1400, "secret picture"), line(3000, "INFO", "key", `"key":"F3"`))
	if p, n := r.Contents(); p != 2 || n != 1 {
		t.Errorf("%d pictures, %d texts", p, n)
	}
	if err := r.Drop("S01"); err != nil {
		t.Fatal(err)
	}
	if p, n := r.Contents(); p != 1 || n != 0 {
		t.Errorf("after: %d pictures, %d texts", p, n)
	}
	path := filepath.Join(t.TempDir(), "out.zip")
	if err := r.Zip(path); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	names := ""
	for _, f := range z.File {
		names += f.Name + " "
		rd, _ := f.Open()
		b := new(strings.Builder)
		bufio.NewReader(rd).WriteTo(b)
		if strings.Contains(b.String(), "secret") {
			t.Errorf("%s still has it", f.Name)
		}
	}
	if !strings.Contains(names, "summary.md") || !strings.Contains(names, "raw/events.jsonl") {
		t.Errorf("files: %s", names)
	}
	// It can be read again, with the same numbers.
	again, err := Open(r.Dir, r.Meta)
	if err != nil || len(again.Steps) != 2 || again.Steps[1].Did != "press F3" {
		t.Errorf("again: %v %+v", err, again)
	}
}

func TestCutOff(t *testing.T) {
	r := record(t, line(0, "INFO", "recording", ""), line(5, "INFO", "key", `"key":"F3"`), `{"time":"2026`)
	if len(r.Steps) != 2 {
		t.Errorf("steps: %+v", r.Steps)
	}
}

func TestFatal(t *testing.T) {
	dir := t.TempDir()
	in, err := NewReceiver(dir)
	if err != nil {
		t.Fatal(err)
	}
	in.Events(bufio.NewReader(strings.NewReader(line(0, "INFO", "recording", "") + line(5, "INFO", "open", `"bytes":300000000`))))
	in.Fatal(strings.NewReader("panic: index out of range\n\ngoroutine 40 [running]:\ngithub.com/maussoft/note4win/internal/ui.load.func1(0x1)\n\tC:/note4win/internal/ui/files.go:153 +0x1\n\ngoroutine 1 [select]:\n"))
	in.Close()
	r, err := Open(dir, Meta{App: "note4win"})
	if err != nil {
		t.Fatal(err)
	}
	s := r.summary()
	if !strings.Contains(s, "fatal error: panic: index out of range, in internal/ui.load.func1 (internal/ui/files.go:153)") || !strings.Contains(s, "bytes=300000000") {
		t.Errorf("summary:\n%s", s)
	}
}

func TestAttachment(t *testing.T) {
	noise := make([]byte, 100_000)
	rand.Read(noise)
	r := record(t, line(0, "INFO", "recording", `"version":"0.1.15"`), picture(5, "fine"),
		line(9, "INFO", "trace", `"data":"`+base64.StdEncoding.EncodeToString(noise)+`"`))
	if v := r.Version(); v != "0.1.15" {
		t.Errorf("version %q", v)
	}
	path := filepath.Join(t.TempDir(), "out.zip")
	has := func(name string) bool {
		z, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer z.Close()
		return slices.ContainsFunc(z.File, func(f *zip.File) bool { return strings.HasPrefix(f.Name, name) })
	}
	if err := r.Attachment(path); err != nil || !has("raw/trace-") {
		t.Errorf("it fits, but has no trace: %v", err)
	}
	if err := r.attachment(path, 50_000); err != nil || has("raw/trace-") || !has("raw/picture-") || !has("summary.md") {
		t.Errorf("without the trace: %v", err)
	}
	if err := r.attachment(path, 100); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too large: %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the file is still there")
	}
}
