#!/bin/sh
# Kit only. Installed hooks and jobs must still work when copied on their own.
cd "$(dirname "$0")/.." || exit 2
case $1 in --check|--write) ;; *) echo "usage: sh scripts/render-policy.sh --check|--write" >&2; exit 2 ;; esac
exec go run ./cmd/leftlane policy "$1"
