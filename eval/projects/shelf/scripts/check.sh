#!/bin/sh
cd "$(dirname "$0")/.." || exit 1
for t in t/*.t; do perl "$t" || exit 1; done
