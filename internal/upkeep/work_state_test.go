package upkeep

import "testing"

func TestWorkStatePathForTicket(t *testing.T) {
	if WorkStatePathFor("repo", "ticket", 42) != "repo.ticket-42.leftlane-state" {
		t.Fatal("ticket key missing")
	}
}
