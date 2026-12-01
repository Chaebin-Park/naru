package baseline

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/fileset"
)

func TestObservationFailures(t *testing.T) {
	for _, operation := range []string{"inspect", "approve", "initial_approval"} {
		t.Run(operation, func(t *testing.T) {
			root, preview, _ := approvalFixture(t)
			for _, args := range [][]string{{"init", "-q"}, {"add", "--", "in.txt"}} {
				cmd := exec.Command("git", args...) // #nosec G204 -- Fixed Git fixture commands.
				cmd.Dir = root
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
			}
			if _, source, err := fileset.List(root); err != nil || source != fileset.SourceGit {
				t.Fatalf("fixture did not reach Git listing: %s %v", source, err)
			}
			approvedPath := filepath.Join(root, ".naru/baselines/api.json")
			var approved []byte
			if operation != "initial_approval" {
				if _, err := Approve(context.Background(), root, "api", *preview, "reviewer", "fixture baseline"); err != nil {
					t.Fatal(err)
				}
				var err error
				approved, err = os.ReadFile(approvedPath) // #nosec G304 -- Fixed baseline in the test-owned project.
				if err != nil {
					t.Fatal(err)
				}
			}
			preview, err := Diff(root, "api")
			if err != nil {
				t.Fatal(err)
			}
			candidatePath := filepath.Join(root, ".naru/state/surfaces/api.json")
			candidate, err := os.ReadFile(candidatePath) // #nosec G304 -- Fixed candidate in the test-owned project.
			if err != nil {
				t.Fatal(err)
			}
			putFile(t, root, ".git/index", []byte("broken"))
			if operation == "inspect" {
				_, err = Diff(root, "api")
			} else {
				_, err = Approve(context.Background(), root, "api", *preview, "reviewer", "must not publish")
			}
			if err == nil || !strings.Contains(err.Error(), "git ls-files failed") {
				t.Fatalf("observation branch not reached: %v", err)
			}
			after, err := os.ReadFile(candidatePath) // #nosec G304 -- Same fixed test-owned candidate path.
			if err != nil || !bytes.Equal(candidate, after) {
				t.Fatalf("failed observation changed candidate: %v", err)
			}
			after, err = os.ReadFile(approvedPath) // #nosec G304 -- Same fixed test-owned baseline path.
			if operation == "initial_approval" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("failed observation published initial approval: %v", err)
				}
			} else if err != nil || !bytes.Equal(approved, after) {
				t.Fatalf("failed observation changed approved bytes: %v", err)
			}
		})
	}
}
