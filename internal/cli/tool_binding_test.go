package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/policy"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/status"
)

func cliToolBinding(mode string) string {
	binding := "{version: 1, tools: [{path: data/target.txt}]}"
	if mode == "combined" {
		binding = "{version: 1, symlinks: in-root-files, tools: [{path: data/target.txt}]}"
	}
	return binding
}
func cliToolConfig(mode string) string {
	return strings.Replace(cliSymlinkConfig, cliSymlinkBinding, cliToolBinding(mode), 1)
}
func cliToolSurface(mode string) string {
	return strings.Replace(cliSymlinkSurface, cliSymlinkBinding, cliToolBinding(mode), 1)
}
func cliToolProject(t *testing.T, mode string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, ".naru/config.yaml", cliToolConfig(mode))
	write(t, root, "data/target.txt", "original")
	write(t, root, "data/selected.txt", "stable selected target")
	cliSymlink(t, root, "data/selected.txt", "input.txt")
	return root
}
func cliToolModes(t *testing.T, run func(*testing.T, string)) {
	t.Helper()
	for _, mode := range []string{"tools_only", "combined"} {
		t.Run(mode, func(t *testing.T) { run(t, mode) })
	}
}
func cliToolStatus(t *testing.T, binary, root string, want status.State) status.CheckStatus {
	t.Helper()
	code := 1
	if want == status.Pass {
		code = 0
	}
	r := invokeContextCLI(t, binary, root, "", code, "status", "--json")
	var report status.Report
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil || len(report.Checks) != 1 || report.Satisfied != (want == status.Pass) {
		t.Fatalf("fresh-process status: %+v %v", report, err)
	}
	row := report.Checks[0]
	if row.State != want || row.Record == nil || row.Record.Inputs.Policy != receipt.ToolFilesPolicy {
		t.Fatalf("want %s with tool policy, got %+v", want, row)
	}
	return row
}

func TestToolArtifactBindingCLI(t *testing.T) {
	binary := buildContextCLI(t)
	t.Run("lifecycle", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			invokeContextCLI(t, binary, root, "", 0, "check")
			initial := cliToolStatus(t, binary, root, status.Pass)
			link, err := os.Readlink(filepath.Join(root, "input.txt"))
			if err != nil {
				t.Fatal(err)
			}
			saved := cliSymlinkRead(t, root, ".naru/state/checks/c.json")
			write(t, root, "data/selected.txt", "changed selected symlink target")
			want := status.Pass
			if mode == "combined" {
				want = status.Stale
			}
			cliToolStatus(t, binary, root, want)
			write(t, root, "data/selected.txt", "stable selected target")
			cliToolStatus(t, binary, root, status.Pass)
			if !bytes.Equal(saved, cliSymlinkRead(t, root, ".naru/state/checks/c.json")) {
				t.Fatal("read-only target mutation changed authority")
			}
			write(t, root, "data/target.txt", "changed outside input globs")
			changed := cliToolStatus(t, binary, root, status.Stale)
			if changed.CurrentHash == initial.CurrentHash || changed.Record.Inputs.Before.FileCount != 1 {
				t.Fatal("target bytes were not bound separately from selected entry count")
			}
			if got, err := os.Readlink(filepath.Join(root, "input.txt")); err != nil || got != link {
				t.Fatalf("target edit changed link text: %q %v", got, err)
			}
			cliSymlinkRejectTarget(t, root)
			row := cliToolStatus(t, binary, root, status.InputError)
			if row.Reason != "binding_target_rejected" || !bytes.Equal(saved, cliSymlinkRead(t, root, ".naru/state/checks/c.json")) {
				t.Fatal("current rejection was unsafe or changed saved authority")
			}
			invokeContextCLI(t, binary, root, "", 1, "check")
			row = cliToolStatus(t, binary, root, status.NotRun)
			if row.Reason != "binding_target_rejected" || row.Record.Inputs.Before != (receipt.InputDigest{}) || row.Record.Inputs.After != nil || row.Record.Inputs.Validity != receipt.InputsUnobserved || row.Record.Execution.ExitCode != nil || row.Record.Execution.Unavailable != nil || row.Record.Execution.DurationMS == nil || *row.Record.Execution.DurationMS != 0 {
				t.Fatalf("durable denial invented execution: %+v", row.Record)
			}
			if got := string(cliSymlinkRead(t, root, "invoked")); got != "started" {
				t.Fatalf("rejected command launched: %q", got)
			}
			cliSymlinkRestoreTarget(t, root)
			cliToolStatus(t, binary, root, status.NotRun)
			invokeContextCLI(t, binary, root, "", 0, "check")
			cliToolStatus(t, binary, root, status.Pass)
			if got := string(cliSymlinkRead(t, root, "invoked")); got != "startedstarted" {
				t.Fatalf("explicit rerun not observed: %q", got)
			}
		})
	})
	t.Run("consumer_parity", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			invokeContextCLI(t, binary, root, "", 0, "check")
			assertConsumers := func(want status.State) {
				t.Helper()
				cliToolStatus(t, binary, root, want)
				code, stopCode := 1, 2
				if want == status.Pass {
					code, stopCode = 0, 0
				}
				for _, args := range [][]string{{"status"}, {"status", "--markdown"}} {
					r := invokeContextCLI(t, binary, root, "", code, args...)
					if !strings.Contains(strings.ToLower(r.stdout), string(want)) {
						t.Fatalf("%v omitted %s: %+v", args, want, r)
					}
				}
				invokeContextCLI(t, binary, root, "", stopCode, "gate", "stop")
				invokeContextCLI(t, binary, root, "", code, "gate", "pre-push")
			}
			assertConsumers(status.Pass)
			write(t, root, "data/target.txt", "changed")
			assertConsumers(status.Stale)
			cliSymlinkRejectTarget(t, root)
			assertConsumers(status.InputError)
			invokeContextCLI(t, binary, root, "", 1, "check")
			assertConsumers(status.NotRun)
			cliSymlinkRestoreTarget(t, root)
			assertConsumers(status.NotRun)
			invokeContextCLI(t, binary, root, "", 0, "check")
			assertConsumers(status.Pass)
		})
	})
	t.Run("selection_only", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			cliSymlinkDenyContentRead(t, root)
			selected := readInputsReport(t, invokeContextCLI(t, binary, root, "", 0, "inputs", "--json", "c"))
			if selected.Selection == nil || len(selected.Selection.Files) != 1 || selected.Selection.Files[0] != "input.txt" {
				t.Fatalf("selection did not expose only the selected relative inventory: %+v", selected)
			}
			ready := readDoctorReport(t, invokeContextCLI(t, binary, root, "", 0, "doctor", "--json"))
			if !ready.Ready || len(ready.Checks) != 1 || ready.Checks[0].InputCount == nil || *ready.Checks[0].InputCount != 1 {
				t.Fatalf("doctor captured target bytes: %+v", ready)
			}
			for _, args := range [][]string{{"inputs", "c"}, {"doctor"}} {
				invokeContextCLI(t, binary, root, "", 0, args...)
			}
			entries, err := os.ReadDir(filepath.Join(root, ".naru"))
			if err != nil || len(entries) != 1 || entries[0].Name() != "config.yaml" {
				t.Fatalf("selection-only operation published state: %v %v", entries, err)
			}
			if _, err := os.Lstat(filepath.Join(root, "invoked")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("selection-only operation launched a command: %v", err)
			}
		})
	})
	t.Run("privacy", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			write(t, root, ".naru/config.yaml", cliToolConfig(mode)+cliToolSurface(mode))
			write(t, root, "output.json", `{"schema":1,"items":[]}`)
			invokeContextCLI(t, binary, root, "", 0, "check")
			invokeContextCLI(t, binary, root, "", 0, "baseline", "extract", "api")
			outside := t.TempDir()
			const targetName = "ABSOLUTE-LINK-TEXT-CANARY-0f7a9b"
			const content = "FORBIDDEN-TARGET-CONTENT-80b67d"
			write(t, outside, targetName, content)
			absolute := filepath.Join(outside, targetName)
			if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
				t.Fatal(err)
			}
			cliSymlink(t, root, absolute, "data/target.txt")
			for _, tc := range []struct {
				code int
				args []string
			}{
				{1, []string{"status", "--json"}}, {1, []string{"check", "--verbose"}},
				{1, []string{"status"}}, {1, []string{"status", "--json"}}, {1, []string{"status", "--markdown"}},
				{2, []string{"gate", "stop"}}, {1, []string{"gate", "pre-push"}},
				{1, []string{"baseline", "extract", "--json", "api"}},
				{64, []string{"relay", "new", "c", "--target", "fixture", "--artifact", "execution.log", "--json"}},
				{0, []string{"inputs", "--json", "c"}}, {0, []string{"doctor", "--json"}},
			} {
				r := invokeContextCLI(t, binary, root, "", tc.code, tc.args...)
				for _, forbidden := range []string{root, outside, absolute, targetName, content} {
					if strings.Contains(r.stdout+r.stderr, forbidden) {
						t.Fatalf("bound diagnostic leaked private target in %v", tc.args)
					}
				}
			}
			if string(cliSymlinkRead(t, root, "invoked")) != "started" || string(cliSymlinkRead(t, root, "extracted")) != "extracted" {
				t.Fatal("rejected check or extractor launched")
			}
			// Only inspect persisted metadata: inventory and the link itself intentionally
			// retain relative names/raw link text, while trusted command output is separate.
			if err := filepath.WalkDir(filepath.Join(root, ".naru"), func(path string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				if !entry.Type().IsRegular() {
					t.Fatalf("unexpected nonregular persisted state: %s", path)
				}
				data, err := os.ReadFile(path) // #nosec G304 G122 -- Synthetic regular state files with no concurrent writer; do not follow the fixture's rejected link.
				if err != nil {
					return err
				}
				for _, forbidden := range []string{root, outside, absolute, targetName, content} {
					if bytes.Contains(data, []byte(forbidden)) {
						t.Errorf("private target persisted in %s", path)
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			state, err := (baseline.Store{Root: root}).Current("api")
			if err != nil || state == nil || state.Phase != "failed" || state.Snapshot != nil {
				t.Fatalf("rejected extractor retained candidate: %+v %v", state, err)
			}
			trusted := cliToolProject(t, mode)
			const output = "TRUSTED-COMMAND-OUTPUT-IS-NOT-REDACTED"
			write(t, trusted, ".naru/config.yaml", strings.Replace(cliToolConfig(mode), "printf started >> invoked", "printf "+output, 1))
			r := invokeContextCLI(t, binary, trusted, "", 0, "check", "--verbose")
			if !strings.Contains(r.stdout+r.stderr, output) {
				t.Fatal("trusted command output was redacted")
			}
		})
	})
	t.Run("empty_selection", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			write(t, root, ".naru/config.yaml", strings.Replace(cliToolConfig(mode), "[input.txt]", "[missing/**]", 1))
			r := invokeContextCLI(t, binary, root, "", 64, "check")
			if !strings.Contains(r.stdout+r.stderr, "inputs match no files") {
				t.Fatalf("tools rescued empty inputs: %+v", r)
			}
			if _, err := os.Lstat(filepath.Join(root, "invoked")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("empty selection launched")
			}
		})
	})
	t.Run("unused_artifact", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			// Presence prerequisites remain independent from artifact freshness.
			write(t, root, ".naru/config.yaml", cliToolConfig(mode)+"    requires: {tools: [sh]}\n")
			// Both an ordinary data artifact and an executable canary are valid. Neither
			// is invoked by the configured command, and binding makes no usage claim.
			for _, executable := range []bool{false, true} {
				write(t, root, "data/target.txt", "#!/bin/sh\nprintf forbidden > artifact-invoked\n")
				if executable && runtime.GOOS != "windows" {
					if err := os.Chmod(filepath.Join(root, "data/target.txt"), 0o700); err != nil { // #nosec G302 -- Deliberately executable canary proves observation does not execute a declared artifact.
						t.Fatal(err)
					}
				}
				invokeContextCLI(t, binary, root, "", 0, "check")
				row := cliToolStatus(t, binary, root, status.Pass)
				if row.Record.Inputs.Before.FileCount != 1 {
					t.Fatal("artifact inflated selected count")
				}
				if _, err := os.Lstat(filepath.Join(root, "artifact-invoked")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("bound artifact executed")
				}
			}
			invoked := cliSymlinkRead(t, root, "invoked")
			cliSymlinkRejectTarget(t, root)
			invokeContextCLI(t, binary, root, "", 1, "check")
			if row := cliToolStatus(t, binary, root, status.NotRun); row.Reason != "binding_target_rejected" {
				t.Fatalf("required sh bypassed artifact eligibility: %+v", row)
			}
			if !bytes.Equal(invoked, cliSymlinkRead(t, root, "invoked")) {
				t.Fatal("ineligible artifact launched despite presence-only prerequisite")
			}
		})
	})
	t.Run("workdir_and_pack", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			write(t, root, "work/output.json", `{"schema":1,"items":[]}`)
			write(t, root, "work/data/target.txt", "workdir decoy")
			write(t, root, "packs/demo/data/target.txt", "pack decoy")
			write(t, root, ".naru/config.yaml", "version: 1\ndefault_mode: m\npacks: [packs/demo/pack.yaml]\nmodes: {m: [demo.c]}\n")
			pack := "schema: 1\nid: demo\nversion: 1.0.0\nchecks:\n  c:\n    run: 'printf started >> invoked'\n    workdir: work\n    inputs: [input.txt]\n    bind: " + cliToolBinding(mode) + "\nsurfaces:\n  api:\n    run: cat output.json\n    workdir: work\n    inputs: [input.txt, work/output.json]\n    extractor_version: v1\n    bind: " + cliToolBinding(mode) + "\n"
			write(t, root, "packs/demo/pack.yaml", pack)
			invokeContextCLI(t, binary, root, "", 0, "check")
			invokeContextCLI(t, binary, root, "", 0, "baseline", "extract", "demo.api")
			if string(cliSymlinkRead(t, root, "work/invoked")) != "started" {
				t.Fatal("command did not use configured workdir")
			}
			write(t, root, "work/data/target.txt", "changed workdir decoy")
			cliToolStatus(t, binary, root, status.Pass)
			if _, err := baseline.Diff(root, "demo.api"); err != nil {
				t.Fatalf("workdir decoy bound: %v", err)
			}
			write(t, root, "data/target.txt", "changed root artifact")
			cliToolStatus(t, binary, root, status.Stale)
			if _, err := baseline.Diff(root, "demo.api"); !errors.Is(err, baseline.ErrStale) {
				t.Fatalf("surface did not bind root artifact: %v", err)
			}
		})
	})
}
func TestToolArtifactBindingApprovalReinspection(t *testing.T) {
	binary := buildContextCLI(t)
	cliToolModes(t, func(t *testing.T, mode string) {
		for _, consumer := range []string{"baseline", "policy"} {
			for _, change := range []string{"content", "rejected_artifact"} {
				t.Run(consumer+"/"+change, func(t *testing.T) {
					root := cliToolProject(t, mode)
					var approve func(Env) error
					var token, authority string
					if consumer == "baseline" {
						write(t, root, ".naru/config.yaml", cliToolConfig(mode)+cliToolSurface(mode))
						write(t, root, "output.json", `{"schema":1,"items":[]}`)
						invokeContextCLI(t, binary, root, "", 0, "baseline", "extract", "api")
						preview, err := baseline.Diff(root, "api")
						if err != nil {
							t.Fatal(err)
						}
						if _, err := baseline.Approve(context.Background(), root, "api", *preview, "reviewer", "initial authority"); err != nil {
							t.Fatal(err)
						}
						token, authority = "approve empty "+preview.NewDigest, ".naru/baselines/api.json" // #nosec G101 -- Human review confirmation of a public candidate digest, not a credential.
						approve = func(env Env) error {
							_, err := reviewBaseline(context.Background(), root, "api", env)
							return err
						}
					} else {
						write(t, root, ".naru/config.yaml", strings.Replace(policyFixtureConfig, "inputs: [findings.json]\n    extractor_version", "inputs: [findings.json, input.txt]\n    bind: "+cliToolBinding(mode)+"\n    extractor_version", 1))
						write(t, root, ".naru/policy.yml", policyIndexFixture)
						for rel, text := range map[string]string{"adapter.sh": "cat findings.json\n", "rules.json": "{}", "rationale.md": "fixture", "fixtures/pass/input.txt": "pass", "fixtures/fail/input.txt": "fail"} {
							write(t, root, rel, text)
						}
						write(t, root, "findings.json", policyFixtureOutput(t, true))
						invokeContextCLI(t, binary, root, "", 1, "policy", "check")
						preview, err := policy.Preview(root, "bootstrap")
						if err != nil {
							t.Fatal(err)
						}
						if _, err := policy.Approve(root, *preview, "reviewer", "initial authority", context.Background()); err != nil {
							t.Fatal(err)
						}
						write(t, root, "findings.json", policyFixtureOutput(t, false))
						invokeContextCLI(t, binary, root, "", 0, "policy", "check")
						preview, err = policy.Preview(root, "reduction")
						if err != nil {
							t.Fatal(err)
						}
						token, authority = "reduction empty "+preview.Report.CandidateDigest, ".naru/policy-baseline.json" // #nosec G101 -- Human review confirmation of a public candidate digest, not a credential.
						approve = func(env Env) error {
							_, err := reviewPolicy(context.Background(), root, "reduction", env)
							return err
						}
					}
					before := cliSymlinkRead(t, root, authority)
					mutated := false
					input := &symlinkReviewInput{Reader: strings.NewReader("reviewer\nreview artifact\n" + token + "\n"), mutate: func() error {
						mutated = true
						target := filepath.Join(root, "data/target.txt")
						if change == "content" {
							return os.WriteFile(target, []byte("changed after preview"), 0o600) // #nosec G703 -- Fixed synthetic target modified at the test-owned review boundary.
						}
						if err := os.Remove(target); err != nil {
							return err
						}
						return os.Mkdir(target, 0o700)
					}}
					var output bytes.Buffer
					err := approve(Env{Stdin: input, Stderr: &output})
					if input.err != nil {
						t.Fatalf("review mutation failed: %v", input.err)
					}
					if !mutated {
						t.Fatalf("fixture never reached approval prompt: %v", err)
					}
					if change == "rejected_artifact" {
						if observation.ContextReason(err) != "binding_target_rejected" {
							t.Fatalf("approval failed without reobserving artifact: %v", err)
						}
					} else if !errors.Is(err, baseline.ErrStale) && !errors.Is(err, policy.ErrStale) {
						t.Fatalf("approval failed without reobserving stale source: %v", err)
					}
					if err != nil && strings.Contains(err.Error(), root) {
						t.Fatalf("approval error exposed project path: %v", err)
					}
					if !bytes.Equal(before, cliSymlinkRead(t, root, authority)) {
						t.Fatal("approval race changed authority")
					}
				})
			}
		}

	})
	t.Run("native_cli", func(t *testing.T) { toolNativeApprovalReinspection(t, binary) })
}
