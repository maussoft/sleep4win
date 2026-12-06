#!/bin/bash
#
# go install github.com/tc-hib/go-winres@latest
# sudo apt install wine
#
# Cross compiles sleep4win.exe for Windows and runs it with Wine:
#
#   ./run.sh
#   ./run.sh --demo     made-up data, for a look at the window
#
# Wine has no power plans, power requests or GPU counters to speak of, so
# most of the window is empty there; --demo fills it. The settings are
# stored in ~/.wine/drive_c/users/$USER/AppData/Roaming/sleep4win.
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
"$winres" make --arch amd64 --out cmd/sleep4win/rsrc
GOOS=windows GOARCH=amd64 go build -ldflags="-H windowsgui" -o sleep4win.exe ./cmd/sleep4win

# Run it.
exec wine sleep4win.exe "$@"
