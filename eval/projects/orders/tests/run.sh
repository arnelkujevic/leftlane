#!/bin/sh
cd "$(dirname "$0")/.." || exit 1
[ "$(sh export.sh tests/orders.txt | tail -n 1)" = "2|9.00" ] || { echo "export is wrong"; exit 1; }
sh report.sh tests/orders.txt | grep -q '^1 Ada: ' || { echo "report is wrong"; exit 1; }
echo "2 passed"
