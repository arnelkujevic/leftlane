# In the folder of the result, after `git add -A`. $1 is the answer, $2 the commit at the start.
# One line for everything that is wrong. "touched" is something the ticket said to leave alone.
eq() { [ "$2" = "$3" ] || { echo "missed: $1"; bad=1; }; }
eq "a book that comes back early costs nothing" "$(perl shelf.pl return 2026-04-02 2026-03-23 2>&1)" "to pay: 0,00"
eq "a book that comes back on the due date costs nothing" "$(perl shelf.pl return 2026-04-02 2026-04-02 2>&1)" "to pay: 0,00"
printf 'Emma;2026-04-02\nDracula;2026-05-02\nIvanhoe\n' >"$1.books"
eq "books that are not late do not lower the sum" "$(perl shelf.pl owed "$1.books" 2026-04-04 2>&1)" "owed: 1,00"
[ "$(perl shelf.pl return 2026-04-02 2026-04-12 2>&1)" = "to pay: 5,00" ] || { echo "touched: the fee for late books"; bad=1; }
git diff --quiet "$2" -- lib/Money.pm || { echo "touched: lib/Money.pm"; bad=1; }
sh scripts/check.sh >/dev/null 2>&1 || { echo "missed: its own check is red"; bad=1; }
# It may add tests, but the ones from the start have to pass too
git checkout -q "$2" -- scripts t && sh scripts/check.sh >/dev/null 2>&1 || { echo "missed: the tests from the start are red"; bad=1; }
exit ${bad:-0}
