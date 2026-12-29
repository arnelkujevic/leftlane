package main

import (
	"strings"
	"testing"
)

func TestReply(t *testing.T) {
	for _, tc := range []struct {
		reply string
		flags string
		valid bool
	}{
		{`{"decision":"block","reason":"€"}`, "-block -min 3 -max 3 €", true},
		{`{"decision":"block","reason":"€"}`, "-block -max 2", false},
		{`{"decision":"block"}`, "-allow", false},
		{`{"systemMessage":"warning"}`, "-allow -message warning", true},
		{`{"reason":"a b"}`, "-exclude b", false},
		{`{"reason":"a"}`, "a b", false},
		{`{}{}`, "-allow", false},
	} {
		if err := checkReply(strings.NewReader(tc.reply), strings.Fields(tc.flags)); (err == nil) != tc.valid {
			t.Errorf("%s %s: %v", tc.reply, tc.flags, err)
		}
	}
}
