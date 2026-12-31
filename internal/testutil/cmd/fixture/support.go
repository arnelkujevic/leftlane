package main

import (
	"fmt"
	"os"
)

func require(ok bool, detail string) {
	if !ok {
		fmt.Fprintln(os.Stderr, "WRONG", detail)
		os.Exit(1)
	}
}

func read(path string) []byte {
	data, err := os.ReadFile(path)
	require(err == nil, "read "+path)
	return data
}
