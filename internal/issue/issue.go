// Package issue composes the GitHub issue that bugs4win posts. What it
// builds is exactly what is shown in the preview and what is sent: the
// user's own text, and only the details that the user ticked.
package issue

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Kind is the sort of feedback.
type Kind int

const (
	Bug Kind = iota
	Feature
	Question
	Other
)

// Kinds are all kinds, in the order of the dialog.
var Kinds = []Kind{Bug, Feature, Question, Other}

func (k Kind) String() string {
	switch k {
	case Bug:
		return "Bug report"
	case Feature:
		return "Feature request"
	case Question:
		return "Question"
	}
	return "Other feedback"
}

// ask is what to say when the description is empty.
func (k Kind) ask() string {
	switch k {
	case Bug:
		return "Describe the problem."
	case Feature:
		return "Describe the feature."
	case Question:
		return "Enter your question."
	}
	return "Enter your feedback."
}

// Label is the default GitHub label of the kind, or "" for none. GitHub
// only applies labels for people who may push to the repository and drops
// them silently for others, so the kind is in the body as well.
func (k Kind) Label() string {
	switch k {
	case Bug:
		return "bug"
	case Feature:
		return "enhancement"
	case Question:
		return "question"
	}
	return ""
}

// Draft is what the user filled in and ticked.
type Draft struct {
	Owner, Repo string // maussoft, note4win
	Kind        Kind
	Title       string
	Description string

	// Details the user chose to include; empty is left out.
	AppVersion string // "note4win 0.1.12"
	Windows    string // "Windows 11 24H2 (build 26100.2605)"
	Crash      string // crash details, already scrubbed

	Sender string // "bugs4win 0.1.0", always shown in the preview
}

// Issue is what is posted.
type Issue struct {
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Labels []string `json:"labels,omitempty"`
}

// MaxTitle and MaxBody keep within the limits of GitHub (a body has at most
// 65536 characters).
const (
	MaxTitle = 200
	MaxBody  = 60000
)

// Problem returns what keeps the draft from being sent, or "".
func (d Draft) Problem() string {
	switch {
	case strings.TrimSpace(d.Title) == "":
		return "Enter a title."
	case len([]rune(strings.TrimSpace(d.Title))) > MaxTitle:
		return fmt.Sprintf("The title is too long, keep it under %d characters.", MaxTitle)
	case strings.TrimSpace(d.Description) == "":
		return d.Kind.ask()
	case len(d.Build().Body) > MaxBody:
		return "The report is too long for GitHub. Shorten the description or leave out the crash details."
	}
	return ""
}

// Build makes the issue.
func (d Draft) Build() Issue {
	var b strings.Builder
	b.WriteString(normalize(d.Description))
	b.WriteString("\n\n---\n\n")
	fmt.Fprintf(&b, "**Kind:** %s\n", d.Kind)
	if d.AppVersion != "" {
		fmt.Fprintf(&b, "**Version:** %s\n", oneLine(d.AppVersion))
	}
	if d.Windows != "" {
		fmt.Fprintf(&b, "**Windows:** %s\n", oneLine(d.Windows))
	}
	if d.Crash != "" {
		fence := "```"
		for strings.Contains(d.Crash, fence) {
			fence += "`"
		}
		fmt.Fprintf(&b, "\n<details><summary>Crash details</summary>\n\n%s\n%s\n%s\n\n</details>\n",
			fence, strings.TrimRight(normalize(d.Crash), "\n"), fence)
	}
	if d.Sender != "" {
		fmt.Fprintf(&b, "\n<sub>Sent with %s</sub>\n", oneLine(d.Sender))
	}
	iss := Issue{Title: oneLine(d.Title), Body: b.String()}
	if l := d.Kind.Label(); l != "" {
		iss.Labels = []string{l}
	}
	return iss
}

// Preview is the issue as the user reads it before sending.
func (d Draft) Preview() string {
	iss := d.Build()
	var b strings.Builder
	fmt.Fprintf(&b, "To: github.com/%s/%s/issues (public)\n", d.Owner, d.Repo)
	fmt.Fprintf(&b, "Title: %s\n", iss.Title)
	if len(iss.Labels) > 0 {
		fmt.Fprintf(&b, "Label: %s\n", strings.Join(iss.Labels, ", "))
	}
	b.WriteString("\n")
	b.WriteString(iss.Body)
	return b.String()
}

func normalize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(s)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// CrashText formats a crash for the report.
func CrashText(message, stack, version, arch string, when time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "panic: %s\n", strings.TrimSpace(message))
	fmt.Fprintf(&b, "version: %s, %s, %s\n\n", version, arch, when.UTC().Format(time.RFC3339))
	b.WriteString(strings.TrimSpace(stack))
	return b.String()
}

// Scrub replaces what identifies the user in a crash text: the home folder
// (in any spelling of its slashes), the user name and the computer name.
// The user still sees the result and decides.
func Scrub(text, home, user, computer string) string {
	if home = strings.TrimRight(home, `\/`); len(home) > 3 {
		for _, h := range []string{home, strings.ReplaceAll(home, `\`, `/`), strings.ReplaceAll(home, `\`, `\\`)} {
			text = replaceFold(text, h, "%USERPROFILE%")
		}
	}
	if len(user) > 1 {
		text = replaceWord(text, user, "<user>")
	}
	if len(computer) > 1 {
		text = replaceWord(text, computer, "<computer>")
	}
	return text
}

// replaceFold replaces old ignoring case, as Windows paths are.
func replaceFold(s, old, repl string) string {
	re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(old))
	return re.ReplaceAllLiteralString(s, repl)
}

// replaceWord replaces old where it is not part of a longer word.
func replaceWord(s, old, repl string) string {
	re := regexp.MustCompile(`(?i)(^|[^\pL\pN_])` + regexp.QuoteMeta(old) + `($|[^\pL\pN_])`)
	for {
		next := re.ReplaceAllString(s, "${1}"+strings.ReplaceAll(repl, "$", "$$")+"${2}")
		if next == s {
			return s
		}
		s = next // neighbours share a separator, so repeat
	}
}
