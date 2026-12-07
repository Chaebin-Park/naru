package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestCLIRejectsGitInspectionErrors(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q")
	write(t, root, "blocked/input.txt", "tracked input")
	write(t, root, "keep.txt", "selected control")
	git(t, root, "add", "--", "blocked/input.txt", "keep.txt")
	write(t, root, ".naru/config.yaml", "version: 1\ndefault_mode: m\nmodes: {m: [c]}\ngate: {max_repeats: 0}\nchecks:\n  c:\n    run: 'printf ran >> invoked'\n    inputs: [keep.txt, blocked/input.txt]\n")
	binary := buildContextCLI(t)
	invoke := func(code int, args ...string) result {
		return invokeContextCLI(t, binary, root, "", code, args...)
	}
	invoke(0, "check", "c")
	read := func(rel string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- Fixed fixture-relative marker and execution-state paths under a test-owned root.
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	const state = ".naru/state/checks/c.json"
	before := read(state)
	blocked := filepath.Join(root, "blocked")
	if err := os.Rename(blocked, filepath.Join(root, "saved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("blocked", blocked); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			// ERROR_PRIVILEGE_NOT_HELD is the documented Windows fixture gap.
			t.Skipf("symlink creation unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(blocked, "input.txt")); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fixture needs a non-absence inspection error: %v", err)
	}
	for _, tc := range []struct {
		code int
		args []string
	}{
		{70, []string{"inputs", "--json", "c"}},
		{70, []string{"check", "c"}},
		{70, []string{"status", "--json"}},
		{2, []string{"gate", "stop"}},
		{1, []string{"gate", "pre-push"}},
	} {
		r := invoke(tc.code, tc.args...)
		if !strings.Contains(r.stdout+r.stderr, "blocked/input.txt") {
			t.Fatalf("missing actionable input path: %+v", r)
		}
		if tc.args[0] == "inputs" {
			var report inputsReport
			if err := json.Unmarshal([]byte(r.stdout), &report); err != nil || report.Error == nil || report.Error.Code != "listing_error" || report.Selection != nil {
				t.Fatalf("listing error report: %+v, %v", report, err)
			}
		}
		if !bytes.Equal(before, read(state)) || string(read("invoked")) != "ran" {
			t.Fatal("failed inspection launched the command or replaced execution authority")
		}
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "saved"), blocked); err != nil {
		t.Fatal(err)
	}
	invoke(0, "check", "c")
	invoke(0, "status", "--json")
	invoke(0, "gate", "stop")
	invoke(0, "gate", "pre-push")
	if string(read("invoked")) != "ranran" || bytes.Equal(before, read(state)) {
		t.Fatal("restored inputs did not produce a fresh successful run")
	}
}
