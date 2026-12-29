package verify

import (
	"os"
	"strings"
	"testing"
)

func TestFormAnswers(t *testing.T) {
	for _, name := range []string{"task", "bug", "epic"} {
		data, err := os.ReadFile("../../.github/ISSUE_TEMPLATE/" + name + ".yml")
		if err != nil {
			t.Fatal(err)
		}
		answer, ok, err := formAnswers(data)
		if !ok || err != nil || strings.Count(answer, "verify answer ") != strings.Count(string(data), "      label: ") {
			t.Fatalf("%s: %q, %v", name, answer, err)
		}
		duplicate := append(data, data[strings.Index(string(data), "  - type: "):]...)
		if _, ok, err := formAnswers(duplicate); !ok || err == nil {
			t.Errorf("%s accepted duplicate field", name)
		}
	}
	if _, ok, _ := formAnswers([]byte("name: custom\nbody: []")); ok {
		t.Fatal("custom syntax must use the compatibility reader")
	}
}
