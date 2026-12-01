package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/status"
)

const cliBinding = `{version: 1, env: [{name: BUILD_MODE, mode: public-value, values: [dev, prod], allow_absent: false}], platform: [os, arch]}`
const cliContextConfig = "version: 1\ndefault_mode: m\nmodes: {m: [c]}\ngate: {max_repeats: 0}\nchecks:\n  c:\n    run: 'printf started >> invoked; printf \"%s\\n\" \"$BUILD_MODE\"'\n    inputs: [input.txt]\n    bind: " + cliBinding + "\n"

func buildContextCLI(t *testing.T) string {
	t.Helper()
	name := "naru"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", binary, "../../cmd/naru").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	} // #nosec G204 -- Current CLI source built into the test-owned temporary directory.
	return binary
}
func invokeContextCLI(t *testing.T, binary, root, value string, want int, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...) // #nosec G204 -- Test-built CLI and fixed fixture argument lists.
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "BUILD_MODE="+value, "NARU_MODE=", "NARU_GATE=", "NARU_EVIDENCE=local", "CLAUDE_PROJECT_DIR=")
	cmd.Stdin = strings.NewReader(`{"stop_hook_active":false}`)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	r := result{code, out.String(), stderr.String()}
	if code != want {
		t.Fatalf("%v: want %d, got %+v", args, want, r)
	}
	return r
}
func TestContextBindingCLI(t *testing.T) {
	binary := buildContextCLI(t)
	root := t.TempDir()
	write(t, root, "input.txt", "input")
	write(t, root, ".naru/config.yaml", cliContextConfig)
	invoke := func(value string, want int, args ...string) result {
		return invokeContextCLI(t, binary, root, value, want, args...)
	}
	invoke("dev", 0, "check")
	for _, value := range []string{"dev", "prod", "rejected-canary"} {
		code, wantState := 1, status.Stale
		switch value {
		case "dev":
			code, wantState = 0, status.Pass
		case "rejected-canary":
			wantState = status.InputError
		}
		r := invoke(value, code, "status", "--json")
		var report status.Report
		if err := json.Unmarshal([]byte(r.stdout), &report); err != nil {
			t.Fatal(err)
		}
		if report.Satisfied != (code == 0) || len(report.Checks) != 1 || report.Checks[0].State != wantState || report.Checks[0].Record.Inputs.Policy != receipt.PublicContextPolicy {
			t.Fatalf("fresh-process report %+v", report)
		}
		for _, args := range [][]string{{"status"}, {"status", "--markdown"}} {
			r := invoke(value, code, args...)
			if !strings.Contains(strings.ToLower(r.stdout), string(wantState)) {
				t.Fatalf("output parity %+v", r)
			}
		}
		stopCode := 2
		if code == 0 {
			stopCode = 0
		}
		invoke(value, stopCode, "gate", "stop")
		invoke(value, code, "gate", "pre-push")
	}
	invoke("prod", 0, "check")
	invoke("prod", 0, "status")
	invoke("prod", 0, "gate", "stop")
	invoke("prod", 0, "gate", "pre-push")
	t.Run("diagnostics_remain_selection_only", func(t *testing.T) {
		fresh := t.TempDir()
		write(t, fresh, "input.txt", "input")
		write(t, fresh, ".naru/config.yaml", cliContextConfig)
		for _, args := range [][]string{{"inputs", "--json", "c"}, {"doctor", "--json"}} {
			invokeContextCLI(t, binary, fresh, "rejected-canary", 0, args...)
		}
		entries, err := os.ReadDir(filepath.Join(fresh, ".naru"))
		if err != nil || len(entries) != 1 || entries[0].Name() != "config.yaml" {
			t.Fatalf("diagnostics captured or published context: %v %v", entries, err)
		}
	})
	t.Run("malformed_declaration", func(t *testing.T) {
		fresh := t.TempDir()
		write(t, fresh, "input.txt", "input")
		write(t, fresh, ".naru/config.yaml", strings.Replace(cliContextConfig, cliBinding, "null", 1))
		invokeContextCLI(t, binary, fresh, "dev", 64, "check")
		if _, err := os.Stat(filepath.Join(fresh, "invoked")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("invalid config launched")
		}
	})
}
func TestContextBindingPrivacy(t *testing.T) {
	const canary = "REJECTED-CONTEXT-NOT-FOR-STORAGE-0f7a9b"
	binary := buildContextCLI(t)
	root := t.TempDir()
	write(t, root, "input.txt", "input")
	write(t, root, "surface.json", `{"schema":1,"items":[]}`)
	write(t, root, ".naru/config.yaml", cliContextConfig+"surfaces:\n  api:\n    run: 'printf extracted >> extracted; printf \"%s\\n\" \"$BUILD_MODE\" >&2; cat surface.json'\n    inputs: [input.txt, surface.json]\n    extractor_version: v1\n    bind: "+cliBinding+"\n")
	invokeContextCLI(t, binary, root, "dev", 0, "check")
	invokeContextCLI(t, binary, root, "dev", 0, "baseline", "extract", "api")
	for _, tc := range []struct {
		code int
		args []string
	}{
		{1, []string{"status", "--json"}}, {1, []string{"check", "--verbose"}}, {1, []string{"status"}}, {1, []string{"status", "--json"}}, {1, []string{"status", "--markdown"}}, {2, []string{"gate", "stop"}}, {1, []string{"gate", "pre-push"}}, {1, []string{"baseline", "extract", "--json", "api"}}, {64, []string{"relay", "new", "c", "--target", "fixture", "--artifact", "execution.log", "--json"}},
	} {
		r := invokeContextCLI(t, binary, root, canary, tc.code, tc.args...)
		if strings.Contains(r.stdout+r.stderr, canary) {
			t.Fatalf("context exposed in %v", tc.args)
		}
	}
	for _, rel := range []string{"invoked", "extracted"} {
		data, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- Fixed launch markers under a test-owned root.
		if err != nil {
			t.Fatal(err)
		}
		expected := "started"
		if rel == "extracted" {
			expected = "extracted"
		}
		if string(data) != expected {
			t.Fatalf("rejected command launched: %s", data)
		}
	}
	// Includes current/history evidence, log headers and tails, surface state,
	// hook output state and any relay files. No rejected value may be retained.
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path) // #nosec G304 G122 -- Synthetic test-owned tree without concurrent writers or symlinks; Go 1.23 has no os.Root.
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(canary)) {
			t.Errorf("rejected value stored in %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r, err := receipt.NewStateStore(root).Current("c")
	if err != nil || r == nil || r.Execution.Unavailable != nil || r.Inputs.Reason == nil || *r.Inputs.Reason != "context_env_value" {
		t.Fatalf("denial state %+v %v", r, err)
	}
}
