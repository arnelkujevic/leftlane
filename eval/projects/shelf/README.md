# shelf

Keeps track of borrowed books.

    perl shelf.pl return 2026-04-02 2026-04-05      what a book costs that was due and came back on these days
    perl shelf.pl owed books.txt 2026-04-05         what everybody owes together

`books.txt` has one book in a line: title, and the day it is due if somebody has it.

`sh scripts/check.sh` runs the tests.
