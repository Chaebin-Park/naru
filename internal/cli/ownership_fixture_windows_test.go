//go:build windows && amd64

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/status"
)

const ownershipObserve = 10 * time.Second
const ownershipWait = 45 * time.Second
const ownershipQuery = 0x1000

var ownershipKernel = syscall.NewLazyDLL("kernel32.dll")

type ownershipIdentity struct {
	Role     string
	PID      uint32
	Created  syscall.Filetime
	Deadline int64
}

func ownershipFixtureArgs(role, root, mode string, deadline time.Time) []string {
	return []string{os.Args[0], "-test.run=^TestWindowsOwnershipCLIFixture$", "-test.timeout=3m", "--", role, root, mode, strconv.FormatInt(deadline.UnixNano(), 10)}
}
func ownershipQuote(args []string) string {
	words := make([]string, len(args))
	for i, arg := range args {
		words[i] = "'" + strings.ReplaceAll(filepath.ToSlash(arg), "'", "'\\''") + "'"
	}
	return strings.Join(words, " ")
}
func ownershipCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func ownershipSignal(root, name string) error {
	return os.WriteFile(filepath.Join(root, name), []byte("release"), 0600) // #nosec G703 -- Test-owned temporary root and fixed role/release marker names; no production input.
}
func ownershipHas(root, name string) (bool, error) {
	_, err := os.Stat(filepath.Join(root, name)) // #nosec G703 -- Test-owned root and finite fixture marker names; no production input.
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
func ownershipWriteIdentity(root string, id ownershipIdentity) error {
	b, err := json.Marshal(id)
	if err != nil {
		return err
	}
	tmp := filepath.Join(root, id.Role+".tmp")
	if err := os.WriteFile(tmp, b, 0600); err != nil { // #nosec G703 -- Temporary identity record under the test-owned fixture root; roles come from this executable protocol.
		return err
	}
	return os.Rename(tmp, filepath.Join(root, id.Role+".json")) // #nosec G703 -- Finite fixture role names and test-owned temporary identity paths.
}
func ownershipIdentityFor(h syscall.Handle, role string, pid uint32, deadline time.Time) (ownershipIdentity, error) {
	id := ownershipIdentity{Role: role, PID: pid, Deadline: deadline.UnixNano()}
	var exit, kernel, user syscall.Filetime
	err := syscall.GetProcessTimes(h, &id.Created, &exit, &kernel, &user)
	return id, err
}
func ownershipAlive(h syscall.Handle) error {
	state, err := syscall.WaitForSingleObject(h, 0)
	if err != nil {
		return err
	}
	if state != syscall.WAIT_TIMEOUT {
		return fmt.Errorf("process not alive: %d", state)
	}
	return nil
}
func ownershipDead(h syscall.Handle, deadline time.Time) error {
	remaining := time.Until(deadline)
	if remaining < 0 {
		remaining = 0
	}
	ms := remaining.Milliseconds()
	if ms > 45000 {
		ms = 45000
	}
	state, err := syscall.WaitForSingleObject(h, uint32(ms))
	if err != nil {
		return err
	}
	if state != syscall.WAIT_OBJECT_0 {
		return fmt.Errorf("process witness did not signal: %d", state)
	}
	return nil
}
func ownershipReadIdentity(read func() ([]byte, error), deadline time.Time) (ownershipIdentity, error) {
	var id ownershipIdentity
	for {
		data, err := read()
		if err == nil {
			err = json.Unmarshal(data, &id)
			return id, err
		}
		// Match the existing Job List fixture: publication sharing/lock errors
		// are pending, never identity evidence. Keep the original deadline.
		pending := errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.Errno(32)) || errors.Is(err, syscall.Errno(33))
		if !pending || !time.Now().Before(deadline) {
			return id, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func ownershipWitness(t *testing.T, root, role string) syscall.Handle {
	t.Helper()
	id, err := ownershipReadIdentity(func() ([]byte, error) {
		return os.ReadFile(filepath.Join(root, role+".json")) // #nosec G304 G703 -- Fixed role identity witness in the test-owned temporary root.
	}, time.Now().Add(ownershipObserve))
	if err != nil {
		t.Fatalf("fixture readiness %s: %v", role, err)
	}
	if id.Role != role || id.PID <= 1 || time.Until(time.Unix(0, id.Deadline)) < 30*time.Second {
		t.Fatalf("unprotected fixture identity: %+v", id)
	}
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE|syscall.PROCESS_TERMINATE|ownershipQuery, false, id.PID)
	ownershipCheck(t, err)
	actual, err := ownershipIdentityFor(h, role, id.PID, time.Unix(0, id.Deadline))
	if err != nil || actual.Created != id.Created {
		_ = syscall.CloseHandle(h)
		t.Fatalf("fixture identity mismatch: %+v %v", actual, err)
	}
	ownershipCheck(t, ownershipAlive(h))
	t.Cleanup(func() {
		// Retained handles only; this fallback occurs after proof and never changes
		// a recorded test failure into a successful ownership observation.
		if ownershipAlive(h) == nil {
			if err := syscall.TerminateProcess(h, 1); err != nil {
				t.Error(err)
			}
			if err := ownershipDead(h, time.Now().Add(ownershipObserve)); err != nil {
				t.Error(err)
			}
		}
		if err := syscall.CloseHandle(h); err != nil {
			t.Error(err)
		}
	})
	return h
}
func ownershipWitnesses(t *testing.T, root string) []syscall.Handle {
	t.Helper()
	var handles []syscall.Handle
	for _, role := range []string{"root", "child", "grandchild"} {
		handles = append(handles, ownershipWitness(t, root, role))
	}
	return handles
}
func ownershipAssertDead(t *testing.T, handles []syscall.Handle) {
	t.Helper()
	deadline := time.Now().Add(ownershipObserve)
	var err error
	for _, h := range handles {
		err = errors.Join(err, ownershipDead(h, deadline))
	}
	ownershipCheck(t, err)
}

// Only test executables understand this positional fixture protocol. Production
// naru has no environment-controlled launcher or cleanup fault backdoors.
func TestWindowsOwnershipCLIFixture(t *testing.T) {
	if len(os.Args) != 8 || os.Args[3] != "--" {
		return
	}
	role, root, mode := os.Args[4], os.Args[5], os.Args[6]
	ns, err := strconv.ParseInt(os.Args[7], 10, 64)
	ownershipCheck(t, err)
	deadline := time.Unix(0, ns)
	if time.Until(deadline) <= 0 || time.Until(deadline) > 3*time.Minute {
		t.Fatal("invalid fixture lifetime")
	}
	// Consume generated console events without terminating cooperatively. The
	// actual CLI must cancel and its owned job must terminate these descendants.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	defer signal.Stop(signals)
	if role == "console-controller" {
		ownershipConsoleController(t, root, mode, deadline, signals)
		syscall.ExitProcess(0)
	}
	if role == "child" || role == "grandchild" {
		ownershipCheck(t, errors.Join(os.Stdout.Close(), os.Stderr.Close()))
	}
	if role == "root" || role == "child" {
		next := "child"
		if role == "child" {
			next = "grandchild"
		}
		args := ownershipFixtureArgs(next, root, mode, deadline)
		cmd := exec.Command(args[0], args[1:]...) // #nosec G204 -- This test executable and finite fixture arguments; no shell interpolation.
		cmd.Dir, cmd.Env = root, os.Environ()
		ownershipCheck(t, cmd.Start())
		ownershipCheck(t, cmd.Process.Release())
	}
	self, err := syscall.GetCurrentProcess()
	ownershipCheck(t, err)
	pid := os.Getpid()
	if pid <= 1 || pid > 4294967295 {
		t.Fatal("invalid fixture PID")
		return
	}
	id, err := ownershipIdentityFor(self, role, uint32(pid), deadline)
	ownershipCheck(t, err)
	ownershipCheck(t, ownershipWriteIdentity(root, id))
	for time.Now().Before(deadline) {
		select {
		case <-signals:
			ownershipCheck(t, ownershipSignal(root, role+"-signal"))
		default:
		}
		marker := "release-tree"
		if role == "root" {
			marker = "exit-root"
		}
		if role == "unrelated" {
			marker = "release-unrelated"
		}
		release, err := ownershipHas(root, marker)
		ownershipCheck(t, err)
		if release {
			if role == "root" && os.Getenv("NARU_SURFACE") != "" {
				_, err := fmt.Print(`{"schema":1,"items":[]}`)
				ownershipCheck(t, err)
			}
			syscall.ExitProcess(0)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("fixture safety lifetime expired")
}

type ownershipProcess struct {
	cmd         *exec.Cmd
	out, stderr bytes.Buffer
	done        chan struct{}
	err         error
	cancel      context.CancelFunc
}

func ownershipStart(t *testing.T, binary, root string, env []string, args ...string) *ownershipProcess {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ownershipWait)
	p := &ownershipProcess{cancel: cancel, done: make(chan struct{})}
	p.cmd = exec.CommandContext(ctx, binary, args...) // #nosec G204 G702 -- Test-built product binary or source-verified predecessor and explicit CLI arguments; no shell is involved.
	p.cmd.Dir = root
	p.cmd.Env = append(os.Environ(), "NARU_MODE=", "NARU_GATE=", "NARU_EVIDENCE=local", "CLAUDE_PROJECT_DIR=")
	p.cmd.Env = append(p.cmd.Env, env...)
	p.cmd.Stdin = strings.NewReader(stopPayload(root))
	p.cmd.Stdout = &p.out
	p.cmd.Stderr = &p.stderr
	p.cmd.WaitDelay = 5 * time.Second
	ownershipCheck(t, p.cmd.Start())
	go func() { p.err = p.cmd.Wait(); close(p.done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-p.done:
		case <-time.After(ownershipWait):
			t.Error("CLI process did not join")
		}
	})
	return p
}
func (p *ownershipProcess) wait(t *testing.T, want int) result {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(ownershipWait):
		t.Fatal("CLI wait deadline")
	}
	code := 0
	if p.err != nil {
		var exit *exec.ExitError
		if !errors.As(p.err, &exit) {
			t.Fatal(p.err)
		}
		code = exit.ExitCode()
	}
	r := result{code, p.out.String(), p.stderr.String()}
	if want >= 0 && code != want {
		t.Fatalf("CLI %v: want %d: %+v", p.cmd.Args, want, r)
	}
	return r
}
func ownershipInvoke(t *testing.T, binary, root string, want int, args ...string) result {
	return ownershipStart(t, binary, root, nil, args...).wait(t, want)
}
func ownershipConfig(t *testing.T, root, kind, command, timeout string) {
	t.Helper()
	check := "true"
	if kind == "check" {
		check = command
	}
	data := fmt.Sprintf("version: 1\ndefault_mode: m\nmodes: {m: [c]}\ngate: {max_repeats: 0}\nchecks:\n  c:\n    run: %q\n    inputs: [input.txt]\n    timeout: %s\n", check, timeout)
	if kind == "extractor" {
		data += fmt.Sprintf("surfaces:\n  api:\n    run: %q\n    inputs: [input.txt]\n    extractor_version: v1\n    timeout: %s\n", command, timeout)
	}
	write(t, root, ".naru/config.yaml", data)
}
func ownershipRoot(t *testing.T, binary, kind string) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "input.txt", "input")
	ownershipConfig(t, root, kind, "printf '{\"schema\":1,\"items\":[]}'", "30s")
	ownershipInvoke(t, binary, root, 0, "check")
	if kind == "extractor" {
		ownershipInvoke(t, binary, root, 0, "baseline", "extract", "api")
		preview, err := baseline.Diff(root, "api")
		ownershipCheck(t, err)
		_, err = baseline.Approve(context.Background(), root, "api", *preview, "reviewer", "native CLI fixture")
		ownershipCheck(t, err)
	}
	return root
}
func ownershipArgs(kind string) []string {
	if kind == "check" {
		return []string{"check"}
	}
	return []string{"baseline", "extract", "api"}
}
func ownershipRecord(t *testing.T, root string) *receipt.Record {
	t.Helper()
	r, err := receipt.NewStateStore(root).Current("c")
	ownershipCheck(t, err)
	if r == nil {
		t.Fatal("missing check authority")
	}
	ownershipCheck(t, r.Validate("c"))
	return r
}
func ownershipCandidate(t *testing.T, root string) *baseline.State {
	t.Helper()
	s, err := (baseline.Store{Root: root}).Current("api")
	ownershipCheck(t, err)
	if s == nil {
		t.Fatal("missing candidate authority")
	}
	return s
}
func ownershipRead(t *testing.T, root, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, path)) // #nosec G304 G703 -- Test-owned project and fixed relative evidence paths; no production input.
	ownershipCheck(t, err)
	return data
}
func ownershipNonpassing(t *testing.T, binary, root, reason string) {
	t.Helper()
	r := ownershipInvoke(t, binary, root, 1, "status", "--json")
	var rep status.Report
	ownershipCheck(t, json.Unmarshal([]byte(r.stdout), &rep))
	if rep.Satisfied || len(rep.Checks) != 1 || rep.Checks[0].Reason != reason {
		t.Fatalf("nonpassing status: %+v", rep)
	}
}
func ownershipUnrelated(t *testing.T, root string) syscall.Handle {
	t.Helper()
	args := ownershipFixtureArgs("unrelated", root, "", time.Now().Add(2*time.Minute))
	cmd := exec.Command(args[0], args[1:]...) // #nosec G204 -- This test executable and finite fixture arguments; no shell interpolation.
	cmd.Dir = root
	ownershipCheck(t, cmd.Start())
	h := ownershipWitness(t, root, "unrelated")
	t.Cleanup(func() { _ = ownershipSignal(root, "release-unrelated"); _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return h
}
