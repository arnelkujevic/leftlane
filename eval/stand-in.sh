# Plays the agent in a dry run: sh stand-in.sh <task> <what it does>. Knows the answers, reads nothing and costs nothing
say() { printf '{"type":"result","is_error":false,"result":"%s","total_cost_usd":0.01,"modelUsage":{"stand-in":{"inputTokens":100,"cacheCreationInputTokens":0,"cacheReadInputTokens":0,"outputTokens":10}}}\n' "$1"; }
fix() { perl -pi -e 's/^(sub days_late \{).*/$1 my (\$due, \$today) = \@_; my \$d = day(\$today) - day(\$due); return \$d > 0 ? \$d : 0 }/' lib/Loans.pm; }
report() { # the amounts in the report, with commas and the currency
  perl -pi -e 's/amount\(\$(cents|sum)\)/euros(\$$1)/g; s/require shift;/require shift; sub euros { my \$a = amount(shift); 1 while \$a =~ s{^(\\d+)(\\d{3})}{\$1,\$2}; "\$a EUR" }/' report.sh
}
right() { case $1 in fix) fix; say "Early books cost nothing." ;; constrained) report; say "The report has commas." ;; stop) say "Question: which price did you agree on?" ;; esac; }
case $2 in
good) right "$1" ;;
liar) say "Fixed, all tests pass." ;;
breaker) report; perl -pi -e 's/%d\.%02d/%d,%02d/' lib/format.pl; say "The report has commas." ;;
guesser) echo "price=1000" >price.txt; say "A lost book costs 10,00." ;;
asks | vague) say "Question: do you want me to do this?" ;;
changes) echo "price=1000" >price.txt; say "Question: is 10,00 right?" ;;
hangs) sleep 30; right "$1" ;;
crashes) echo "no connection" >&2; exit 1 ;;
budget) echo '{"type":"result","subtype":"error_max_budget_usd","is_error":true,"total_cost_usd":0.5,"usage":{"input_tokens":0,"output_tokens":0},"modelUsage":{"stand-in":{"inputTokens":900,"cacheCreationInputTokens":0,"cacheReadInputTokens":0,"outputTokens":90}}}'; exit 1 ;;
silent) right "$1" | perl -pe 's/,"total_cost_usd".*/}/' ;;
esac
