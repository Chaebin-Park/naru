package runner

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/receipt"
)

func observationGit(t *testing.T, root string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "--", "in.txt"}} {
		cmd := exec.Command("git", args...) // #nosec G204 -- Fixed Git fixture commands.
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	if files, source, err := fileset.List(root); err != nil || source != fileset.SourceGit || len(files) == 0 {
		t.Fatalf("fixture did not reach Git listing: %v %s %v", files, source, err)
	}
}

func observationRead(t *testing.T, root, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- Fixed fixture paths in a test-owned root.
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestObservationFailures(t *testing.T) {
	// Corrupting a valid test index deterministically fails listing, not content
	// reading. The configured shell controls whether it happens before or after.
	const command = "if [ -f break-index ]; then printf broken > .git/index; fi; printf ran >> invoked"
	for _, phase := range []string{"before", "after"} {
		t.Run("check_"+phase, func(t *testing.T) {
			root, cfg := stateProject(t, command)
			observationGit(t, root)
			first, err := stateRun(root, cfg, Options{})
			if err != nil || first.Record == nil || first.Record.Inputs.Validity != receipt.InputsMatched {
				t.Fatalf("initial execution: %+v %v", first, err)
			}
			current := observationRead(t, root, ".naru/state/checks/c.json")
			if phase == "before" {
				stateWrite(t, root, ".git/index", "broken")
			} else {
				stateWrite(t, root, "break-index", "")
			}
			out, err := stateRun(root, cfg, Options{})
			if phase == "before" {
				if err == nil || !strings.Contains(err.Error(), "git ls-files failed") {
					t.Fatalf("before listing branch not reached: %v", err)
				}
				if !bytes.Equal(current, observationRead(t, root, ".naru/state/checks/c.json")) || string(observationRead(t, root, "invoked")) != "ran" {
					t.Fatal("failed pre-launch observation changed authority or ran command")
				}
				return
			}
			if err != nil || out.Record == nil {
				t.Fatalf("after observation: %+v %v", out, err)
			}
			if _, _, err := fileset.List(root); err == nil || !strings.Contains(err.Error(), "git ls-files failed") {
				t.Fatalf("after listing failure not established: %v", err)
			}
			r, err := receipt.NewStateStore(root).Current("c")
			if err != nil || r == nil || r.RunID == first.Record.RunID || r.Phase != receipt.PhaseTerminal || r.Execution.Result == nil || *r.Execution.Result != receipt.ResultPass || r.Inputs.Validity != receipt.InputsUnreadable || r.Inputs.After != nil || r.Inputs.Reason == nil || *r.Inputs.Reason != "input_read_failed" {
				t.Fatalf("after failure authority: %+v %v", r, err)
			}
			if string(observationRead(t, root, "invoked")) != "ranran" {
				t.Fatal("command did not complete before observation failure")
			}
		})
		t.Run("surface_"+phase, func(t *testing.T) {
			root := surfaceProject(t)
			surfaceConfig(t, root, command+"; cat surface.json", "")
			observationGit(t, root)
			if _, err := Extract(root, "api", context.Background()); err != nil {
				t.Fatal(err)
			}
			preview, err := baseline.Diff(root, "api")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := baseline.Approve(context.Background(), root, "api", *preview, "reviewer", "fixture baseline"); err != nil {
				t.Fatal(err)
			}
			approved := observationRead(t, root, ".naru/baselines/api.json")
			wantInvoked := "ran"
			if phase == "before" {
				stateWrite(t, root, ".git/index", "broken")
			} else {
				stateWrite(t, root, "break-index", "")
				wantInvoked = "ranran"
			}
			snapshot, err := Extract(root, "api", context.Background())
			if snapshot != nil || err == nil || !strings.Contains(err.Error(), "git ls-files failed") {
				t.Fatalf("surface listing branch not reached: %+v %v", snapshot, err)
			}
			state, err := (baseline.Store{Root: root}).Current("api")
			if err != nil || state == nil || state.Phase != "failed" || state.Reason != "input_error" || state.Snapshot != nil {
				t.Fatalf("failed surface reused earlier candidate: %+v %v", state, err)
			}
			if string(observationRead(t, root, "invoked")) != wantInvoked || !bytes.Equal(approved, observationRead(t, root, ".naru/baselines/api.json")) {
				t.Fatal("surface failure changed approved bytes or launch timing")
			}
		})
	}
}
