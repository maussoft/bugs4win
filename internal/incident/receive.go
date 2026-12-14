package incident

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// Receiver writes what programs send into the raw folder of a recording.
// Pictures and traces become files of their own.
type Receiver struct {
	dir    string
	mu     sync.Mutex
	events *os.File
	files  int
	Count  atomic.Int64 // the events until now
}

// NewReceiver makes the raw folder in dir.
func NewReceiver(dir string) (*Receiver, error) {
	if err := os.MkdirAll(filepath.Join(dir, "raw"), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "raw", "events.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	return &Receiver{dir: dir, events: f}, nil
}

// Events reads the events of one program until it ends.
func (r *Receiver) Events(in *bufio.Reader) error {
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			if werr := r.event(line); werr != nil {
				return werr
			}
		}
		if err != nil {
			return err
		}
	}
}

func (r *Receiver) event(line []byte) error {
	var head struct {
		Msg  string `json:"msg"`
		Data string `json:"data"`
	}
	if json.Unmarshal(line, &head) != nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if head.Data != "" {
		data, err := base64.StdEncoding.DecodeString(head.Data)
		if err != nil {
			return nil
		}
		r.files++
		name := fmt.Sprintf("raw/trace-%d.out", r.files)
		if head.Msg == "picture" {
			name = fmt.Sprintf("raw/picture-%04d.png", r.files)
		}
		if err := os.WriteFile(filepath.Join(r.dir, filepath.FromSlash(name)), data, 0o600); err != nil {
			return err
		}
		m := map[string]json.RawMessage{}
		json.Unmarshal(line, &m)
		delete(m, "data")
		m["file"], _ = json.Marshal(name)
		if line, err = json.Marshal(m); err != nil {
			return err
		}
		line = append(line, '\n')
	}
	r.Count.Add(1)
	_, err := r.events.Write(line)
	return err
}

// Fatal keeps what Go writes when a program ends by a fatal error.
func (r *Receiver) Fatal(in io.Reader) error {
	data, err := io.ReadAll(in)
	if len(data) == 0 {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ferr := os.OpenFile(filepath.Join(r.dir, "raw", "fatal.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if ferr != nil {
		return ferr
	}
	defer f.Close()
	_, ferr = f.Write(data)
	return ferr
}

func (r *Receiver) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.events.Close()
}
