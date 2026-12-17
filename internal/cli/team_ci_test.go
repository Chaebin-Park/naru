package cli

import "testing"

func TestTeamCI(t *testing.T) {
	runReleaseTests(t, "test_team_ci.py")
}
