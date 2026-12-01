//go:build windows && amd64

package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/observation"
)

var launcherContextCases = []string{
	"argument_boundaries", "space_unicode_paths", "relative_executable_other_cwd",
	"drive_relative_lookup", "root_relative_lookup", "ambient_lookup_captured_env",
	"last_value_duplicates", "declared_duplicate_rejection", "unicode_name_folding",
	"drive_entries", "non_key_and_empty_entries", "systemroot/present", "systemroot/empty",
	"systemroot/absent", "missing_executable", "bad_cwd", "errdot",
	"nul/executable", "nul/argument", "nul/cwd", "nul/environment",
}

func TestWindowsLauncherLaunchContext(t *testing.T) {
	for _, name := range launcherContextCases {
		t.Run(name, func(t *testing.T) { launcherIsolated(t, "context-controller", name, nil) })
	}
}

func launcherCopyImage(t *testing.T, path string) {
	t.Helper()
	exe, err := os.Executable()
	jobRequire(t, err)
	data, err := os.ReadFile(exe) // #nosec G304 -- Own native test executable, copied only into a test-owned directory.
	jobRequire(t, err)
	jobRequire(t, os.MkdirAll(filepath.Dir(path), 0700)) // #nosec G703 -- Parent of the fixed image path in a test-owned temporary directory.
	jobRequire(t, os.WriteFile(path, data, 0600))        // #nosec G703 -- Fixed fixture filename under a test-owned temporary directory; Windows does not require a Unix executable bit.
}

// Environment/cwd mutation is confined to this isolated fixture controller.
// Differential observations come from actual children, never Cmd.Environ().
func launcherContextCase(t *testing.T, name, dir string) {
	s := launcherSpec(t, "snapshot", "")
	s.Dir = dir
	s.Stdin = []byte("captured request\n")
	if name == "declared_duplicate_rejection" {
		root, _ := stateProject(t, "exit 0")
		cfg := contextConfig(t, root, "exit 0", contextBinding)
		for _, env := range [][]string{{"BUILD_MODE=dev", "build_mode=dev"}, {"BUILD_MODE=dev", "build_mode=prod"}} {
			_, err := observation.Check(root, cfg, "c", observation.Local, &observation.Context{Env: env, OS: "windows", Arch: "amd64"})
			if observation.ContextReason(err) != "context_env_ambiguous" {
				t.Fatalf("normalization hid declared duplicate: %v", err)
			}
		}
		return
	}
	switch name {
	case "argument_boundaries":
		s.Args[0] = "sh"
		s.Args = append(s.Args, "", "two words", "tab\there", `quote"inside`, `backslash\`, `space tail \`, "유니코드", "printf '%s' \"$VALUE\"; exit 7")
	case "space_unicode_paths":
		s.Path = filepath.Join(dir, "space 한글", "native fixture.exe")
		launcherCopyImage(t, s.Path)
		s.Dir = filepath.Dir(s.Path)
	case "relative_executable_other_cwd":
		s.Dir = filepath.Join(dir, "target")
		launcherCopyImage(t, filepath.Join(s.Dir, "nested", "fixture.exe"))
		s.Path = `.\nested\fixture`
	case "drive_relative_lookup":
		jobRequire(t, os.Chdir(dir))
		s.Dir = filepath.Join(dir, "different cwd")
		launcherCopyImage(t, filepath.Join(s.Dir, "fixture.exe"))
		s.Path = filepath.VolumeName(dir) + "fixture.exe"
	case "root_relative_lookup":
		full := filepath.Join(dir, "fixture.exe")
		launcherCopyImage(t, full)
		s.Path = strings.TrimPrefix(full, filepath.VolumeName(full))
	case "ambient_lookup_captured_env":
		toolDir := filepath.Join(dir, "tools")
		launcherCopyImage(t, filepath.Join(toolDir, "lookup-fixture.exe"))
		s.Env = append(s.Env, "PATH=Z:\\captured-unavailable-path", "PATHEXT=.INVALID")
		jobRequire(t, os.Setenv("PATH", toolDir))
		jobRequire(t, os.Setenv("PATHEXT", ".EXE"))
		s.Path = "lookup-fixture"
	case "last_value_duplicates":
		s.Env = append(s.Env, "NARU_CASE=first", "naru_case=last", "NARU_OTHER=kept")
	case "unicode_name_folding":
		s.Env = append(s.Env, "K=first", "K=last", "S=ascii", "ſ=long-s")
	case "drive_entries":
		s.Env = append(s.Env, "=C:=C:\\first", "=c:=C:\\last")
	case "non_key_and_empty_entries":
		s.Env = append(s.Env, "", "NO_EQUALS", "=", "=NO_SECOND_EQUALS", "")
	case "systemroot/present", "systemroot/empty", "systemroot/absent":
		root := os.Getenv("SYSTEMROOT")
		for i := len(s.Env) - 1; i >= 0; i-- {
			key, _, _ := strings.Cut(s.Env[i], "=")
			if strings.EqualFold(key, "SYSTEMROOT") {
				s.Env = append(s.Env[:i], s.Env[i+1:]...)
			}
		}
		if name == "systemroot/present" {
			s.Env = append(s.Env, "sYsTeMrOoT="+root)
		}
		if name == "systemroot/empty" {
			s.Env = append(s.Env, "SYSTEMROOT=")
		}
		if name == "systemroot/absent" {
			jobRequire(t, os.Unsetenv("SYSTEMROOT"))
			s.Env = observation.Capture().Env
			jobRequire(t, os.Setenv("SYSTEMROOT", "late-ambient-must-not-escape"))
		}
	case "missing_executable":
		s.Path = filepath.Join(dir, "missing.exe")
	case "bad_cwd":
		s.Dir = filepath.Join(dir, "missing-directory")
	case "errdot":
		launcherCopyImage(t, filepath.Join(dir, "dot-fixture.exe"))
		jobRequire(t, os.Chdir(dir))
		jobRequire(t, os.Setenv("PATH", "."))
		jobRequire(t, os.Setenv("PATHEXT", ".EXE"))
		jobRequire(t, os.Setenv("GODEBUG", "execerrdot=1"))
		jobRequire(t, os.Unsetenv("NoDefaultCurrentDirectoryInExePath"))
		s.Path = "dot-fixture"
	case "nul/executable":
		s.Path += "\x00bad"
	case "nul/argument":
		s.Args = append(s.Args, "bad\x00argument")
	case "nul/cwd":
		s.Dir += "\x00bad"
	case "nul/environment":
		s.Env = append(s.Env, "NARU_NUL=bad\x00value")
	default:
		t.Fatalf("unhandled context case %s", name)
	}
	var native, nativeErr, reference, referenceErr bytes.Buffer
	s.Stdout, s.Stderr = &native, &nativeErr
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Path, s.Args[1:]...) // #nosec G204 G702 -- Test-owned image or deliberate invalid-path cases, using Go's reference launcher with a fixed fixture argv.
	cmd.Args, cmd.Dir, cmd.Env, cmd.Stdin = s.Args, s.Dir, s.Env, bytes.NewReader(s.Stdin)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &reference, &referenceErr, launcherBudget
	err := cmd.Run()
	r := runWindowsShell(ctx, s)
	if name == "missing_executable" || name == "bad_cwd" || name == "errdot" || strings.HasPrefix(name, "nul/") {
		if err == nil || r.LaunchErr == nil || r.Creation != windowsNotCreated || r.Cleanup != windowsCleanupNoProcess || native.Len() != 0 {
			t.Fatalf("Go/native rejection: go=%v native=%+v", err, r)
		}
		if name == "errdot" && (!errors.Is(err, exec.ErrDot) || !errors.Is(r.LaunchErr, exec.ErrDot)) {
			t.Fatalf("ErrDot mismatch: go=%v native=%v", err, r.LaunchErr)
		}
		return
	}
	if name == "non_key_and_empty_entries" && err != nil {
		// Some Windows hosts reject malformed environment entries at creation.
		// That is parity only when both launchers reject before creating a child
		// with the same native error; an arbitrary fixture failure is not parity.
		var nativeError syscall.Errno
		if cmd.Process != nil || !errors.As(err, &nativeError) || !errors.Is(r.LaunchErr, nativeError) ||
			r.Creation != windowsNotCreated || r.Cleanup != windowsCleanupNoProcess || native.Len() != 0 {
			t.Fatalf("malformed environment rejection differs: Go=%v native=%+v", err, r)
		}
		return
	}
	jobRequire(t, err)
	launcherNatural(t, r, 0)
	var want, got launcherSnapshot
	jobRequire(t, json.Unmarshal(reference.Bytes(), &want))
	jobRequire(t, json.Unmarshal(native.Bytes(), &got))
	if !reflect.DeepEqual(got, want) || nativeErr.Len() != 0 || referenceErr.Len() != 0 {
		t.Fatalf("Go/native child observations differ: argv_equal=%t cwd_equal=%t env_equal=%t input_equal=%t stderr_bytes=%d/%d", reflect.DeepEqual(got.Args, want.Args), got.Dir == want.Dir, reflect.DeepEqual(got.Env, want.Env), got.Input == want.Input, referenceErr.Len(), nativeErr.Len())
	}
	if !reflect.DeepEqual(got.Args, s.Args) || got.Input != string(s.Stdin) {
		t.Fatalf("actual child argv/stdin differs: argv_equal=%t stdin_bytes=%d/%d", reflect.DeepEqual(got.Args, s.Args), len(got.Input), len(s.Stdin))
	}
	if name == "systemroot/absent" && strings.Contains(strings.Join(got.Env, "\n"), "late-ambient-must-not-escape") {
		t.Fatal("child environment recaptured late ambient state")
	}
	if name == "ambient_lookup_captured_env" && !strings.Contains(strings.Join(got.Env, "\n"), "PATH=Z:\\captured-unavailable-path") {
		t.Fatal("lookup environment replaced captured child environment")
	}
	if name == "systemroot/empty" {
		// An explicitly empty capture still uses an owned, terminated block.
		// Materialize the same absent SYSTEMROOT for the reference, rather than
		// letting exec.Cmd supplement it from the controller's environment.
		native.Reset()
		reference.Reset()
		s.Env = []string{}
		cmd = exec.CommandContext(ctx, s.Path, s.Args[1:]...) // #nosec G204 G702 -- Same fixed native snapshot fixture as above.
		cmd.Args, cmd.Dir, cmd.Env, cmd.Stdin = s.Args, s.Dir, []string{"SYSTEMROOT="}, bytes.NewReader(s.Stdin)
		cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &reference, &referenceErr, launcherBudget
		jobRequire(t, cmd.Run())
		launcherNatural(t, runWindowsShell(ctx, s), 0)
		jobRequire(t, json.Unmarshal(reference.Bytes(), &want))
		jobRequire(t, json.Unmarshal(native.Bytes(), &got))
		if !reflect.DeepEqual(got, want) || nativeErr.Len() != 0 || referenceErr.Len() != 0 {
			t.Fatalf("explicitly empty environment differs: argv_equal=%t cwd_equal=%t env_equal=%t input_equal=%t", reflect.DeepEqual(got.Args, want.Args), got.Dir == want.Dir, reflect.DeepEqual(got.Env, want.Env), got.Input == want.Input)
		}
	}
}
