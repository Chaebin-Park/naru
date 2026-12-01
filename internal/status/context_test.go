package status

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/policy"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/runner"
)

const authorityBinding = `{version: 1, env: [{name: BUILD_MODE, mode: public-value, values: [dev, prod], allow_absent: false}]}`
const authorityConfig = "version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks:\n  c:\n    run: 'true'\n    inputs: [input.txt]\n"

func authorityLoad(t *testing.T, root string) *config.Config {
	t.Helper()
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}
func authorityRead(t *testing.T, root, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- Fixed authority paths under a test-owned root.
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func authorityProject(t *testing.T) (string, *config.Config) {
	t.Helper()
	root := t.TempDir()
	relayWrite(t, root, "input.txt", "public source")
	relayWrite(t, root, ".naru/config.yaml", authorityConfig+"    bind: "+authorityBinding+"\n")
	return root, authorityLoad(t, root)
}
func policyAuthorityProject(t *testing.T) (string, *config.Config) {
	t.Helper()
	root, _ := authorityProject(t)
	relayWrite(t, root, ".naru/config.yaml", authorityConfig+"surfaces:\n  api:\n    run: 'cat findings.json'\n    inputs: [input.txt, findings.json]\n    extractor_version: v1\n    bind: "+authorityBinding+"\nmode_surfaces: {m: [api]}\nmode_policy: {m: true}\n")
	relayWrite(t, root, "findings.json", `{"schema":1,"items":[{"id":"coverage:rule","value":{"kind":"coverage","rule_id":"rule","complete":true}}]}`)
	relayWrite(t, root, ".naru/policy.yml", "version: 1\nsurface: api\ndefinition_files: [adapter.sh]\nsources: {DEC-1: rationale.md}\nrules:\n  rule:\n    tool: fixture\n    tool_config: rules.json\n    source: DEC-1\n    fixtures:\n      - {project: fixtures/pass, expect: pass}\n      - {project: fixtures/fail, expect: violation}\n")
	for _, rel := range []string{"adapter.sh", "rationale.md", "rules.json", "fixtures/pass/input.txt", "fixtures/fail/input.txt"} {
		relayWrite(t, root, rel, "fixture")
	}
	cfg := authorityLoad(t, root)
	return root, cfg
}
func TestContextBindingAuthorityConsumers(t *testing.T) {
	t.Run("surface_semantic_identity", func(t *testing.T) {
		t.Setenv("BUILD_MODE", "dev")
		root, _ := policyAuthorityProject(t)
		before, err := runner.Extract(root, "api", context.Background())
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("BUILD_MODE", "prod")
		after, err := runner.Extract(root, "api", context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if before.Digest != after.Digest || before.InputDigest == after.InputDigest {
			t.Fatal("context must change source evidence without changing semantic surface identity")
		}
	})
	t.Run("local_current", func(t *testing.T) {
		t.Setenv("BUILD_MODE", "dev")
		root, cfg := authorityProject(t)
		if _, err := runner.Run(root, cfg, "c", runner.Options{}); err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{"dev", "prod", "rejected-canary"} {
			t.Setenv("BUILD_MODE", value)
			rep, err := Evaluate(root, cfg, "m")
			if err != nil {
				t.Fatal(err)
			}
			want := Pass
			if value == "prod" {
				want = Stale
			}
			if value == "rejected-canary" {
				want = InputError
			}
			if rep.Checks[0].State != want || rep.Satisfied != (value == "dev") {
				t.Fatalf("current: %+v", rep)
			}
			if want == InputError && rep.Checks[0].Reason != "context_env_value" {
				t.Fatal("unsafe current reason")
			}
		}
	})
	for _, value := range []string{"prod", "rejected-canary"} {
		t.Run("approvals_"+value, func(t *testing.T) {
			t.Setenv("BUILD_MODE", "dev")
			root, cfg := policyAuthorityProject(t)
			if _, err := runner.Run(root, cfg, "c", runner.Options{}); err != nil {
				t.Fatal(err)
			}
			if _, err := policy.Check(root, context.Background()); err != nil {
				t.Fatal(err)
			}
			bp, err := baseline.Diff(root, "api")
			if err != nil {
				t.Fatal(err)
			}
			pp, err := policy.Preview(root, "bootstrap")
			if err != nil {
				t.Fatal(err)
			}
			idx, err := policy.Load(root)
			if err != nil {
				t.Fatal(err)
			}
			before := authorityRead(t, root, ".naru/state/surfaces/api.json")
			t.Setenv("BUILD_MODE", value)
			if _, err := baseline.Approve(context.Background(), root, "api", *bp, "reviewer", "fixture"); err == nil {
				t.Fatal("baseline approved stale/rejected context")
			}
			if _, err := policy.Approve(root, *pp, "reviewer", "fixture", context.Background()); err == nil {
				t.Fatal("policy approved stale/rejected source")
			}
			if _, err := policy.Evaluate(root); err == nil {
				t.Fatal("policy reused stale source")
			}
			for _, path := range []string{".naru/baselines/api.json", ".naru/policy-baseline.json"} {
				if _, err := os.Stat(filepath.Join(root, path)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("approval was published: %s %v", path, err)
				}
			}
			if !bytes.Equal(before, authorityRead(t, root, ".naru/state/surfaces/api.json")) {
				t.Fatal("read-only rejection changed candidate")
			}
			after, err := policy.Load(root)
			if err != nil || after.DefinitionDigest != idx.DefinitionDigest {
				t.Fatal("ambient context changed policy definition")
			}
			for _, evaluate := range []func(string, *config.Config, *Report) error{evaluateSurfaces, evaluatePolicy} {
				rep := Report{Mode: "m", Satisfied: true}
				err := evaluate(root, cfg, &rep)
				if value == "prod" {
					if err != nil || rep.Satisfied {
						t.Fatalf("stale fallback: %+v %v", rep, err)
					}
				} else if err == nil || observation.ContextReason(err) != "context_env_value" {
					t.Fatalf("fallback accepted rejected context: %+v %v", rep, err)
				}
			}
			// Restoring allowed context permits explicit approval, but a declaration
			// removal must still invalidate the bound surface candidate.
			t.Setenv("BUILD_MODE", "dev")
			if _, err := baseline.Approve(context.Background(), root, "api", *bp, "reviewer", "fixture"); err != nil {
				t.Fatal(err)
			}
			if _, err := policy.Approve(root, *pp, "reviewer", "fixture", context.Background()); err != nil {
				t.Fatal(err)
			}
			approved := authorityRead(t, root, ".naru/policy-baseline.json")
			t.Setenv("BUILD_MODE", "prod")
			if _, err := policy.Evaluate(root); err == nil {
				t.Fatal("approved source bypassed context")
			}
			if !bytes.Equal(approved, authorityRead(t, root, ".naru/policy-baseline.json")) {
				t.Fatal("evaluation changed approval")
			}
			t.Setenv("BUILD_MODE", "rejected-canary")
			if _, err := policy.Check(root, context.Background()); err == nil {
				t.Fatal("policy refresh accepted rejected before context")
			}
			s, err := (baseline.Store{Root: root}).Current("api")
			if err != nil || s == nil || s.Phase != "failed" || s.Snapshot != nil {
				t.Fatalf("surface reused ready snapshot %+v %v", s, err)
			}
			data := string(authorityRead(t, root, ".naru/config.yaml"))
			relayWrite(t, root, ".naru/config.yaml", strings.Replace(data, "    bind: "+authorityBinding+"\n", "", 1))
			if _, err := baseline.Diff(root, "api"); err == nil {
				t.Fatal("unbound accepted former bound candidate")
			}
		})
	}
	for _, evaluate := range []struct {
		name string
		fn   func(string, *config.Config, *Report) error
	}{{"surface_fallback", evaluateSurfaces}, {"policy_fallback", evaluatePolicy}} {
		t.Run(evaluate.name, func(t *testing.T) {
			t.Setenv("BUILD_MODE", "dev")
			root, cfg := policyAuthorityProject(t)
			hashes := []string{}
			for _, value := range []string{"dev", "prod"} {
				t.Setenv("BUILD_MODE", value)
				rep := Report{Mode: "m", Satisfied: true}
				if err := evaluate.fn(root, cfg, &rep); err != nil || rep.Satisfied {
					t.Fatalf("fallback %+v %v", rep, err)
				}
				if rep.Policy != nil {
					hashes = append(hashes, rep.Policy.InputDigest)
				} else {
					hashes = append(hashes, rep.Surfaces[0].InputDigest)
				}
			}
			if hashes[0] == "" || hashes[1] == hashes[0] {
				t.Fatal("progress fallback omitted context")
			}
			t.Setenv("BUILD_MODE", "denied")
			rep := Report{Mode: "m"}
			if err := evaluate.fn(root, cfg, &rep); observation.ContextReason(err) != "context_env_value" || rep.Satisfied {
				t.Fatalf("denied fallback %+v %v", rep, err)
			}
		})
	}
	for _, phase := range []string{receipt.PhasePending, receipt.PhaseTerminal} {
		t.Run("relay_current_"+phase, func(t *testing.T) {
			root, cfg, r := relayFixture(t, true)
			if phase == receipt.PhasePending {
				r.Phase = phase
				r.Acceptance = nil
				if err := receipt.NewStateStore(root).PutRelay(r); err != nil {
					t.Fatal(err)
				}
			}
			ch := cfg.Checks["c"]
			ch.Bind = &config.Binding{Version: 1, Platform: []string{"os"}}
			cfg.Checks["c"] = ch
			rep, err := Evaluate(root, cfg, "m")
			if err != nil || rep.Satisfied || rep.Checks[0].State != Incompatible || rep.Checks[0].Reason != "relay_context_unsupported" {
				t.Fatalf("relay admission %+v %v", rep, err)
			}
		})
	}
}
func TestContextBindingPolicyCompatibility(t *testing.T) {
	for _, bound := range []bool{false, true} {
		t.Run(map[bool]string{false: "unbound", true: "bound"}[bound], func(t *testing.T) {
			t.Setenv("BUILD_MODE", "dev")
			root, cfg := authorityProject(t)
			if !bound {
				relayWrite(t, root, ".naru/config.yaml", authorityConfig)
				cfg = authorityLoad(t, root)
			}
			out, err := runner.Run(root, cfg, "c", runner.Options{})
			if err != nil {
				t.Fatal(err)
			}
			r := *out.Record
			if bound {
				r.Inputs.Policy = receipt.InputPolicy
			} else {
				r.Inputs.Policy = receipt.PublicContextPolicy
			}
			// Deliberately retain current matching hashes while changing only policy.
			if err := receipt.NewStateStore(root).Put(r); err != nil {
				t.Fatal(err)
			}
			rep, err := Evaluate(root, cfg, "m")
			if err != nil || rep.Satisfied || rep.Checks[0].Reason != "policy_mismatch" {
				t.Fatalf("matching hashes bypassed policy: %+v %v", rep, err)
			}
			now := time.Now().UTC()
			old := receipt.Receipt{Schema: 1, Check: "c", Command: "true", InputsHash: r.Inputs.Before.Hash, FileCount: r.Inputs.Before.FileCount, FileSource: r.Inputs.Before.FileSource, Result: receipt.ResultPass, Evidence: receipt.EvidenceLocal, StartedAt: now, FinishedAt: now, LogPath: "old.log", NaruVersion: "old"}
			if err := receipt.NewStore(root).Put(old); err != nil {
				t.Fatal(err)
			}
			for _, unknown := range []string{"unknown-policy", "unknown-schema"} {
				r.Inputs.Policy = "future-public-context-v2"
				if unknown == "unknown-schema" {
					r.Schema = 99
				}
				data, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				relayWrite(t, root, ".naru/state/checks/c.json", string(data))
				rep, err = Evaluate(root, cfg, "m")
				if err != nil || rep.Satisfied || rep.Checks[0].Reason != "unsupported_contract" || rep.Checks[0].Receipt != nil {
					t.Fatalf("unknown contract fell back: %+v %v", rep, err)
				}
			}
		})
	}
	t.Run("removed_binding_surface", func(t *testing.T) {
		t.Setenv("BUILD_MODE", "dev")
		root, _ := policyAuthorityProject(t)
		if _, err := runner.Extract(root, "api", context.Background()); err != nil {
			t.Fatal(err)
		}
		data := string(authorityRead(t, root, ".naru/config.yaml"))
		relayWrite(t, root, ".naru/config.yaml", strings.Replace(data, "    bind: "+authorityBinding+"\n", "", 1))
		if _, err := baseline.Diff(root, "api"); !errors.Is(err, baseline.ErrStale) {
			t.Fatalf("unbound reused bound snapshot: %v", err)
		}
	})
}

func TestContextBindingRecoveryPrecedence(t *testing.T) {
	for _, phase := range []string{receipt.PhaseRunning, receipt.PhaseTerminal} {
		for _, startedBound := range []bool{false, true} {
			t.Run(phase+"/"+map[bool]string{false: "binding_added", true: "binding_removed"}[startedBound], func(t *testing.T) {
				t.Setenv("BUILD_MODE", "dev")
				root, cfg := authorityProject(t)
				if !startedBound {
					relayWrite(t, root, ".naru/config.yaml", authorityConfig)
					cfg = authorityLoad(t, root)
				}
				out, err := runner.Run(root, cfg, "c", runner.Options{})
				if err != nil {
					t.Fatal(err)
				}
				// A valid running record with no lock owner requires inspected recovery.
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
				text := authorityConfig
				if !startedBound {
					text += "    bind: " + authorityBinding + "\n"
				}
				relayWrite(t, root, ".naru/config.yaml", text)
				cfg = authorityLoad(t, root)
				before := authorityRead(t, root, ".naru/state/checks/c.json")
				rep, err := Evaluate(root, cfg, "m")
				if err != nil || rep.Satisfied || len(rep.Checks) != 1 || rep.Checks[0].State != want || rep.Checks[0].Reason != "owner_lost" || !strings.Contains(rep.Checks[0].Message, "manual recovery") {
					t.Fatalf("binding change hid recovery: %+v %v", rep, err)
				}
				if _, err := runner.Run(root, cfg, "c", runner.Options{}); !errors.Is(err, runner.ErrRecovery) {
					t.Fatalf("binding change bypassed recovery: %v", err)
				}
				if !bytes.Equal(before, authorityRead(t, root, ".naru/state/checks/c.json")) {
					t.Fatal("recovery inspection changed authority")
				}
			})
		}
	}
}
