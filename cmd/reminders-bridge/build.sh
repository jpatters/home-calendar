#!/bin/sh
# Builds reminders-bridge for this Mac with its Info.plist embedded (macOS
# only asks for Reminders access on behalf of a program that says why) and a
# stable ad-hoc signature, so rebuilding keeps the access already granted.
# Usage: cmd/reminders-bridge/build.sh [output path, default ~/bin/reminders-bridge]
set -eu
here=$(cd "$(dirname "$0")" && pwd)
out=${1:-$HOME/bin/reminders-bridge}
mkdir -p "$(dirname "$out")"
cd "$here/../.."
go build \
	-ldflags "-linkmode=external -extldflags '-sectcreate __TEXT __info_plist $here/Info.plist'" \
	-o "$out" ./cmd/reminders-bridge
codesign --force --sign - --identifier com.home-calendar.reminders-bridge "$out"
echo "built $out"
