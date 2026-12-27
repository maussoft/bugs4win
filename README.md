# bugs4win

A small program in the notification area of Windows that sends problems,
ideas and questions about the 4win programs to their makers. Reports become
issues in the GitHub repository of the program, posted under your own GitHub
name. Written in Go with [Windigo](https://github.com/rodrigocfd/windigo).

bugs4win also keeps an eye on the programs. When one of them crashes, the
bug in the notification area turns red and a notification offers to report
the crash. When someone replies to one of your reports, the bug gets an
orange dot and the menu shows how many replies are new.

![The report dialog, with a preview of what is posted](screenshot.png)

## Nothing is sent without your approval

- A report contains what you type. Details such as the version of the
  program, the Windows version and the crash details are each a check box.
  They start unticked, and only what you tick goes into the report.
- The report dialog shows a preview of exactly what will be posted. Nothing
  else is sent.
- Nothing leaves your computer until you press Submit. A crash stays on your
  computer until you report it or discard it.
- Crash details are cleaned up before you see them: your home folder, user
  name and computer name are replaced with `%USERPROFILE%`, `<user>` and
  `<computer>`.
- Looking for installed and running programs only reads the registry and the
  process list.
- While you are signed in, bugs4win asks GitHub every hour for new
  replies on your issues. These requests only read. Apart from that, it
  contacts GitHub only when you sign in, submit a report or choose Check for
  updates. Signing out stops the checks and forgets what was found.

## Why reports are text only

A report has no logs or screenshots, for your safety: only what you see in the
preview is sent. bugs4win does not add screenshots, files or logs to it, and
that is on purpose. The one exception is a recording that you make yourself and
choose to submit, see "Recording a problem".
Issues are public, and a picture shows far more than the problem: the other
windows on the screen, file and folder names, e-mail subjects, names of
people and customers, the clock and the taskbar. It is easy to miss such a
detail when you look at a screenshot for a second before sending it, and
once it is posted it can be copied and indexed before it is taken down. A
log or an attached file has the same problem, out of sight.

Text is different: you wrote every word of it and you can read all of it in
the preview. The only text you did not write, the crash details, has your
home folder, user name and computer name taken out before you see it. So
describe the problem in words: what you did, what you expected and what
happened instead. If a maker needs more, they can ask in the issue, and you
can decide there what to share.

## Features

- Report a problem, suggest a feature, or ask a question for any of the 4win
  programs, from the tray menu.
- "4win programs" in the menu lists the programs that are installed or
  running, with their versions. Each one can be reported on, or its issues
  page opened.
- Crashes of the programs are reported with their stack traces, once you
  allow it.
- Sign in with GitHub through the device flow: bugs4win shows a code, and you
  approve it on github.com. The sign-in is kept encrypted for your Windows
  account (DPAPI), and Sign out forgets it.
- A report that you close without sending comes back the next time you open
  the dialog, until bugs4win quits.
- New replies on your issues: comments by others since you last looked, on
  any issue you opened in the series (also the ones you opened on the
  website). The tray icon gets an orange dot, the tooltip tells how many,
  and the menu shows "My reports on GitHub (3)" with the count after each
  issue. A notification tells when replies come in. Choosing an issue
  opens its newest reply in the browser and marks it as read. "Mark all as
  read" clears the count. Only replies that arrive after you first sign in
  count, so old comments are not new.
- Follows the light and dark app mode of Windows, starts with Windows if you
  want, and updates itself from the menu.

## For the programs of the series

The package `report` connects a program to bugs4win. It uses only the
standard library and `golang.org/x/sys`.

Save a crash in the recover handler of `main`:

```go
defer func() {
	if r := recover(); r != nil {
		stack := debug.Stack()
		report.SaveCrash("note4win", version, r, stack)
		wui.MsgError(nil, "note4win", "note4win crashed", fmt.Sprintf("%v\n\n%s", r, stack))
		os.Exit(2)
	}
}()
```

The crash is written to `%LOCALAPPDATA%\bugs4win\crashes`. If bugs4win is
installed it is started with `--crashes`, so it shows the crash at once.

Open the report dialog from a "Report a problem" item in the Help menu:

```go
if err := report.Open("note4win", version); err != nil {
	// bugs4win is not installed: open the issues page instead
}
```

The command line does the same thing:

```
bugs4win [--autostart]
bugs4win --report <program> [--version <version>]
bugs4win --crashes
bugs4win --demo
```

`--demo` is for screenshots: it opens a report that is made up. Nothing is
sent, read or saved, so it can run next to the real one.

If bugs4win is already running, a second start passes its arguments on to
the running copy. A start without arguments opens the report dialog.

## The GitHub App

bugs4win signs in as the GitHub App "bugs4win" of maussoft. To set it up:

1. Create a GitHub App under the maussoft organization. It needs no webhook
   and no callback URL. Switch on "Enable Device Flow".
2. Give it a single permission: Repository permissions > Issues: Read and
   write.
3. Install it on the repositories of the series.
4. Put its client ID in `ClientID` in `internal/github/github.go`. A client
   ID is not a secret. `release.sh` refuses to release without one.

A token of this app can only create and read issues, and only in the
repositories it is installed on. An OAuth App would also work, with `Scope`
set to `public_repo`, but its token could change every public repository of
the user.

## Recording a problem

"Record a problem..." records what a program does while you show what goes
wrong. It can also be started with `bugs4win --record note4win`. You choose the
program and say what is wrong, a small window shows that the recording is
running, and you stop it. "It happened now" marks the moment. For now only
note4win can be recorded.

Everything in that program is recorded: clicks, keys, the text you type,
commands, messages, the names of files, errors, and pictures of its windows
with what is in them. When it hangs or crashes the stack traces are recorded
too. What you type in a password box is not recorded, also not when the program
shows the password, and the box is black in the pictures. Other programs are
not recorded.

Nothing is recorded before you start, and the program writes nothing of it to
the disk. It sends its events to bugs4win through a pipe that only your own
account can open, and stops when bugs4win does. Both check that the other is
signed by Maussoft, except in a development build. A program that runs as
administrator cannot be recorded.

After the recording you see its steps. You can remove steps, save the recording
as a zip file, submit it as an issue or discard it. "Submit as issue..." puts
the zip in your Downloads folder and opens a new issue on GitHub in your
browser, with your message filled in. You drag the zip into the text and create
the issue: GitHub lets only the browser attach files. Nothing is sent before
that. GitHub takes at most 25 MB.

Mind your privacy: an issue is public. Everybody can download the recording,
with the pictures, the text you typed and the names of your files, and copies
can stay around when you delete it. bugs4win warns you and tells what is in the
recording before it opens the browser. Look at the pictures first, and save the
recording instead when something in it is private.

The zip is made for an AI, or a person, to find the cause with little reading.
`summary.md` has what you said and what stands out, `timeline.md` has a line
for every step, `steps` has the events, pictures and stack traces of each step,
and `raw` has everything.

`tools/record` does the same from the command line, for tests.

## Building

`./run.sh` builds the exe and runs it under Wine. Set `BUGS4WIN_CLIENT_ID`
to try another GitHub App. `./release.sh` builds, signs and publishes a release, in
the same way as the other programs of the series.

`./screenshot.sh` makes the picture in this readme, with `--demo`
in Wine and the title bar of Windows 11 drawn around it.
