package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/policy"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/status"
)

const cliSymlinkBinding = `{version: 1, symlinks: in-root-files}`
const cliSymlinkConfig = "version: 1\ndefault_mode: m\nmodes: {m: [c]}\ngate: {max_repeats: 0}\nchecks:\n  c:\n    run: 'printf started >> invoked'\n    inputs: [input.txt]\n    bind: " + cliSymlinkBinding + "\n"
const cliSymlinkSurface = "surfaces:\n  api:\n    run: 'printf extracted >> extracted; cat output.json'\n    inputs: [input.txt, output.json]\n    extractor_version: v1\n    bind: " + cliSymlinkBinding + "\n"

func cliSymlink(t *testing.T, root, target, name string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(target), filepath.Join(root, name)); err != nil {
		t.Fatalf("required real file symlink (NARU_SYMLINK_ACCEPTANCE=%s): %v", os.Getenv("NARU_SYMLINK_ACCEPTANCE"), err)
	}
}

func cliSymlinkProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, ".naru/config.yaml", cliSymlinkConfig)
	write(t, root, "data/target.txt", "original")
	cliSymlink(t, root, "data/target.txt", "input.txt")
	return root
}

func cliSymlinkRead(t *testing.T, root, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- Fixed launch markers and authority beneath a synthetic test-owned root.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func cliSymlinkRejectTarget(t *testing.T, root string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "data/target.txt"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func cliSymlinkRestoreTarget(t *testing.T, root string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, root, "data/target.txt", "original")
}

func cliSymlinkStatus(t *testing.T, binary, root string, want status.State) status.CheckStatus {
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
	if row.State != want || row.Record == nil || row.Record.Inputs.Policy != receipt.SymlinkFilesPolicy {
		t.Fatalf("want %s with symlink policy, got %+v", want, row)
	}
	return row
}

func TestSymlinkBindingCLI(t *testing.T) {
	binary := buildContextCLI(t)
	t.Run("lifecycle", func(t *testing.T) {
		root := cliSymlinkProject(t)
		invokeContextCLI(t, binary, root, "", 0, "check")
		initial := cliSymlinkStatus(t, binary, root, status.Pass)
		link, err := os.Readlink(filepath.Join(root, "input.txt"))
		if err != nil {
			t.Fatal(err)
		}
		saved := cliSymlinkRead(t, root, ".naru/state/checks/c.json")
		write(t, root, "data/target.txt", "changed outside input globs")
		changed := cliSymlinkStatus(t, binary, root, status.Stale)
		if changed.CurrentHash == initial.CurrentHash || changed.Record.Inputs.Before.FileCount != 1 {
			t.Fatal("target bytes were not bound separately from selected entry count")
		}
		if got, err := os.Readlink(filepath.Join(root, "input.txt")); err != nil || got != link {
			t.Fatalf("target edit changed link text: %q %v", got, err)
		}
		cliSymlinkRejectTarget(t, root)
		row := cliSymlinkStatus(t, binary, root, status.InputError)
		if row.Reason != "binding_target_rejected" || !bytes.Equal(saved, cliSymlinkRead(t, root, ".naru/state/checks/c.json")) {
			t.Fatal("current rejection was unsafe or changed saved authority")
		}
		invokeContextCLI(t, binary, root, "", 1, "check")
		row = cliSymlinkStatus(t, binary, root, status.NotRun)
		if row.Reason != "binding_target_rejected" || row.Record.Inputs.Before != (receipt.InputDigest{}) || row.Record.Inputs.After != nil || row.Record.Inputs.Validity != receipt.InputsUnobserved || row.Record.Execution.ExitCode != nil || row.Record.Execution.Unavailable != nil || row.Record.Execution.DurationMS == nil || *row.Record.Execution.DurationMS != 0 {
			t.Fatalf("durable denial invented execution: %+v", row.Record)
		}
		if got := string(cliSymlinkRead(t, root, "invoked")); got != "started" {
			t.Fatalf("rejected command launched: %q", got)
		}
		cliSymlinkRestoreTarget(t, root)
		cliSymlinkStatus(t, binary, root, status.NotRun)
		invokeContextCLI(t, binary, root, "", 0, "check")
		cliSymlinkStatus(t, binary, root, status.Pass)
		if got := string(cliSymlinkRead(t, root, "invoked")); got != "startedstarted" {
			t.Fatalf("explicit rerun not observed: %q", got)
		}
	})
	t.Run("consumer_parity", func(t *testing.T) {
		root := cliSymlinkProject(t)
		invokeContextCLI(t, binary, root, "", 0, "check")
		assertConsumers := func(want status.State) {
			t.Helper()
			cliSymlinkStatus(t, binary, root, want)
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
	t.Run("selection_only", func(t *testing.T) {
		root := cliSymlinkProject(t)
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
	t.Run("privacy", func(t *testing.T) {
		root := cliSymlinkProject(t)
		write(t, root, ".naru/config.yaml", cliSymlinkConfig+cliSymlinkSurface)
		write(t, root, "output.json", `{"schema":1,"items":[]}`)
		invokeContextCLI(t, binary, root, "", 0, "check")
		invokeContextCLI(t, binary, root, "", 0, "baseline", "extract", "api")
		outside := t.TempDir()
		const targetName = "ABSOLUTE-LINK-TEXT-CANARY-0f7a9b"
		const content = "FORBIDDEN-TARGET-CONTENT-80b67d"
		write(t, outside, targetName, content)
		absolute := filepath.Join(outside, targetName)
		if err := os.Remove(filepath.Join(root, "input.txt")); err != nil {
			t.Fatal(err)
		}
		cliSymlink(t, root, absolute, "input.txt")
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
			for _, forbidden := range []string{absolute, targetName, content} {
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
			for _, forbidden := range []string{absolute, targetName, content} {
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
		trusted := cliSymlinkProject(t)
		const output = "TRUSTED-COMMAND-OUTPUT-IS-NOT-REDACTED"
		write(t, trusted, ".naru/config.yaml", strings.Replace(cliSymlinkConfig, "printf started >> invoked", "printf "+output, 1))
		r := invokeContextCLI(t, binary, trusted, "", 0, "check", "--verbose")
		if !strings.Contains(r.stdout+r.stderr, output) {
			t.Fatal("trusted command output was redacted")
		}
	})
}

// An ordinary content read blocks on the Unix FIFO or fails on the Windows
// sharing lock. Selection must succeed promptly without opening the target.
func cliSymlinkDenyContentRead(t *testing.T, root string) {
	t.Helper()
	target := filepath.Join(root, "data/target.txt")
	if runtime.GOOS != "windows" {
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("mkfifo", target).CombinedOutput(); err != nil { // #nosec G204 -- Fixed native fixture tool and test-owned target path.
			t.Fatalf("required blocking target fixture: %v %s", err, out)
		}
		if info, err := os.Lstat(target); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
			t.Fatalf("target is not a real FIFO: %v %v", info, err)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	const script = `$s = [System.IO.File]::Open($env:NARU_SYMLINK_TEST_TARGET, [System.IO.FileMode]::Open, [System.IO.FileAccess]::Read, [System.IO.FileShare]::None); [Console]::Out.WriteLine('ready'); [Console]::Out.Flush(); [Console]::In.ReadLine() | Out-Null; $s.Dispose()`
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script) // #nosec G204 -- Fixed Windows file-sharing fixture script; path passed only through environment.
	cmd.Env = append(os.Environ(), "NARU_SYMLINK_TEST_TARGET="+target)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := in.Close(); err != nil {
			t.Error(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("sharing fixture: %v %s", err, stderr.String())
		}
	})
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || strings.TrimSpace(line) != "ready" {
		t.Fatalf("required sharing denial not established: %q %v", line, err)
	}
	if file, err := os.Open(target); err == nil { // #nosec G304 -- Test-owned target must be denied by the real Windows sharing lock.
		if err := file.Close(); err != nil {
			t.Error(err)
		}
		t.Fatal("native target read was not denied")
	} else if !errors.Is(err, syscall.Errno(32)) { // Windows ERROR_SHARING_VIOLATION.
		t.Fatalf("target failed for a reason other than sharing denial: %v", err)
	}
}

// The review functions first produce a preview, then read the user's answer.
// Mutating on that first read exercises their existing reinspection boundary.
type symlinkReviewInput struct {
	io.Reader
	mutate func() error
	err    error
}

func (r *symlinkReviewInput) Read(p []byte) (int, error) {
	if r.mutate != nil {
		r.err = r.mutate()
		r.mutate = nil
	}
	if r.err != nil {
		return 0, r.err
	}
	return r.Reader.Read(p)
}

func TestSymlinkBindingApprovalReinspection(t *testing.T) {
	binary := buildContextCLI(t)
	for _, consumer := range []string{"baseline", "policy"} {
		for _, change := range []string{"content", "rejected_target"} {
			t.Run(consumer+"/"+change, func(t *testing.T) {
				root := cliSymlinkProject(t)
				var approve func(Env) error
				var token, authority string
				if consumer == "baseline" {
					write(t, root, ".naru/config.yaml", cliSymlinkConfig+cliSymlinkSurface)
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
					write(t, root, ".naru/config.yaml", strings.Replace(policyFixtureConfig, "inputs: [findings.json]\n    extractor_version", "inputs: [findings.json, input.txt]\n    bind: "+cliSymlinkBinding+"\n    extractor_version", 1))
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
				input := &symlinkReviewInput{Reader: strings.NewReader("reviewer\nreview target\n" + token + "\n"), mutate: func() error {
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
				if change == "rejected_target" {
					if observation.ContextReason(err) != "binding_target_rejected" {
						t.Fatalf("approval failed without reobserving target: %v", err)
					}
				} else if !errors.Is(err, baseline.ErrStale) && !errors.Is(err, policy.ErrStale) {
					t.Fatalf("approval failed without reobserving stale source: %v", err)
				}
				if !bytes.Equal(before, cliSymlinkRead(t, root, authority)) {
					t.Fatal("approval race changed authority")
				}
			})
		}
	}
}

func TestSymlinkBindingCLIBoundaries(t *testing.T) {
	binary := buildContextCLI(t)
	for _, kind := range []string{"invalid_declaration", "empty_selection"} {
		t.Run(kind, func(t *testing.T) {
			root := cliSymlinkProject(t)
			definition, code := strings.Replace(cliSymlinkConfig, cliSymlinkBinding, "{version: 1, symlinks: follow-everything}", 1), 64
			if kind == "empty_selection" {
				definition = strings.Replace(cliSymlinkConfig, "[input.txt]", "[missing/**]", 1)
			}
			write(t, root, ".naru/config.yaml", definition)
			r := invokeContextCLI(t, binary, root, "", code, "check")
			if kind == "empty_selection" && !strings.Contains(r.stdout+r.stderr, "inputs match no files") {
				t.Fatalf("empty selection changed meaning: %+v", r)
			}
			if _, err := os.Lstat(filepath.Join(root, "invoked")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("invalid or empty selection launched command")
			}
		})
	}
	t.Run("recognized_wrong_policy", func(t *testing.T) {
		root := cliSymlinkProject(t)
		invokeContextCLI(t, binary, root, "", 0, "check")
		row := cliSymlinkStatus(t, binary, root, status.Pass)
		original := *row.Record
		// The legacy envelope contains only evidence from this actual successful
		// execution. Decode it separately so unreadable bait cannot prove refusal.
		legacy := receipt.Receipt{Schema: receipt.Schema, Check: original.Check, Command: original.Execution.Command,
			InputsHash: original.Inputs.Before.Hash, FileCount: original.Inputs.Before.FileCount, FileSource: original.Inputs.Before.FileSource,
			Result: *original.Execution.Result, ExitCode: *original.Execution.ExitCode, Evidence: original.Provenance.Kind,
			StartedAt: original.StartedAt, FinishedAt: *original.FinishedAt, DurationMS: *original.Execution.DurationMS,
			LogPath: original.Execution.LogPath, NaruVersion: original.Execution.NaruVersion}
		if err := receipt.NewStore(root).Put(legacy); err != nil {
			t.Fatal(err)
		}
		legacyBytes := cliSymlinkRead(t, root, ".naru/receipts/c.json")
		if old, err := receipt.DecodeLegacy(legacyBytes, "c"); err != nil || old.InputsHash != original.Inputs.Before.Hash {
			t.Fatalf("legacy bait is not readable and matching: %+v %v", old, err)
		}
		for _, wrong := range []string{receipt.InputPolicy, receipt.PublicContextPolicy} {
			r := original
			r.Inputs.Policy = wrong // Keep both current matching input observations.
			if err := receipt.NewStateStore(root).Put(r); err != nil {
				t.Fatal(err)
			}
			before := cliSymlinkRead(t, root, ".naru/state/checks/c.json")
			result := invokeContextCLI(t, binary, root, "", 1, "status", "--json")
			var report status.Report
			if err := json.Unmarshal([]byte(result.stdout), &report); err != nil || report.Satisfied || len(report.Checks) != 1 {
				t.Fatalf("wrong-policy report: %+v %v", report, err)
			}
			got := report.Checks[0]
			if got.State != status.Incompatible || got.Reason != "policy_mismatch" || got.Receipt != nil || got.Record == nil || got.Record.Inputs.Before != original.Inputs.Before || *got.Record.Inputs.After != *original.Inputs.After {
				t.Fatalf("fresh binary accepted matching digests or legacy fallback: %+v", got)
			}
			invokeContextCLI(t, binary, root, "", 2, "gate", "stop")
			invokeContextCLI(t, binary, root, "", 1, "gate", "pre-push")
			if !bytes.Equal(before, cliSymlinkRead(t, root, ".naru/state/checks/c.json")) || !bytes.Equal(legacyBytes, cliSymlinkRead(t, root, ".naru/receipts/c.json")) {
				t.Fatal("wrong-policy inspection changed authority")
			}
		}
	})
}
