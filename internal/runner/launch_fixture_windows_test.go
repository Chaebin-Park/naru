//go:build windows && amd64

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const launcherBudget = 5 * time.Second

var errLauncherInjected = errors.New("injected launcher operation failure")

type launcherSnapshot struct {
	Args  []string
	Dir   string
	Env   []string
	Input string
}

func launcherFixtureArgs(role, dir, mode string, deadline time.Time) []string {
	// Stop testing's flag parser before the private positional fixture protocol.
	return []string{os.Args[0], "-test.run=^TestWindowsLauncherFixture$", "-test.timeout=3m", "--", role, dir, mode, strconv.FormatInt(deadline.UnixNano(), 10)}
}

func launcherSpec(t *testing.T, role, mode string) shellLaunchSpec {
	t.Helper()
	exe, err := os.Executable()
	jobRequire(t, err)
	dir := t.TempDir()
	return shellLaunchSpec{Path: exe, Args: launcherFixtureArgs(role, dir, mode, time.Now().Add(time.Minute)),
		Dir: dir, Env: append([]string(nil), os.Environ()...), NaturalDrain: launcherBudget, Cleanup: launcherBudget}
}

func launcherShell(t *testing.T, script string) shellLaunchSpec {
	t.Helper()
	s := launcherSpec(t, "exit", "0")
	cmd := exec.Command("sh", "-c", script) // #nosec G204 -- Fixed acceptance scripts; lookup only, the Cmd is never started.
	jobRequire(t, cmd.Err)
	s.Path, s.Args = cmd.Path, cmd.Args
	return s
}

func launcherQuoted(args []string) string {
	words := make([]string, len(args))
	for i, arg := range args {
		words[i] = "'" + strings.ReplaceAll(filepath.ToSlash(arg), "'", "'\\''") + "'"
	}
	return strings.Join(words, " ")
}

func launcherTreeSpec(t *testing.T, mode string) shellLaunchSpec {
	t.Helper()
	s := launcherSpec(t, "tree-root", mode)
	cmd := exec.Command("sh", "-c", launcherQuoted(s.Args)) // #nosec G204 -- Test-owned executable and individually quoted fixture arguments; lookup only.
	jobRequire(t, cmd.Err)
	s.Path, s.Args = cmd.Path, cmd.Args
	return s
}

func launcherRun(t *testing.T, s shellLaunchSpec) commandCompletion {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return runWindowsShell(ctx, s)
}

func launcherAsync(t *testing.T, l *windowsLauncher, ctx context.Context) <-chan commandCompletion {
	t.Helper()
	done := make(chan commandCompletion, 1)
	go func() { done <- l.run(ctx) }()
	return done
}

func launcherAwait(t *testing.T, done <-chan commandCompletion) commandCompletion {
	t.Helper()
	select {
	case result := <-done:
		return result
	case <-time.After(25 * time.Second):
		t.Fatal("launcher did not join within fixture deadline")
	}
	return commandCompletion{}
}

func launcherNatural(t *testing.T, r commandCompletion, code uint32) {
	t.Helper()
	if r.Creation != windowsCreated || r.Cleanup != windowsCleanupConfirmed || !r.ShellSignaled ||
		!r.ExitKnown || r.ExitCode != code || !r.JobEmpty || r.err() != nil || r.ProcessIncomplete ||
		r.OutputDrainExpired || r.TerminationRequested || !r.CleanupStartedAt.IsZero() {
		t.Fatalf("not natural completion: %+v; error=%v", r, r.err())
	}
	for i, s := range r.Streams {
		if s.Required && (!s.Done || s.ClosedByCleanup) {
			t.Fatalf("stream %d not naturally joined: %+v", i, s)
		}
	}
}

func launcherWitnesses(t *testing.T, s shellLaunchSpec) []syscall.Handle {
	t.Helper()
	var handles []syscall.Handle
	deadline := time.Now().Add(jobObserve)
	for _, role := range []string{"tree-child", "tree-grandchild"} {
		var id jobIdentity
		jobRequire(t, jobAwait(s.Dir, role+".json", &id, deadline))
		if id.Role != role {
			t.Fatal("wrong fixture role")
		}
		handles = append(handles, jobTestOpen(t, id, time.Unix(0, id.Deadline)))
	}
	return handles
}

func launcherObserveDead(t *testing.T, handles []syscall.Handle, deadline time.Time) {
	t.Helper()
	var err error
	for _, h := range handles {
		err = errors.Join(err, jobWait(h, deadline))
	}
	jobRequire(t, err)
}

// Native fixtures do not monitor their parent's death or pipes. Tree members
// keep their output handles without writing after readiness. Only a release
// file, native termination, or the failing safety deadline ends their lifetime.
func TestWindowsLauncherFixture(t *testing.T) {
	if len(os.Args) < 8 || os.Args[3] != "--" {
		return
	}
	role, dir, mode := os.Args[4], os.Args[5], os.Args[6]
	ns, err := strconv.ParseInt(os.Args[7], 10, 64)
	jobRequire(t, err)
	spec := jobSpec{role: role, dir: dir, deadline: time.Unix(0, ns)}
	maxLifetime := 3 * time.Minute
	if role == "churn-controller" {
		maxLifetime = (32*4*20 + 40 + 120) * time.Second
	}
	if time.Until(spec.deadline) <= 0 || time.Until(spec.deadline) > maxLifetime {
		t.Fatal("invalid fixture deadline")
	}
	if strings.HasSuffix(role, "-controller") {
		// Native fixture exit deliberately omits testing's PASS text. Keep any
		// nested t.TempDir allocations beneath the harness-owned directory so
		// its cleanup still removes them after this isolated process exits.
		t.Setenv("TMP", dir)
		t.Setenv("TEMP", dir)
	}
	switch role {
	case "exit":
		code, err := strconv.ParseUint(mode, 0, 32)
		jobRequire(t, err)
		syscall.ExitProcess(uint32(code))
	case "snapshot":
		input, err := io.ReadAll(os.Stdin)
		jobRequire(t, err)
		cwd, err := os.Getwd()
		jobRequire(t, err)
		jobRequire(t, json.NewEncoder(os.Stdout).Encode(launcherSnapshot{os.Args, cwd, os.Environ(), string(input)}))
	case "output":
		_, err := io.WriteString(os.Stdout, strings.Repeat("A", 2<<20))
		jobRequire(t, err)
		_, err = io.WriteString(os.Stderr, strings.Repeat("B", 2<<20))
		jobRequire(t, err)
	case "early-stdin":
		jobRequire(t, os.Stdin.Close())
		code, err := strconv.ParseUint(mode, 10, 32)
		jobRequire(t, err)
		syscall.ExitProcess(uint32(code))
	case "tree-root", "tree-child", "tree-grandchild":
		jobRequire(t, launcherFixtureTree(spec, mode))
		if role == "tree-root" && strings.HasPrefix(mode, "exit7") {
			syscall.ExitProcess(7)
		}
	case "context-controller":
		launcherContextCase(t, mode, dir)
	case "death-controller":
		jobRequire(t, launcherDeathController(spec, mode))
	case "nesting-controller":
		launcherNestingController(t, mode, dir)
	case "churn-controller":
		launcherChurnController(t)
	case "inheritance":
		launcherInheritanceChild(t, mode)
	default:
		t.Fatalf("unknown launcher fixture %q", role)
	}
	syscall.ExitProcess(0)
}

func launcherFixtureTree(spec jobSpec, mode string) error {
	if spec.role != "tree-root" && strings.Contains(mode, "closed") {
		if err := errors.Join(os.Stdout.Close(), os.Stderr.Close()); err != nil {
			return err
		}
	}
	if spec.role != "tree-grandchild" {
		role := "tree-child"
		if spec.role == "tree-child" {
			role = "tree-grandchild"
		}
		args := launcherFixtureArgs(role, spec.dir, mode, spec.deadline)
		cmd := exec.Command(args[0], args[1:]...) // #nosec G204 -- Same test executable and fixed fixture protocol.
		cmd.Dir, cmd.Env = spec.dir, os.Environ()
		if !strings.Contains(mode, "closed") {
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		// No waiter, pipe, or parent-exit policy controls this child.
		if err := cmd.Process.Release(); err != nil {
			return err
		}
	}
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return err
	}
	id, err := jobIdentify(self, uint32(os.Getpid()), spec) // #nosec G115 -- Windows GetCurrentProcessId is a DWORD; os.Getpid preserves it on amd64.
	if err != nil {
		return err
	}
	if err := jobWrite(spec.dir, spec.role+".json", id); err != nil {
		return err
	}
	emitted := false
	for time.Now().Before(spec.deadline) {
		name := "release-tree"
		if spec.role == "tree-root" {
			name = "exit-root"
		}
		release, err := jobSignal(spec.dir, name)
		if err != nil {
			return err
		}
		if release {
			return nil
		}
		if spec.role == "tree-root" && !emitted {
			emit, err := jobSignal(spec.dir, "emit-root")
			if err != nil {
				return err
			}
			if emit {
				if _, err := fmt.Fprint(os.Stdout, "tree ready\n"); err != nil {
					return err
				}
				emitted = true
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("launcher tree safety deadline expired")
}

func launcherIsolated(t *testing.T, role, mode string, outer []syscall.Handle) {
	t.Helper()
	// The harness may own an outer job for nesting tests, never for death tests.
	s := launcherSpec(t, role, mode)
	if len(outer) != 0 {
		t.Fatal("outer jobs must be established by the isolated controller")
	}
	budget := 2 * time.Minute
	if role == "churn-controller" {
		budget = (32*4*20 + 40 + 120) * time.Second
		s.Args[2] = "-test.timeout=" + budget.String()
		s.Args[7] = strconv.FormatInt(time.Now().Add(budget).UnixNano(), 10)
	}
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Path, s.Args[1:]...) // #nosec G204 -- Same test executable; finite controller deadline.
	cmd.Dir, cmd.Env, cmd.WaitDelay = s.Dir, s.Env, launcherBudget
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("isolated %s/%s: %v\n%s", role, mode, err, output)
	}
	t.Logf("isolated %s/%s: %s", role, mode, output)
}
