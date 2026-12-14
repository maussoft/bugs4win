// Package incident makes a package for an AI, or a person, out of the
// recording of a problem. The package has four layers, so that a reader
// starts with one page and opens only what it needs:
//
//	summary.md       what the user said, what stands out, where to look
//	timeline.md      a line for every step of the user
//	steps/S12/       everything that followed from one step
//	raw/             every event as it came
//
// What the package says are facts from the recording. It draws no
// conclusions.
package incident

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Meta is what bugs4win knows of a recording.
type Meta struct {
	App       string    `json:"app"`
	Complaint string    `json:"complaint"` // what is wrong, in the words of the user
	Windows   string    `json:"windows"`
	Started   time.Time `json:"started"`
	Ended     time.Time `json:"ended"`
}

// Event is one line of the recording.
type Event struct {
	Time   time.Time
	Level  string
	Msg    string
	Source struct {
		Function string `json:"function"`
		File     string `json:"file"`
		Line     int    `json:"line"`
	}
	Attr map[string]any
	Line int // in raw/events.jsonl, from 1
}

func (e Event) str(key string) string {
	if v, ok := e.Attr[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func (e Event) failed() bool { return e.Level == "ERROR" || e.Level == "WARN" }

// Step is something the user did, with all that happened until the next.
type Step struct {
	ID     string // S00 is what was before the first
	Time   time.Time
	Did    string
	Events []Event
	Marked bool // the user pressed "It happened now"
	Times  int  // how often it was done in a row

	same    bool   // no picture changed
	picture string // the last picture, in raw
}

// The messages that are something the user did.
var inputs = map[string]bool{"click": true, "key": true, "typed": true, "wheel": true, "command": true}

// Picture is the last picture of a step, in the folder of the recording, or
// "" when the step changed nothing on the screen.
func (s Step) Picture() string { return s.picture }

// merge is how soon a command comes after the click or key that gave it.
const merge = 700 * time.Millisecond

// Read reads the events of a recording in the order in which they began.
func Read(r io.Reader) ([]Event, error) {
	var list []Event
	in := bufio.NewReader(r)
	for n := 1; ; n++ {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 {
			var head struct {
				Time   time.Time `json:"time"`
				Level  string    `json:"level"`
				Msg    string    `json:"msg"`
				Source struct {
					Function string `json:"function"`
					File     string `json:"file"`
					Line     int    `json:"line"`
				} `json:"source"`
			}
			attr := map[string]any{}
			// The last line can be cut off when the program ended.
			if json.Unmarshal(line, &head) == nil && decode(line, &attr) == nil {
				for _, k := range []string{"time", "level", "msg", "source"} {
					delete(attr, k)
				}
				e := Event{Time: head.Time, Level: head.Level, Msg: head.Msg, Source: head.Source, Attr: attr, Line: n}
				if t, err := time.Parse(time.RFC3339Nano, e.str("began")); err == nil {
					e.Time = t
				}
				list = append(list, e)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(list, func(a, b Event) int { return a.Time.Compare(b.Time) })
	return list, nil
}

// decode keeps numbers as they are written: 300000000 and not 3e+08.
func decode(line []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(line))
	d.UseNumber()
	return d.Decode(v)
}

// Steps divides the events into what the user did. An event belongs to the
// last thing that the user did before it.
func Steps(events []Event) []Step {
	steps := []Step{{ID: "S00", Did: "before the first step", Times: 1, same: true}}
	for _, e := range events {
		cur := &steps[len(steps)-1]
		if cur.Time.IsZero() {
			cur.Time = e.Time
		}
		switch {
		case !inputs[e.Msg]:
		case e.Msg == "command" && len(steps) > 1 && e.Time.Sub(lastInput(cur)) < merge && !strings.Contains(cur.Did, "→"):
			cur.Did += " → " + describe(e)
		case e.Msg == "typed" && strings.HasPrefix(cur.Did, "type ") && !slices.ContainsFunc(cur.Events, func(e Event) bool { return !inputs[e.Msg] && e.Msg != "picture" }):
			cur.Did += " + " + strings.TrimPrefix(describe(e), "type ")
		default:
			steps = append(steps, Step{ID: fmt.Sprintf("S%02d", len(steps)), Time: e.Time, Did: describe(e), Times: 1, same: true})
			cur = &steps[len(steps)-1]
		}
		switch e.Msg {
		case "mark":
			cur.Marked = true
		case "picture":
			if f := e.str("file"); f != "" {
				cur.same, cur.picture = false, f
			}
		}
		cur.Events = append(cur.Events, e)
	}
	return steps
}

func lastInput(s *Step) time.Time {
	for i := len(s.Events) - 1; i >= 0; i-- {
		if inputs[s.Events[i].Msg] {
			return s.Events[i].Time
		}
	}
	return s.Time
}

// describe tells what the user did, in a few words.
func describe(e Event) string {
	switch e.Msg {
	case "click":
		on := e.str("text")
		if on != "" {
			on = strconv.Quote(on)
		} else {
			on = e.str("on")
			if e.str("x") != "" {
				on += fmt.Sprintf(" at %s,%s", e.str("x"), e.str("y"))
			}
		}
		return fmt.Sprintf("%s click on %s", e.str("button"), on)
	case "key":
		return "press " + e.str("key")
	case "typed":
		return "type " + strconv.Quote(short(e.str("text"), 60))
	case "wheel":
		if e.str("up") == "true" {
			return "scroll up"
		}
		return "scroll down"
	case "command":
		if t := strings.ReplaceAll(e.str("text"), "&", ""); t != "" {
			switch e.str("checked") {
			case "true":
				return "command " + strconv.Quote(t) + " (on)"
			case "false":
				return "command " + strconv.Quote(t) + " (off)"
			}
			return "command " + strconv.Quote(t)
		}
		switch e.str("id") {
		case "1":
			return "command OK"
		case "2":
			return "command Cancel"
		}
		return "command " + e.str("id")
	}
	return e.Msg
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// quiet are the messages that are of the recording and not of the program.
var quiet = map[string]bool{"picture": true, "stacks": true, "trace": true, "recording": true, "end": true, "mark": true, "key repeats": true, "password box": true, "no picture": true}

// Effects tells what followed from a step, without what is in every step.
func (s Step) Effects() []string {
	var list []string
	for _, e := range s.Events {
		if quiet[e.Msg] || inputs[e.Msg] {
			continue
		}
		list = append(list, effect(e))
	}
	return compress(list)
}

func effect(e Event) string {
	switch e.Msg {
	case "message":
		return "message " + strconv.Quote(short(e.str("text"), 160))
	case "window":
		return "window " + strconv.Quote(short(e.str("title"), 60))
	case "crash":
		return "CRASH " + short(e.str("panic"), 160)
	}
	var b strings.Builder
	if e.failed() {
		b.WriteString(e.Level + " ")
	}
	b.WriteString(e.Msg)
	keys := make([]string, 0, len(e.Attr)) // ms is left out, as it makes equal events differ
	for k := range e.Attr {
		if k != "began" && k != "ms" && k != "calls" && k != "stack" && k != "data" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, " %s=%s", k, short(e.str(k), 120))
	}
	return b.String()
}

// compress makes one line of equal lines that follow each other.
func compress(list []string) []string {
	var out []string
	for i := 0; i < len(list); {
		n := 1
		for i+n < len(list) && list[i+n] == list[i] {
			n++
		}
		if n > 1 {
			out = append(out, fmt.Sprintf("%s ×%d", list[i], n))
		} else {
			out = append(out, list[i])
		}
		i += n
	}
	return out
}

// Anomaly is something that stands out.
type Anomaly struct {
	Step  string
	Also  []string // other steps with the same
	What  string
	Where string // the file in the package, and the place in the source
	rank  int    // the lowest first
}

// Anomalies finds what stands out in the steps.
func Anomalies(app string, steps []Step) []Anomaly {
	var list []Anomaly
	add := func(rank int, s Step, where, format string, args ...any) {
		if s.Marked {
			rank -= 10 // the user saw it here
		}
		list = append(list, Anomaly{Step: s.ID, What: fmt.Sprintf(format, args...), Where: where, rank: rank})
	}
	repeat := 1
	for i, s := range steps {
		told := slices.ContainsFunc(s.Events, func(e Event) bool { return e.Msg == "message" })
		dir := "steps/" + s.ID + "/"
		for j, e := range s.Events {
			where := fmt.Sprintf("%sevents.jsonl:%d", dir, j+1)
			if src := place(app, e); src != "" {
				where += ", " + src
			}
			switch {
			case e.Msg == "crash":
				add(0, s, where, "the program crashed: %s", short(e.str("panic"), 200))
			case e.Msg == "fatal":
				what := "the program ended by a fatal error: " + short(e.str("first"), 200)
				if c := e.str("calls"); c != "" {
					what += ", in " + c
				}
				add(0, s, dir+"fatal.txt", "%s", what)
			case e.Msg == "window does not answer":
				what := "the window did not answer"
				for _, f := range s.Events[j:] {
					if f.Msg == "window answers again" {
						what += " for " + f.str("ms") + " ms"
						break
					}
				}
				if !strings.Contains(what, " ms") {
					what += " until the end of the step"
				}
				for _, f := range s.Events[j:] {
					if f.Msg == "stacks" && f.str("why") == "hang" {
						if fn := mainThread(app, f.str("text")); fn != "" {
							what += "; its thread was in " + fn
						}
						break
					}
				}
				add(1, s, dir+"stacks.txt", "%s", what)
			case e.Msg == "window answers again", quiet[e.Msg]:
			case e.failed() && !told:
				add(2, s, where, "%s, and no message was shown to the user", effect(e))
			case e.failed():
				add(3, s, where, "%s", effect(e))
			case e.Msg == "message":
				add(5, s, where, "%s", effect(e))
			}
		}
		if i == 0 {
			continue
		}
		if strings.Contains(s.Did, "command ") || strings.HasPrefix(s.Did, "left click on \"") {
			if len(s.Effects()) == 0 && s.same && pictured(s) {
				add(4, s, dir, "%s: nothing changed on the screen and nothing was logged", s.Did)
			}
		}
		if s.Did == steps[i-1].Did && s.Time.Sub(steps[i-1].Time) < 5*time.Second {
			repeat++
		} else {
			repeat = 1
		}
		if repeat == 3 && !strings.HasPrefix(s.Did, "scroll") {
			add(4, s, "timeline.md", "%s: done three times or more in a row", s.Did)
		}
	}
	slices.SortStableFunc(list, func(a, b Anomaly) int { return a.rank - b.rank })
	// The same in more steps is one line.
	var out []Anomaly
	for _, a := range list {
		i := slices.IndexFunc(out, func(b Anomaly) bool { return b.What == a.What })
		if i < 0 {
			out = append(out, a)
		} else if !slices.Contains(out[i].Also, a.Step) && out[i].Step != a.Step {
			out[i].Also = append(out[i].Also, a.Step)
		}
	}
	return out
}

// pictured reports whether the pictures can tell that nothing changed.
func pictured(s Step) bool {
	return slices.ContainsFunc(s.Events, func(e Event) bool { return e.Msg == "picture" }) &&
		!slices.ContainsFunc(s.Events, func(e Event) bool { return e.Msg == "no picture" })
}

// place is where in the source of the program an event was logged.
func place(app string, e Event) string {
	_, rel, ok := strings.Cut(filepath.ToSlash(e.Source.File), "/"+app+"/")
	if !ok || strings.HasPrefix(rel, "internal/diag/") {
		return ""
	}
	return fmt.Sprintf("%s:%d", rel, e.Source.Line)
}

// mainThread tells where the thread of the window is: goroutine 1.
func mainThread(app, stacks string) string {
	_, rest, ok := strings.Cut(stacks, "goroutine 1 ")
	if !ok {
		return ""
	}
	return calls(app, rest)
}

// calls lists the functions of the program itself in the first goroutine of
// a stack trace, the innermost first.
func calls(app, stack string) string {
	const most = 7
	var list []string
	stack, _, _ = strings.Cut(stack, "\n\n")
	lines := strings.Split(stack, "\n")
	for i, l := range lines {
		_, fn, ok := strings.Cut(l, "/"+app+"/")
		if !ok || strings.HasPrefix(l, "\t") || strings.Contains(l, "/internal/diag") || i+1 >= len(lines) {
			continue
		}
		if j := strings.LastIndex(fn, "("); j > 0 {
			fn = fn[:j]
		}
		file, _, _ := strings.Cut(strings.TrimSpace(lines[i+1]), " ")
		if _, rel, ok := strings.Cut(filepath.ToSlash(file), "/"+app+"/"); ok {
			file = rel
		}
		if list = append(list, fn+" ("+file+")"); len(list) == most {
			break
		}
	}
	return strings.Join(list, ", called by ")
}
