#!/bin/bash
#
# go install github.com/tc-hib/go-winres@latest
# sudo apt install wine
#
# Cross compiles bugs4win.exe for Windows and runs it with Wine:
#
#   ./run.sh
#
# The icon appears in the system tray of the desktop, or in a small window
# of its own when the desktop has none. Wine keeps its own %APPDATA%: the
# settings and the sign-in are stored in
# ~/.wine/drive_c/users/$USER/AppData/Roaming/bugs4win and the saved crashes
# in ~/.wine/drive_c/users/$USER/AppData/Local/bugs4win/crashes.
#
# Arguments are passed on, for example:
#
#   ./run.sh --report note4win --version 0.1.12
#   ./run.sh --demo     # a made up report, for screenshots
#
# Set BUGS4WIN_CLIENT_ID to try another GitHub App than the one in
# internal/github/github.go.
set -e
cd "$(dirname "$0")"

# Check the dependencies.
missing=
command -v go >/dev/null || missing="$missing go"
command -v wine >/dev/null || missing="$missing wine"
winres=$(command -v go-winres || echo ~/go/bin/go-winres)
[ -x "$winres" ] || missing="$missing go-winres"
if [ -n "$missing" ]; then
	echo "missing:$missing" >&2
	echo "install with: sudo apt install golang wine" >&2
	echo "              go install github.com/tc-hib/go-winres@latest" >&2
	exit 1
fi

# Build the exe with icons, manifest and version info.
"$winres" make --arch amd64 --out cmd/bugs4win/rsrc
ldflags="-H windowsgui"
if [ -n "$BUGS4WIN_CLIENT_ID" ]; then
	ldflags="$ldflags -X github.com/maussoft/bugs4win/internal/github.ClientID=$BUGS4WIN_CLIENT_ID"
fi
GOOS=windows GOARCH=amd64 go build -ldflags="$ldflags" -o bugs4win.exe ./cmd/bugs4win

# Run it.
exec wine bugs4win.exe "$@"
