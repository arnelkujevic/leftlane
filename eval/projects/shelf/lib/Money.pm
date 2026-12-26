package Money;
use strict;
use warnings;

# Cents as euros
sub show { my $s = sprintf '%.2f', shift() / 100; $s =~ s/\./,/; return $s }
1;
