// Package publish accepts only judge evidence at the draft-creation boundary.
package publish

import (
	"fmt"

	"github.com/arnelkujevic/leftlane/internal/judge"
	"github.com/arnelkujevic/leftlane/internal/publication"
)

// Draft creates or reconciles one draft for the exact checked candidate.
func Draft(opts publication.PublishOptions, verified judge.Verified) (publication.PublishResult, error) {
	if !verified.Valid() {
		return publication.PublishResult{}, fmt.Errorf("verified check result required before publication")
	}
	opts.Verified = verified
	return publication.Publish(opts)
}
