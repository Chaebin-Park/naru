package policy

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/fileset"
)

func TestObservationFailures(t *testing.T) {
	for _, operation := range []string{"evaluate_source", "approve_source"} {
		t.Run(operation, func(t *testing.T) {
			root := policyProject(t, 1)
			for _, args := range [][]string{{"init", "-q"}, {"add", "--", "src/routes.go"}} {
				cmd := exec.Command("git", args...) // #nosec G204 -- Fixed Git fixture commands.
				cmd.Dir = root
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v: %s", args, err, out)
				}
			}
			if _, source, err := fileset.List(root); err != nil || source != fileset.SourceGit {
				t.Fatalf("fixture did not reach Git listing: %s %v", source, err)
			}
			policyBootstrap(t, root)
			policyWrite(t, root, "findings.json", policyOutput(t, 0))
			policyCheck(t, root)
			preview, err := Preview(root, "reduction")
			if err != nil {
				t.Fatal(err)
			}
			if report, err := Evaluate(root); err != nil || report.State != "resolved" {
				t.Fatalf("source was not passing: %+v %v", report, err)
			}
			idx, err := Load(root)
			if err != nil {
				t.Fatal(err)
			}
			paths := []string{baselinePath, candidatePath, ".naru/state/surfaces/policy-findings.json"}
			before := make([][]byte, len(paths))
			for i, path := range paths {
				before[i] = policyRead(t, root, path)
			}
			policyWrite(t, root, ".git/index", []byte("broken"))
			if operation == "evaluate_source" {
				_, err = Evaluate(root)
			} else {
				_, err = Approve(root, *preview, "reviewer", "must not publish", context.Background())
			}
			if err == nil || !strings.Contains(err.Error(), "git ls-files failed") {
				t.Fatalf("source observation branch not reached: %v", err)
			}
			current, err := Load(root)
			if err != nil || current.DefinitionDigest != idx.DefinitionDigest {
				t.Fatalf("observation failure changed pure policy definition: %+v %v", current, err)
			}
			for i, path := range paths {
				if !bytes.Equal(before[i], policyRead(t, root, path)) {
					t.Fatalf("observation failure changed %s", path)
				}
			}
		})
	}
}
