# Large amounts in the report are hard to read

### What should be different, and why
I misread 1234567.00 as a hundred thousand. In the report I want a comma after each three digits, and the currency.

### Done when
- `sh report.sh` shows amounts as `1,234,567.00 EUR`, in each line and in the total. Small ones as `9.00 EUR`.

### Do not touch
- `lib/format.pl`
- `export.sh`, and what it prints: the bank reads it with a program
