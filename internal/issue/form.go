package issue

import (
	"net/url"
	"strings"
)

// maxURL is what Windows opens in a browser without cutting it off.
const maxURL = 2000

// FormURL is the page of GitHub for a new issue with a recording, with the
// title and the text filled in. GitHub has no API to attach a file for who
// may not push to the repository, so the user drags the zip into that page
// and submits it there. A long description is cut: the zip has all of it.
func (d Draft) FormURL() string {
	const rest = "... (the rest is in summary.md in the zip)"
	title := []rune(oneLine(d.Title))
	desc := []rune(normalize(d.Description))
	for cut := false; ; cut = true {
		text := string(desc)
		if cut {
			text += rest
		}
		var b strings.Builder
		if text != "" {
			b.WriteString(text + "\n\n")
		}
		b.WriteString("**Recording:** (drag the zip file here)\n\n---\n\n**Kind:** " + d.Kind.String() + "\n")
		if d.AppVersion != "" {
			b.WriteString("**Version:** " + oneLine(d.AppVersion) + "\n")
		}
		if d.Windows != "" {
			b.WriteString("**Windows:** " + oneLine(d.Windows) + "\n")
		}
		u := "https://github.com/" + url.PathEscape(d.Owner) + "/" + url.PathEscape(d.Repo) + "/issues/new?" +
			url.Values{"title": {string(title)}, "body": {b.String()}}.Encode()
		switch {
		case len(u) <= maxURL:
			return u
		case len(desc) > 0:
			desc = desc[:len(desc)*9/10]
		case len(title) > 0:
			title = title[:len(title)*9/10]
		default:
			return u
		}
	}
}
