package main

import (
	"fmt"
	"strings"
)

func logSample(name string) {
	lines := func(label, fill string, width, count int) {
		for i := 1; i <= count; i++ {
			fmt.Printf("%s %d %s\n", label, i, strings.Repeat(fill, width))
		}
	}
	switch name {
	case "tail":
		lines("line", "x", 110, 99)
		fmt.Print("very last line\n")
	case "assertion":
		fmt.Print("setup ok\nFAIL  first_assertion: expected 200 got 500\n  detail line\n")
		lines("teardown", "t", 110, 90)
		fmt.Print("final diagnostic: 1 failed\n")
	case "long-line":
		fmt.Print("FAIL: single_line_assertion ", strings.Repeat("x", 9500), " single_line_end")
	case "unicode":
		fmt.Print("FAIL  utf8_assertion: üñîçødé\n")
		fmt.Print(strings.Repeat(strings.Repeat("€", 40)+"\n", 90))
		fmt.Print("utf8 final: 日本語\n")
	case "exception":
		fmt.Print("installing NoException helper\ncompiling HttpException.java\n")
		lines("setup", "s", 110, 65)
		fmt.Print("FAIL  real_bug: expected 1 got 2\n")
		lines("teardown", "t", 110, 90)
		fmt.Print("final_diag\n")
	case "node":
		fmt.Print("✖ node_test_failure (1.2ms)\n")
		lines("teardown", "t", 110, 90)
		fmt.Print("node final diag\n")
	case "assertion-error":
		fmt.Print("AssertionError: expected 0 errors got 1\n")
		lines("teardown", "t", 110, 90)
		fmt.Print("assert final diag\n")
	case "go":
		fmt.Print("--- FAIL: test handles no errors (0.01s)\n")
		lines("teardown", "t", 110, 90)
		fmt.Print("go final diag\n")
	case "lint-red":
		fmt.Print("{", strings.Repeat("x", 22000), " REAL_BUG 1}\nred: lint\n")
	case "lint-fail":
		fmt.Print("{", strings.Repeat("x", 22000), " REAL_BUG 1}\nFAIL lint\n")
	case "java":
		fmt.Print("Cart.java:14: error: cannot find REAL_BUG\n")
		lines("w", "w", 110, 90)
		fmt.Print("FAILURE: Build failed with an exception.\n")
	case "middle":
		lines("s", "s", 236, 2)
		fmt.Print(strings.Repeat("y", 2300), " AssertionError: REAL_BUG\n")
		lines("t", "t", 110, 90)
	case "fatal":
		fmt.Print("fatal: No names found, cannot describe anything.\n")
		lines("a", "a", 110, 90)
		fmt.Print("src/a.ts: REAL_BUG 2\n")
		lines("b", "b", 110, 40)
	case "eslint":
		for i := 1; i <= 200; i++ {
			fmt.Printf("%d:5  error  Unexpected any, use a type that says more about it\n", i)
		}
		fmt.Print("\n✖ 200 problems (200 errors, 0 warnings)\n")
	case "summary":
		fmt.Print("test_x ... ok (ValueError: bad)\nError: 0, Warning: 2\nhandles Exception: ok\n")
		lines("p", "p", 110, 60)
		fmt.Print("FAIL  real_bug: expected 1 got 2\n")
		lines("t", "t", 110, 90)
	case "speed":
		fmt.Print(strings.Repeat("a.b.c.", 20000), "\n", strings.Repeat("assertion x ", 6000), "\nend\n")
	case "hang":
		fmt.Print("FAIL  before_hang: assertion failed\n")
		lines("teardown", "t", 110, 90)
		fmt.Print("waiting before hang\n")
	default:
		panic("unknown log sample")
	}
}
