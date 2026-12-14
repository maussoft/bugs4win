// Package record records what a program of the series does while the user
// shows a problem. The program sends it through a pipe, see package diag.
package record

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/maussoft/bugs4win/internal/apps"
	"github.com/maussoft/bugs4win/internal/diag"
	"github.com/maussoft/bugs4win/internal/incident"
	"github.com/maussoft/bugs4win/internal/update"
)

const prefix = "bugs4win-recording-"

// Session is a recording that is under way.
type Session struct {
	app      apps.App
	meta     incident.Meta
	dir      string
	dev      bool // take programs that are not signed
	pipe     *diag.Listener
	in       *incident.Receiver
	stop     chan struct{}
	finished sync.WaitGroup

	mu    sync.Mutex
	conns map[*diag.Conn]bool
	ever  int // programs that connected
}

// Start records a program, and starts it when it does not run. Programs that
// are not signed are only recorded by a development build of bugs4win.
func Start(app apps.App, complaint string, dev bool) (*Session, error) {
	Clean()
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return nil, err
	}
	s := &Session{app: app, dir: dir, dev: dev, stop: make(chan struct{}), conns: map[*diag.Conn]bool{},
		meta: incident.Meta{App: app.Name, Complaint: complaint, Windows: apps.WindowsVersion(), Started: time.Now()}}
	if s.in, err = incident.NewReceiver(dir); err == nil {
		if s.pipe, err = diag.Listen(); err != nil {
			s.in.Close()
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	s.finished.Add(2)
	go s.accept()
	go s.call()
	if len(apps.Processes(app.Name)) == 0 {
		if app.Exe == "" {
			s.Discard()
			return nil, errors.New(app.Name + " is not running and was not found on this computer")
		}
		cmd := exec.Command(app.Exe)
		if err := cmd.Start(); err != nil {
			s.Discard()
			return nil, err
		}
		cmd.Process.Release()
	}
	return s, nil
}

// call asks every copy of the program that runs to connect, also the ones
// that start later.
func (s *Session) call() {
	defer s.finished.Done()
	called := map[uint32]bool{}
	for {
		for _, pid := range apps.Processes(s.app.Name) {
			if !called[pid] {
				called[pid] = diag.Call(pid) == nil // not ready yet: again
			}
		}
		select {
		case <-s.stop:
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (s *Session) accept() {
	defer s.finished.Done()
	for {
		c, err := s.pipe.Accept()
		if err != nil {
			return
		}
		s.finished.Add(1)
		go func() {
			defer s.finished.Done()
			defer c.Close()
			s.serve(c)
		}()
	}
}

func (s *Session) serve(c *diag.Conn) {
	path := c.ClientPath()
	if !strings.HasSuffix(strings.ToLower(path), `\`+s.app.Name+".exe") || !s.dev && update.Verify(path) != nil {
		return
	}
	in := bufio.NewReaderSize(c, 64<<10)
	if first, err := in.Peek(len(diag.CrashHello)); err != nil || string(first) == diag.CrashHello {
		in.ReadString('\n')
		s.in.Fatal(in)
		return
	}
	s.mu.Lock()
	s.conns[c] = true
	s.ever++
	s.mu.Unlock()
	s.in.Events(in)
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
}

func (s *Session) say(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		go io.WriteString(c, text+"\n")
	}
}

// Mark notes that the problem happened now.
func (s *Session) Mark() { s.say(diag.SayMark) }

// Status tells how many copies of the program are being recorded, how many
// have been, and how many events there are.
func (s *Session) Status() (now, ever int, events int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns), s.ever, s.in.Count.Load()
}

func (s *Session) Started() time.Time { return s.meta.Started }

// Stop ends the recording. The program gets some time to send its last
// things.
func (s *Session) Stop() (*incident.Recording, error) {
	s.end(10 * time.Second)
	s.meta.Ended = time.Now()
	r, err := incident.Open(s.dir, s.meta)
	if err != nil {
		os.RemoveAll(s.dir)
		return nil, err
	}
	return r, nil
}

// Discard ends the recording and forgets it.
func (s *Session) Discard() {
	s.end(0)
	os.RemoveAll(s.dir)
}

func (s *Session) end(wait time.Duration) {
	close(s.stop)
	s.say(diag.SayStop)
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if now, _, _ := s.Status(); now == 0 {
			break
		}
	}
	s.pipe.Close()
	s.mu.Lock()
	for c := range s.conns { // it hangs
		go c.Close()
	}
	s.mu.Unlock()
	s.finished.Wait()
	s.in.Close()
}

// Clean removes what is left of recordings that bugs4win could not end.
func Clean() {
	entries, _ := os.ReadDir(os.TempDir())
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			os.RemoveAll(os.TempDir() + `\` + e.Name())
		}
	}
}
