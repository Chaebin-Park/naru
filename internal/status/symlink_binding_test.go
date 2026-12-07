package status

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/runlock"
	"github.com/Chaebin-Park/naru/internal/runner"
)

const symlinkConsumerBinding = `{version: 1, symlinks: in-root-files}`

func symlinkConsumerProject(t *testing.T) (string, *config.Config) {
	t.Helper()
	root := t.TempDir()
	relayWrite(t, root, "data/target.txt", "original")
	if err := os.Symlink(filepath.FromSlash("data/target.txt"), filepath.Join(root, "input.txt")); err != nil {
		t.Fatalf("required real file symlink (NARU_SYMLINK_ACCEPTANCE=%s): %v", os.Getenv("NARU_SYMLINK_ACCEPTANCE"), err)
	}
	relayWrite(t, root, ".naru/config.yaml", strings.Replace(authorityConfig, "run: 'true'", "run: 'printf ran >> invoked'", 1)+"    bind: "+symlinkConsumerBinding+"\n")
	return root, authorityLoad(t, root)
}

func symlinkConsumerState(t *testing.T, root string, cfg *config.Config, want State, reason string) CheckStatus {
	t.Helper()
	rep, err := Evaluate(root, cfg, "m")
	if err != nil || len(rep.Checks) != 1 || rep.Satisfied != (want == Pass) {
		t.Fatalf("status: %+v, %v", rep, err)
	}
	row := rep.Checks[0]
	if row.State != want || row.Reason != reason {
		t.Fatalf("want %s/%s, got %+v", want, reason, row)
	}
	return row
}

func TestSymlinkBindingConsumers(t *testing.T) {
	t.Run("current_and_durable_denial", func(t *testing.T) {
		root, cfg := symlinkConsumerProject(t)
		out, err := runner.Run(root, cfg, "c", runner.Options{})
		if err != nil || out.Record == nil || out.Record.Inputs.Policy != receipt.SymlinkFilesPolicy {
			t.Fatalf("real check: %+v %v", out, err)
		}
		first := symlinkConsumerState(t, root, cfg, Pass, "verified")
		if first.Record.Inputs.Before.FileCount != 1 {
			t.Fatal("indirect target inflated the selected entry count")
		}
		link, err := os.Readlink(filepath.Join(root, "input.txt"))
		if err != nil {
			t.Fatal(err)
		}
		saved := authorityRead(t, root, ".naru/state/checks/c.json")
		relayWrite(t, root, "data/target.txt", "changed outside inputs")
		changed := symlinkConsumerState(t, root, cfg, Stale, "inputs_changed")
		if changed.CurrentHash == first.CurrentHash {
			t.Fatal("unselected target content did not change current observation")
		}
		if actual, err := os.Readlink(filepath.Join(root, "input.txt")); err != nil || actual != link {
			t.Fatalf("fixture changed link text: %q %v", actual, err)
		}
		if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(root, "data/target.txt"), 0o700); err != nil {
			t.Fatal(err)
		}
		symlinkConsumerState(t, root, cfg, InputError, "binding_target_rejected")
		if !bytes.Equal(saved, authorityRead(t, root, ".naru/state/checks/c.json")) {
			t.Fatal("read-only observation replaced execution authority")
		}
		out, err = runner.Run(root, cfg, "c", runner.Options{})
		if err != nil || out.Record == nil || out.Record.Inputs.Reason == nil || *out.Record.Inputs.Reason != "binding_target_rejected" {
			t.Fatalf("before denial: %+v %v", out, err)
		}
		denied := symlinkConsumerState(t, root, cfg, NotRun, "binding_target_rejected")
		if denied.Record.Execution.Unavailable != nil || denied.Record.Execution.ExitCode != nil || denied.Record.Inputs.After != nil || denied.Record.Inputs.Validity != receipt.InputsUnobserved {
			t.Fatalf("denial fabricated execution: %+v", denied.Record)
		}
		if got := string(authorityRead(t, root, "invoked")); got != "ran" {
			t.Fatalf("denial launched command: %q", got)
		}
		if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
			t.Fatal(err)
		}
		relayWrite(t, root, "data/target.txt", "original")
		symlinkConsumerState(t, root, cfg, NotRun, "binding_target_rejected")
		if _, err := runner.Run(root, cfg, "c", runner.Options{}); err != nil {
			t.Fatal(err)
		}
		symlinkConsumerState(t, root, cfg, Pass, "verified")
		if got := string(authorityRead(t, root, "invoked")); got != "ranran" {
			t.Fatalf("explicit rerun missing: %q", got)
		}
	})
	t.Run("recognized_wrong_policy_no_legacy_fallback", func(t *testing.T) {
		root, cfg := symlinkConsumerProject(t)
		out, err := runner.Run(root, cfg, "c", runner.Options{})
		if err != nil || out.Record == nil {
			t.Fatalf("real check: %+v %v", out, err)
		}
		legacy := out.Receipt
		legacy.Schema = receipt.Schema // Project the real run into the readable legacy envelope.
		if err := receipt.NewStore(root).Put(legacy); err != nil {
			t.Fatalf("legacy bait from successful execution: %v", err)
		}
		if old, err := receipt.DecodeLegacy(authorityRead(t, root, ".naru/receipts/c.json"), "c"); err != nil || old.InputsHash != out.Record.Inputs.Before.Hash {
			t.Fatalf("legacy bait is not readable and matching: %+v %v", old, err)
		}
		for _, wrong := range []string{receipt.InputPolicy, receipt.PublicContextPolicy} {
			r := *out.Record
			r.Inputs.Policy = wrong // Retain the real, current before/after digests.
			if err := receipt.NewStateStore(root).Put(r); err != nil {
				t.Fatal(err)
			}
			before := authorityRead(t, root, ".naru/state/checks/c.json")
			row := symlinkConsumerState(t, root, cfg, Incompatible, "policy_mismatch")
			if row.Receipt != nil || row.Record == nil || row.Record.Inputs.Before != out.Record.Inputs.Before {
				t.Fatal("recognized wrong policy fell back to matching legacy evidence")
			}
			if !bytes.Equal(before, authorityRead(t, root, ".naru/state/checks/c.json")) {
				t.Fatal("policy refusal changed authority")
			}
		}
	})
	t.Run("active_owner_precedes_target_rejection", func(t *testing.T) {
		root, cfg := symlinkConsumerProject(t)
		if _, err := runner.Run(root, cfg, "c", runner.Options{}); err != nil {
			t.Fatal(err)
		}
		lock, err := runlock.Acquire(root, "c")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := lock.Close(); err != nil {
				t.Error(err)
			}
		}()
		if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
			t.Fatal(err)
		}
		symlinkConsumerState(t, root, cfg, Running, "execution_active")
		if _, err := runner.Run(root, cfg, "c", runner.Options{}); !errors.Is(err, runlock.ErrBusy) {
			t.Fatalf("target rejection bypassed active owner: %v", err)
		}
	})
	for _, phase := range []string{receipt.PhaseRunning, "owner_lost"} {
		t.Run("recovery_"+phase, func(t *testing.T) {
			root, cfg := symlinkConsumerProject(t)
			out, err := runner.Run(root, cfg, "c", runner.Options{})
			if err != nil || out.Record == nil {
				t.Fatalf("real check: %+v %v", out, err)
			}
			// Model an unrecovered owner using a real execution's identity and
			// observations; no synthetic passing or stale receipt is introduced.
			r := *out.Record
			want := Interrupted
			if phase == receipt.PhaseRunning {
				r.Phase, r.FinishedAt = receipt.PhaseRunning, nil
				r.Execution.Result, r.Execution.ExitCode, r.Execution.DurationMS = nil, nil, nil
				r.Inputs.Validity, r.Inputs.After, r.Inputs.Reason = receipt.InputsPending, nil, nil
			} else {
				want = InputError
				reason, result := "owner_lost", receipt.ResultInterrupted
				r.Inputs.Validity, r.Inputs.After, r.Inputs.Reason = receipt.InputsUnreadable, nil, &reason
				r.Execution.Result = &result
			}
			if err := receipt.NewStateStore(root).Put(r); err != nil {
				t.Fatal(err)
			}
			before := authorityRead(t, root, ".naru/state/checks/c.json")
			if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
				t.Fatal(err)
			}
			for _, removed := range []bool{false, true} {
				if removed {
					definition := string(authorityRead(t, root, ".naru/config.yaml"))
					relayWrite(t, root, ".naru/config.yaml", strings.Replace(definition, "    bind: "+symlinkConsumerBinding+"\n", "", 1))
					cfg = authorityLoad(t, root)
				}
				row := symlinkConsumerState(t, root, cfg, want, "owner_lost")
				if !strings.Contains(row.Message, "manual recovery") {
					t.Fatalf("recovery guidance omitted: %+v", row)
				}
				if _, err := runner.Run(root, cfg, "c", runner.Options{}); !errors.Is(err, runner.ErrRecovery) {
					t.Fatalf("binding change bypassed recovery: %v", err)
				}
				if !bytes.Equal(before, authorityRead(t, root, ".naru/state/checks/c.json")) || string(authorityRead(t, root, "invoked")) != "ran" {
					t.Fatal("recovery refusal changed authority or launched command")
				}
			}
		})
	}
	for _, consumer := range []struct {
		name string
		fn   func(string, *config.Config, *Report) error
	}{{"surface_fallback", evaluateSurfaces}, {"policy_fallback", evaluatePolicy}} {
		t.Run(consumer.name, func(t *testing.T) {
			root, _ := policyAuthorityProject(t)
			definition := strings.ReplaceAll(string(authorityRead(t, root, ".naru/config.yaml")), authorityBinding, symlinkConsumerBinding)
			relayWrite(t, root, ".naru/config.yaml", definition)
			if err := os.Remove(filepath.Join(root, "input.txt")); err != nil {
				t.Fatal(err)
			}
			relayWrite(t, root, "data/target.txt", "original")
			if err := os.Symlink(filepath.FromSlash("data/target.txt"), filepath.Join(root, "input.txt")); err != nil {
				t.Fatalf("required real file symlink: %v", err)
			}
			cfg := authorityLoad(t, root)
			var hashes []string
			for _, content := range []string{"original", "changed"} {
				relayWrite(t, root, "data/target.txt", content)
				rep := Report{Mode: "m", Satisfied: true}
				if err := consumer.fn(root, cfg, &rep); err != nil || rep.Satisfied {
					t.Fatalf("fallback: %+v %v", rep, err)
				}
				if rep.Policy != nil {
					hashes = append(hashes, rep.Policy.InputDigest)
				} else {
					hashes = append(hashes, rep.Surfaces[0].InputDigest)
				}
			}
			if hashes[0] == "" || hashes[0] == hashes[1] {
				t.Fatal("progress fallback omitted unselected target content")
			}
			if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(root, "data/target.txt"), 0o700); err != nil {
				t.Fatal(err)
			}
			rep := Report{Mode: "m"}
			if err := consumer.fn(root, cfg, &rep); observation.ContextReason(err) != "binding_target_rejected" || rep.Satisfied {
				t.Fatalf("fallback accepted rejected target: %+v %v", rep, err)
			}
		})
	}
}
