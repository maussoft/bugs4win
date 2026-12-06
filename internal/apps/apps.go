// Package apps knows the programs of the 4win series and finds the ones
// that are installed or running on this computer. Finding them only reads
// the registry and the process list; nothing is sent anywhere.
package apps

import (
	"slices"
	"strings"
)

// Owner is the GitHub account of the series.
const Owner = "maussoft"

// Known are the programs with a public repository and issues, so that a
// report can be made also when the program is not installed (for example
// because it does not install).
var Known = []string{
	"bugs4win", "calc4win", "cards4win", "mine4win", "note4win", "otp4win",
	"paint4win", "pdf4win", "photo4win", "psr4win", "scan4win", "scp4win",
	"sfw4win", "snip4win", "srdp4win", "ssha4win", "word4win",
}

// App is a program of the series.
type App struct {
	Name    string // note4win, also the repository
	Version string // "0.1.12", or "" when not found
	Exe     string // path of the exe, or ""
	Running bool
}

// Label is how the app is shown in a menu or list.
func (a App) Label() string {
	s := a.Name
	if a.Version != "" {
		s += " " + a.Version
	}
	if a.Running {
		s += " (running)"
	}
	return s
}

// IsSeries reports whether a name looks like a program of the series.
func IsSeries(name string) bool {
	base, ok := strings.CutSuffix(name, "4win")
	if !ok || base == "" || len(name) > 64 {
		return false
	}
	for _, r := range base {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// Merge combines the known programs with what was found: every known one,
// and every found one of the series, sorted by name. What was found wins.
func Merge(found []App) []App {
	byName := map[string]App{}
	for _, n := range Known {
		byName[n] = App{Name: n}
	}
	for _, a := range found {
		if !IsSeries(a.Name) {
			continue
		}
		old := byName[a.Name]
		if a.Version == "" {
			a.Version = old.Version
		}
		if a.Exe == "" {
			a.Exe = old.Exe
		}
		a.Running = a.Running || old.Running
		byName[a.Name] = a
	}
	list := make([]App, 0, len(byName))
	for _, a := range byName {
		list = append(list, a)
	}
	slices.SortFunc(list, func(a, b App) int { return strings.Compare(a.Name, b.Name) })
	return list
}

// Present returns the apps that are installed or running.
func Present(list []App) []App {
	var out []App
	for _, a := range list {
		if a.Exe != "" || a.Running {
			out = append(out, a)
		}
	}
	return out
}

// Find returns the app with a name.
func Find(list []App, name string) (App, bool) {
	i := slices.IndexFunc(list, func(a App) bool { return a.Name == name })
	if i < 0 {
		return App{}, false
	}
	return list[i], true
}

// IssuesURL is the issues page of an app.
func IssuesURL(name string) string {
	return "https://github.com/" + Owner + "/" + name + "/issues"
}

// MyIssuesURL lists the issues the signed-in user opened in the series.
const MyIssuesURL = "https://github.com/issues?q=is%3Aissue+author%3A%40me+org%3A" + Owner
