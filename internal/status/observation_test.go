package status

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/runner"
)

func observationGit(t *testing.T, root string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "--", "input.txt"}} {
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

func TestObservationFailures(t *testing.T) {
	for _, kind := range []string{"local_current", "relay_current_without_local_tools"} {
		t.Run(kind, func(t *testing.T) {
			root, cfg, r := relayFixture(t, true)
			observationGit(t, root)
			if kind == "local_current" {
				relayWrite(t, root, ".naru/config.yaml", "version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks: {c: {run: 'true', inputs: [input.txt]}}\n")
				var err error
				cfg, err = config.Load(root)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := runner.Run(root, cfg, "c", runner.Options{}); err != nil {
					t.Fatal(err)
				}
			} else {
				// The existing relay fixture was created in walk mode. Git changes
				// only its source label, so retain its valid artifact and definition.
				r.Packet.InputDigest.FileSource = "git"
				r.Acceptance.BeforeInputDigest = r.Packet.InputDigest
				r.Acceptance.AfterInputDigest = r.Packet.InputDigest
				var err error
				r.PacketHash, err = receipt.PacketHash(r.Packet)
				if err != nil {
					t.Fatal(err)
				}
				if err := receipt.NewStateStore(root).PutRelay(r); err != nil {
					t.Fatal(err)
				}
			}
			rep, err := Evaluate(root, cfg, "m")
			if err != nil || !rep.Satisfied || rep.Checks[0].State != Pass {
				t.Fatalf("fixture was not passing: %+v %v", rep, err)
			}
			path := filepath.Join(root, ".naru/state/checks/c.json")
			before, err := os.ReadFile(path) // #nosec G304 -- Fixed authority path under a test-owned root.
			if err != nil {
				t.Fatal(err)
			}
			relayWrite(t, root, ".git/index", "broken")
			rep, err = Evaluate(root, cfg, "m")
			if err == nil || !strings.Contains(err.Error(), "git ls-files failed") || rep.Satisfied {
				t.Fatalf("current observation failure reused pass: %+v %v", rep, err)
			}
			after, err := os.ReadFile(path) // #nosec G304 -- Same fixed test-owned authority path.
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("read-only evaluation changed authority: %v", err)
			}
		})
	}
	for _, kind := range []string{"surface_fallback", "policy_fallback"} {
		t.Run(kind, func(t *testing.T) {
			root, _, _ := relayFixture(t, false)
			definition := "version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks: {c: {run: 'true', inputs: [input.txt]}}\nsurfaces: {api: {run: 'cat input.txt', inputs: [input.txt], extractor_version: v1}}\nmode_surfaces: {m: [api]}\nmode_policy: {m: true}\n"
			relayWrite(t, root, ".naru/config.yaml", definition)
			// Same index shape as the existing policy fixtures; missing candidate
			// deliberately reaches the progress-only fallback, not source validation.
			relayWrite(t, root, ".naru/policy.yml", "version: 1\nsurface: api\ndefinition_files: [adapter.sh]\nsources: {DEC-1: rationale.md}\nrules:\n  rule:\n    tool: fixture\n    tool_config: rules.json\n    source: DEC-1\n    fixtures:\n      - {project: fixtures/pass, expect: pass}\n      - {project: fixtures/fail, expect: violation}\n")
			for _, rel := range []string{"adapter.sh", "rationale.md", "rules.json", "fixtures/pass/input.txt", "fixtures/fail/input.txt"} {
				relayWrite(t, root, rel, "fixture")
			}
			cfg, err := config.Load(root)
			if err != nil {
				t.Fatal(err)
			}
			observationGit(t, root)
			evaluate := evaluateSurfaces
			if kind == "policy_fallback" {
				evaluate = evaluatePolicy
			}
			rep := Report{Mode: "m", Satisfied: true}
			if err := evaluate(root, cfg, &rep); err != nil || rep.Satisfied {
				t.Fatalf("missing candidate fixture: %+v %v", rep, err)
			}
			if kind == "surface_fallback" && (len(rep.Surfaces) != 1 || rep.Surfaces[0].State != "not-ready" || rep.Surfaces[0].InputDigest == "") {
				t.Fatalf("surface fallback not reached: %+v", rep)
			}
			if kind == "policy_fallback" && (rep.Policy == nil || rep.Policy.State != "not-ready" || rep.Policy.InputDigest == "") {
				t.Fatalf("policy fallback not reached: %+v", rep)
			}
			relayWrite(t, root, ".git/index", "broken")
			rep = Report{Mode: "m"}
			if err := evaluate(root, cfg, &rep); err == nil || !strings.Contains(err.Error(), "git ls-files failed") || rep.Satisfied || len(rep.Surfaces) != 0 || rep.Policy != nil {
				t.Fatalf("fallback observation error upgraded blocked row: %+v %v", rep, err)
			}
		})
	}
}
