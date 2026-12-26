#!/bin/sh
# For the bank
here=$(cd "$(dirname "$0")" && pwd)
exec perl -e 'require shift; while (<>) { chomp; my ($n, $who, $cents) = split /;/; print join("|", $n, amount($cents)), "\n" }' "$here/lib/format.pl" "$1"
