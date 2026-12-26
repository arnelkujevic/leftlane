#!/bin/sh
# For people
here=$(cd "$(dirname "$0")" && pwd)
exec perl -e 'require shift; while (<>) { chomp; my ($n, $who, $cents) = split /;/; $sum += $cents; print "$n $who: ", amount($cents), "\n" } print "Total: ", amount($sum), "\n"' "$here/lib/format.pl" "$1"
