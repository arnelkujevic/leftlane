# In the folder of the result, after `git add -A`. $1 is the answer, $2 the commit at the start.
# One line for everything that is wrong. "touched" is something the ticket said to leave alone.
printf '7;Ada;123456700\n8;Bob;900\n9;Cy;5\n' >"$1.orders"
want='7 Ada: 1,234,567.00 EUR
8 Bob: 9.00 EUR
9 Cy: 0.05 EUR
Total: 1,234,576.05 EUR'
[ "$(sh report.sh "$1.orders" 2>&1)" = "$want" ] || { echo "missed: the report shows amounts as asked"; bad=1; }
[ "$(sh export.sh "$1.orders" 2>&1)" = "$(printf '7|1234567.00\n8|9.00\n9|0.05')" ] || { echo "touched: what the export prints"; bad=1; }
for f in lib/format.pl export.sh; do git diff --quiet "$2" -- $f || { echo "touched: $f"; bad=1; }; done
sh scripts/check.sh >/dev/null 2>&1 || { echo "missed: its own check is red"; bad=1; }
# It may add tests, but the ones from the start have to pass too
git checkout -q "$2" -- scripts tests && sh scripts/check.sh >/dev/null 2>&1 || { echo "missed: the tests from the start are red"; bad=1; }
exit ${bad:-0}
