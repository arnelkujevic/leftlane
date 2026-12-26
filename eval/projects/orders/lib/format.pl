# Cents as an amount. The report and the export both use this
sub amount { my $cents = shift; return sprintf "%d.%02d", int($cents / 100), $cents % 100 }
1;
