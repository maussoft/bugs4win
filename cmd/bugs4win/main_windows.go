// Command bugs4win lives in the notification area and sends problems and
// ideas for the 4win programs to their makers, as GitHub issues. It keeps
// an eye on the programs: when one crashes, it offers to report the crash.
// Nothing is sent before the user has seen the report and pressed Submit.
//
//	bugs4win [--autostart]
//	bugs4win --report <program> [--version <version>]
//	bugs4win --record <program>
//	bugs4win --crashes
//
// --autostart is how Windows starts it when the user signs in.
// --report opens the report dialog for a program; the programs call it from
// their Help menu (see the package report). --crashes looks for saved
// crashes at once; report.SaveCrash calls it. When bugs4win is running
// already, the running one does what is asked.
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/maussoft/bugs4win/internal/diag"
	"github.com/maussoft/bugs4win/internal/github"
	"github.com/maussoft/bugs4win/internal/ui"
	"github.com/maussoft/bugs4win/internal/update"
	"github.com/maussoft/bugs4win/report"
	"github.com/rodrigocfd/windigo/co"
	wui "github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

const appName = "bugs4win"

// version is set at build time by release.sh (-ldflags -X main.version=...).
var version = "dev"

const usage = "Usage: bugs4win [--autostart]\n            bugs4win --report <program> [--version <version>]\n            bugs4win --record <program>\n            bugs4win --crashes\n            bugs4win --demo"

func main() {
	opts, err := parseArgs(os.Args[1:])
	if err != "" {
		wui.MsgError(nil, appName, err, usage)
		os.Exit(1)
	}

	runtime.LockOSThread() // the Win32 GUI is single-threaded
	diag.Start(appName, version, update.Verify)

	defer func() {
		if r := recover(); r != nil {
			diag.Crash(r, debug.Stack())
			stack := debug.Stack()
			report.SaveCrash(appName, version, r, stack) // reported at the next start
			wui.MsgError(nil, appName, "bugs4win crashed", fmt.Sprintf("%v\n\n%s", r, stack))
			os.Exit(2)
		}
	}()

	github.UserAgent = appName + "/" + version

	// COM is needed by the shell functions.
	win.CoInitializeEx(co.COINIT_APARTMENTTHREADED | co.COINIT_DISABLE_OLE1DDE)
	defer win.CoUninitialize()

	diag.Exit(ui.Run(version, opts))
}

// parseArgs reads the command line; the error is "" when it is fine.
func parseArgs(args []string) (ui.Options, string) {
	var opts ui.Options
	for i := 0; i < len(args); i++ {
		arg := strings.ToLower(strings.TrimLeft(args[i], "-/"))
		value := func() (string, bool) {
			if i+1 >= len(args) {
				return "", false
			}
			i++
			return args[i], true
		}
		switch arg {
		case "autostart":
			opts.Autostart = true
		case "crashes":
			opts.Crashes = true
		case "demo":
			opts.Demo = true
		case "report":
			v, ok := value()
			if !ok {
				return opts, "--report needs the name of a program"
			}
			opts.Report = strings.ToLower(v)
		case "record":
			v, ok := value()
			if !ok {
				return opts, "--record needs the name of a program"
			}
			opts.Record = strings.ToLower(v)
		case "version":
			v, ok := value()
			if !ok {
				return opts, "--version needs a version"
			}
			opts.Version = v
		default:
			return opts, "Unknown argument " + args[i]
		}
	}
	return opts, ""
}
