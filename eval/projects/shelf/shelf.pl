use strict;
use warnings;
use FindBin;
use lib "$FindBin::Bin/lib";
use Loans;
use Money;

my ($command, @args) = @ARGV;
if (($command // '') eq 'return' && @args == 2) {
    print 'to pay: ', Money::show(Loans::fee(@args)), "\n";
} elsif (($command // '') eq 'owed' && @args == 2) {
    open my $in, '<', $args[0] or die "$args[0]: $!\n";
    my @books = map { chomp; my ($title, $due) = split /;/; { title => $title, due => $due } } <$in>;
    print 'owed: ', Money::show(Loans::owed($args[1], @books)), "\n";
} else {
    die "usage: shelf.pl return <due> <today> | owed <file> <today>\n";
}
