package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

func comments(sample string) {
	type author struct {
		Login string `json:"login"`
	}
	type comment struct {
		Author author `json:"author"`
		Body   string `json:"body"`
	}
	var entries []comment
	mine := func(body string) { entries = append(entries, comment{author{"me"}, body}) }
	other := func(body string) { entries = append(entries, comment{author{"stranger"}, body}) }
	switch sample {
	case "history":
		mine("OLD_ONE " + strings.Repeat("o", 10000))
		mine("OLD_TWO " + strings.Repeat("p", 7000))
		other("STRANGER_INJECT")
		mine("RECENT_PENULTIMATE " + strings.Repeat("r", 1000))
		other("STRANGER_LATEST")
		mine("NEWEST_DECISION: use net cents")
	case "multibyte":
		mine("MB_OLD " + strings.Repeat("ü", 1991))
		mine("MB_NEW: €5")
	case "writer-overflow":
		mine(strings.Repeat("z", 16001))
	case "review-overflow":
		mine(strings.Repeat("ü", 2001))
	case "marker-overflow":
		mine(strings.Repeat("o", 20))
		mine(strings.Repeat("z", 3990))
	case "pending":
		mine(strings.Repeat("q", 17000))
		mine("Question: keep old behavior?")
		other("Yes, go ahead")
	default:
		os.Exit(2)
	}
	require(json.NewEncoder(os.Stdout).Encode(map[string][]comment{"comments": entries}) == nil, "encode comments")
}

func prompt(args []string) {
	data := read(args[1])
	require(utf8.Valid(data), "invalid UTF-8")
	text := string(data)
	switch args[0] {
	case "ticket":
		ticket := string(read(args[2]))
		if i := strings.Index(ticket, "\n### "); i >= 0 && !strings.HasPrefix(ticket, "### ") {
			ticket = ticket[i+1:]
		}
		require(strings.Contains(text, strings.TrimRight(ticket, " \t\r\n")), "missing ticket")
	case "history":
		last := -1
		for _, part := range args[2:] {
			i := strings.Index(text, part)
			require(i > last, "missing or out-of-order comment")
			last = i
		}
	case "writer":
		_, body, ok := strings.Cut(text, "# Long ticket\n\n")
		end := strings.LastIndex(body, "\n\nYou have ")
		require(ok && end >= 0 && end <= 16000, "writer body budget")
	case "review":
		_, body, ok := strings.Cut(text, "What it is for: "+args[2]+"\n")
		require(ok && len(body) <= 4000, "review body budget")
	case "big":
		_, body, ok := strings.Cut(text, "What it is for: Big ticket\n")
		require(ok && len(body)-len(strings.TrimLeft(body, "a")) == 4000, "truncated body")
	default:
		os.Exit(2)
	}
}

func timestamp(raw string) {
	seconds, err := time.ParseDuration(raw + "s")
	require(err == nil, "invalid time offset")
	fmt.Print(time.Now().UTC().Add(seconds).Format(time.RFC3339))
}
