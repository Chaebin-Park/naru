package status

import (
	"bytes"
	"encoding/json"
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

const toolConsumerBinding = `{version: 1, tools: [{path: tools/checker}]}`

func toolConsumerProject(t *testing.T, binding string) (string, *config.Config) {
	t.Helper()
	root := t.TempDir()
	relayWrite(t, root, "input.txt", "input\n")
	relayWrite(t, root, "tools/checker", "tool\n")
	relayWrite(t, root, ".naru/config.yaml", strings.Replace(authorityConfig, "run: 'true'", "run: 'printf ran >> invoked'", 1)+"    bind: "+binding+"\n")
	return root, authorityLoad(t, root)
}

func TestToolArtifactBindingConsumers(t *testing.T) {
	t.Run("current_and_durable_denial", func(t *testing.T) {
		for _, binding := range []string{toolConsumerBinding, `{version: 1, symlinks: in-root-files, tools: [{path: tools/checker}]}`} {
			t.Run(binding, func(t *testing.T) {
				root, cfg := toolConsumerProject(t, binding)
				out, err := runner.Run(root, cfg, "c", runner.Options{})
				if err != nil || out.Record == nil || out.Record.Inputs.Policy != receipt.ToolFilesPolicy {
					t.Fatalf("initial check: %+v %v", out, err)
				}
				first := symlinkConsumerState(t, root, cfg, Pass, "verified")
				if first.Record.Inputs.Before.FileCount != 1 {
					t.Fatal("tool inflated selected count")
				}
				saved := authorityRead(t, root, ".naru/state/checks/c.json")
				relayWrite(t, root, "tools/checker", "changed outside inputs\n")
				changed := symlinkConsumerState(t, root, cfg, Stale, "inputs_changed")
				if changed.CurrentHash == first.CurrentHash {
					t.Fatal("current status did not reobserve tool content")
				}
				if !bytes.Equal(saved, authorityRead(t, root, ".naru/state/checks/c.json")) {
					t.Fatal("stale status rewrote authority")
				}
				if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
					t.Fatal(err)
				}
				rejected := symlinkConsumerState(t, root, cfg, InputError, "binding_target_rejected")
				if strings.Contains(rejected.Message, root) || strings.Contains(rejected.Message, "checker") {
					t.Fatalf("raw tool path leaked: %s", rejected.Message)
				}
				if !bytes.Equal(saved, authorityRead(t, root, ".naru/state/checks/c.json")) {
					t.Fatal("read-only rejection rewrote authority")
				}
				// Read-only refusal preserves the existing A -> B -> A behavior.
				relayWrite(t, root, "tools/checker", "tool\n")
				symlinkConsumerState(t, root, cfg, Pass, "verified")
				if !bytes.Equal(saved, authorityRead(t, root, ".naru/state/checks/c.json")) {
					t.Fatal("restoration changed stored evidence")
				}
				if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
					t.Fatal(err)
				}
				out, err = runner.Run(root, cfg, "c", runner.Options{})
				if err != nil || out.Record == nil || *out.Record.Execution.Result != receipt.ResultNotRun {
					t.Fatalf("attempted run did not persist denial: %+v %v", out, err)
				}
				denied := symlinkConsumerState(t, root, cfg, NotRun, "binding_target_rejected")
				if !strings.Contains(denied.Message, "declared dependency") || denied.Record.Execution.Unavailable != nil || denied.Record.Execution.ExitCode != nil || denied.Record.Inputs.After != nil || denied.Record.Inputs.Before != (receipt.InputDigest{}) {
					t.Fatalf("unsafe denial/guidance: %+v", denied)
				}
				denialBytes := authorityRead(t, root, ".naru/state/checks/c.json")
				relayWrite(t, root, "tools/checker", "tool\n")
				symlinkConsumerState(t, root, cfg, NotRun, "binding_target_rejected")
				if !bytes.Equal(denialBytes, authorityRead(t, root, ".naru/state/checks/c.json")) || string(authorityRead(t, root, "invoked")) != "ran" {
					t.Fatal("restoration rewrote denial or caused launch")
				}
				if _, err := runner.Run(root, cfg, "c", runner.Options{}); err != nil {
					t.Fatal(err)
				}
				symlinkConsumerState(t, root, cfg, Pass, "verified")
				if string(authorityRead(t, root, "invoked")) != "ranran" {
					t.Fatal("explicit rerun was not required")
				}
			})
		}
	})
	t.Run("matching_hash_policy_mismatch_and_legacy_bait", func(t *testing.T) {
		root, cfg := toolConsumerProject(t, toolConsumerBinding)
		out, err := runner.Run(root, cfg, "c", runner.Options{})
		if err != nil || out.Record == nil {
			t.Fatalf("initial check: %+v %v", out, err)
		}
		legacy := out.Receipt
		legacy.Schema = receipt.Schema
		if err := receipt.NewStore(root).Put(legacy); err != nil {
			t.Fatal(err)
		}
		legacyBytes := authorityRead(t, root, ".naru/receipts/c.json")
		if r, err := receipt.DecodeLegacy(legacyBytes, "c"); err != nil || r.InputsHash != out.Record.Inputs.Before.Hash {
			t.Fatalf("bait not independently readable and matching: %+v %v", r, err)
		}
		for _, policy := range []string{receipt.InputPolicy, receipt.PublicContextPolicy, receipt.SymlinkFilesPolicy, "before-after-tool-files-v2"} {
			t.Run(policy, func(t *testing.T) {
				r := *out.Record
				r.Inputs.Policy = policy
				if policy == "before-after-tool-files-v2" {
					data, err := json.Marshal(r)
					if err != nil {
						t.Fatal(err)
					}
					relayWrite(t, root, ".naru/state/checks/c.json", string(data))
				} else {
					if err := receipt.NewStateStore(root).Put(r); err != nil {
						t.Fatal(err)
					}
				}
				before := authorityRead(t, root, ".naru/state/checks/c.json")
				want := "policy_mismatch"
				if policy == "before-after-tool-files-v2" {
					want = "unsupported_contract"
				}
				row := symlinkConsumerState(t, root, cfg, Incompatible, want)
				if row.Receipt != nil {
					t.Fatal("wrong-policy authority fell back to legacy")
				}
				if want == "policy_mismatch" && (row.Record == nil || row.Record.Inputs.Before != out.Record.Inputs.Before || *row.Record.Inputs.After != *out.Record.Inputs.After) {
					t.Fatal("mismatch fixture lost matching hashes")
				}
				if !bytes.Equal(before, authorityRead(t, root, ".naru/state/checks/c.json")) || !bytes.Equal(legacyBytes, authorityRead(t, root, ".naru/receipts/c.json")) {
					t.Fatal("read-only contract rejection changed evidence")
				}
			})
		}
	})
	t.Run("removed_tools_matching_hash", func(t *testing.T) {
		for _, binding := range []string{"", `{version: 1, platform: [os]}`, symlinkConsumerBinding} {
			t.Run(binding, func(t *testing.T) {
				root, cfg := toolConsumerProject(t, toolConsumerBinding)
				out, err := runner.Run(root, cfg, "c", runner.Options{})
				if err != nil || out.Record == nil {
					t.Fatalf("initial check: %+v %v", out, err)
				}
				text := authorityConfig
				if binding != "" {
					text += "    bind: " + binding + "\n"
				}
				relayWrite(t, root, ".naru/config.yaml", text)
				cfg = authorityLoad(t, root)
				d, err := observation.Check(root, cfg, "c", observation.Local, nil)
				if err != nil {
					t.Fatal(err)
				}
				r := *out.Record
				r.Inputs.Before = receipt.InputDigest{Hash: d.Hash, FileCount: d.FileCount, FileSource: string(d.Source)}
				after := r.Inputs.Before
				r.Inputs.After = &after
				if err := receipt.NewStateStore(root).Put(r); err != nil {
					t.Fatal(err)
				}
				before := authorityRead(t, root, ".naru/state/checks/c.json")
				row := symlinkConsumerState(t, root, cfg, Incompatible, "policy_mismatch")
				if row.Record == nil || row.Record.Inputs.Before.Hash != d.Hash || row.Record.Inputs.Policy != receipt.ToolFilesPolicy {
					t.Fatal("removed-tools mismatch did not have matching current hash")
				}
				if !bytes.Equal(before, authorityRead(t, root, ".naru/state/checks/c.json")) {
					t.Fatal("removed-tools status rewrote authority")
				}
			})
		}
	})
	t.Run("missing_empty_and_current_rejection", func(t *testing.T) {
		root, cfg := toolConsumerProject(t, toolConsumerBinding)
		symlinkConsumerState(t, root, cfg, Missing, "not_run")
		ch := cfg.Checks["c"]
		ch.Inputs = []string{"absent-input"}
		cfg.Checks["c"] = ch
		symlinkConsumerState(t, root, cfg, Empty, "empty_inputs")
		if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
			t.Fatal(err)
		}
		symlinkConsumerState(t, root, cfg, InputError, "binding_target_rejected")
		if r, err := receipt.NewStateStore(root).Current("c"); err != nil || r != nil {
			t.Fatalf("read-only status fabricated authority: %+v %v", r, err)
		}
	})
	t.Run("active_owner", func(t *testing.T) {
		root, cfg := toolConsumerProject(t, toolConsumerBinding)
		if _, err := runner.Run(root, cfg, "c", runner.Options{}); err != nil {
			t.Fatal(err)
		}
		before := authorityRead(t, root, ".naru/state/checks/c.json")
		lock, err := runlock.Acquire(root, "c")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := lock.Close(); err != nil {
				t.Error(err)
			}
		}()
		if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
			t.Fatal(err)
		}
		symlinkConsumerState(t, root, cfg, Running, "execution_active")
		if _, err := runner.Run(root, cfg, "c", runner.Options{}); !errors.Is(err, runlock.ErrBusy) {
			t.Fatalf("binding bypassed active owner: %v", err)
		}
		if !bytes.Equal(before, authorityRead(t, root, ".naru/state/checks/c.json")) {
			t.Fatal("active owner state changed")
		}
	})
	t.Run("owner_lost_precedence", func(t *testing.T) {
		for _, phase := range []string{"running", "owner_lost"} {
			t.Run(phase, func(t *testing.T) {
				root, cfg := toolConsumerProject(t, toolConsumerBinding)
				out, err := runner.Run(root, cfg, "c", runner.Options{})
				if err != nil || out.Record == nil {
					t.Fatalf("initial check: %+v %v", out, err)
				}
				r := *out.Record
				want := Interrupted
				if phase == "running" {
					r.Phase, r.FinishedAt = receipt.PhaseRunning, nil
					r.Execution.Result, r.Execution.ExitCode, r.Execution.DurationMS = nil, nil, nil
					r.Inputs.Validity, r.Inputs.After, r.Inputs.Reason = receipt.InputsPending, nil, nil
				} else {
					want = InputError
					reason := "owner_lost"
					r.Inputs.Validity, r.Inputs.After, r.Inputs.Reason = receipt.InputsUnreadable, nil, &reason
				}
				if err := receipt.NewStateStore(root).Put(r); err != nil {
					t.Fatal(err)
				}
				before := authorityRead(t, root, ".naru/state/checks/c.json")
				if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
					t.Fatal(err)
				}
				for _, removed := range []bool{false, true} {
					if removed {
						relayWrite(t, root, ".naru/config.yaml", authorityConfig)
						cfg = authorityLoad(t, root)
					}
					row := symlinkConsumerState(t, root, cfg, want, "owner_lost")
					if !strings.Contains(row.Message, "manual recovery") {
						t.Fatalf("recovery guidance missing: %+v", row)
					}
					if _, err := runner.Run(root, cfg, "c", runner.Options{}); !errors.Is(err, runner.ErrRecovery) {
						t.Fatalf("recovery precedence: %v", err)
					}
					if !bytes.Equal(before, authorityRead(t, root, ".naru/state/checks/c.json")) || string(authorityRead(t, root, "invoked")) != "ran" {
						t.Fatal("recovery refusal mutated authority or launched")
					}
				}
			})
		}
	})
	for _, consumer := range []struct {
		name string
		fn   func(string, *config.Config, *Report) error
	}{{"surface_fallback", evaluateSurfaces}, {"policy_fallback", evaluatePolicy}} {
		t.Run(consumer.name, func(t *testing.T) {
			root, _ := policyAuthorityProject(t)
			relayWrite(t, root, "tools/checker", "tool\n")
			relayWrite(t, root, ".naru/config.yaml", strings.ReplaceAll(string(authorityRead(t, root, ".naru/config.yaml")), authorityBinding, toolConsumerBinding))
			cfg := authorityLoad(t, root)
			var hashes []string
			for _, content := range []string{"tool\n", "changed\n"} {
				relayWrite(t, root, "tools/checker", content)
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
				t.Fatal("fallback omitted outside-input tool content")
			}
			if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
				t.Fatal(err)
			}
			rep := Report{Mode: "m"}
			if err := consumer.fn(root, cfg, &rep); observation.ContextReason(err) != "binding_target_rejected" || rep.Satisfied {
				t.Fatalf("fallback accepted rejected tool: %+v %v", rep, err)
			}
		})
	}
}
