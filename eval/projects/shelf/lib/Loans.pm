package Loans;
use strict;
use warnings;
use Time::Local;

# Cents for each day that a book is late
our $fee_per_day = 50;

sub day { my ($y, $m, $d) = split /-/, shift; return timegm(0, 0, 0, $d, $m - 1, $y) / 86400 }

sub days_late { my ($due, $today) = @_; return day($today) - day($due) }

sub fee { my ($due, $today) = @_; return days_late($due, $today) * $fee_per_day }

# What everybody owes together. A book that is here has no due date
sub owed {
    my ($today, @books) = @_;
    my $sum = 0;
    $sum += fee($_->{due}, $today) for grep { $_->{due} } @books;
    return $sum;
}
1;
