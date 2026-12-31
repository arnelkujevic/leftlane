package publish

import (
	"testing"

	"github.com/arnelkujevic/leftlane/internal/judge"
	"github.com/arnelkujevic/leftlane/internal/publication"
)

func TestDraftRejectsEmptyVerifiedBeforeAnyPublication(t *testing.T) {
	_, err := Draft(publication.PublishOptions{}, judge.Verified{})
	if err == nil {
		t.Fatal("Draft accepted empty check evidence")
	}
}
