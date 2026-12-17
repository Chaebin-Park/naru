package cli

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
)

func TestTeamCI(t *testing.T) {
	runReleaseTests(t, "test_team_ci.py")
}

// These exact workflows ran in the acceptance repository. Review both privilege
// boundaries and repeat the PR fixtures before accepting a new workflow digest.
func TestTeamCIWorkflow(t *testing.T) {
	for file, want := range map[string]string{
		"naru-team.yml":     "11f76b4a29ff62c2cbbcc6957acda2319e7a68036ea354bf41cd7433d9841ed2",
		"naru-decision.yml": "da3c9a5332d57ed4fb0d52c0a57e06cbc31d10f71ec1d4365124403ad05fba74",
	} {
		// #nosec G304 -- Fixed repository-owned workflow fixtures.
		data, err := os.ReadFile("../../examples/team-ci/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
			t.Fatalf("%s differs from the accepted team CI workflow", file)
		}
	}
}
