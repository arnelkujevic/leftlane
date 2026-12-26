use strict;
use warnings;
use Test::More tests => 3;
use FindBin;
use lib "$FindBin::Bin/../lib";
use Loans;
use Money;

is(Loans::fee('2026-04-02', '2026-04-05'), 150, 'three days late');
is(Loans::owed('2026-04-05', { title => 'Emma' }), 0, 'a book that is here costs nothing');
is(Money::show(1205), '12,05', 'money');
