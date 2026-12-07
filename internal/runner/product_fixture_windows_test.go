//go:build windows && amd64

package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/surface"
)

const productWait = 45 * time.Second

func productArgs(role, dir, mode string, deadline time.Time) []string {
	return []string{os.Args[0], "-test.run=^TestWindowsProductFixture$", "-test.timeout=3m", "--", role, dir, mode, strconv.FormatInt(deadline.UnixNano(), 10)}
}
func productCommand(root, role, mode string) string {
	return launcherQuoted(productArgs(role, root, mode, time.Now().Add(2*time.Minute)))
}

func TestWindowsProductFixture(t *testing.T) {
	if len(os.Args) != 8 || os.Args[3] != "--" {
		return
	}
	role, dir, mode := os.Args[4], os.Args[5], os.Args[6]
	ns, err := strconv.ParseInt(os.Args[7], 10, 64)
	jobRequire(t, err)
	deadline := time.Unix(0, ns)
	if time.Until(deadline) <= 0 || time.Until(deadline) > 3*time.Minute {
		t.Fatal("invalid product fixture deadline")
	}
	if strings.HasPrefix(role, "tree-") {
		jobRequire(t, productTree(jobSpec{role: role, dir: dir, deadline: deadline}, mode))
		if role != "tree-root" {
			syscall.ExitProcess(0)
		}
	}
	input, err := io.ReadAll(os.Stdin)
	jobRequire(t, err)
	if mode == "request_eof" {
		var request surface.Request
		jobRequire(t, json.Unmarshal(input, &request))
		if request.Schema != surface.Schema || request.SurfaceID != "api" || request.InputDigest == "" {
			t.Fatalf("invalid actual request: %+v", request)
		}
		jobRequire(t, os.WriteFile(filepath.Join(dir, "request.json"), input, 0600)) // #nosec G703 -- Fixed request witness in the test-owned temporary fixture directory.
	}
	output := `{"schema":1,"items":[]}`
	switch mode {
	case "invalid_output":
		output = "not JSON"
	case "exact_limit", "limit_plus_one", "parent_and_output_limit", "output_limit_and_timeout", "output_limit_and_uncertainty":
		n := surface.MaxOutputBytes
		if mode != "exact_limit" {
			n++
		}
		output += strings.Repeat(" ", n-len(output))
	case "separate_streams":
		_, err = io.WriteString(os.Stderr, "stderr-only-canary")
		jobRequire(t, err)
	}
	_, err = io.WriteString(os.Stdout, output)
	jobRequire(t, err)
	if strings.Contains(mode, "exit7") || mode == "foreground_failed" {
		syscall.ExitProcess(7)
	}
	syscall.ExitProcess(0)
}

func productTree(spec jobSpec, mode string) error {
	if spec.role != "tree-root" && strings.Contains(mode, "closed_output") {
		if err := errors.Join(os.Stdout.Close(), os.Stderr.Close()); err != nil {
			return err
		}
	}
	if spec.role != "tree-grandchild" {
		role := "tree-child"
		if spec.role == "tree-child" {
			role = "tree-grandchild"
		}
		args := productArgs(role, spec.dir, mode, spec.deadline)
		cmd := exec.Command(args[0], args[1:]...) // #nosec G204 -- This test executable and finite test-owned fixture arguments; no shell interpolation.
		cmd.Dir, cmd.Env = spec.dir, os.Environ()
		if !strings.Contains(mode, "closed_output") {
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		if err := cmd.Process.Release(); err != nil {
			return err
		}
	}
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return err
	}
	pid := os.Getpid()
	if pid <= 1 || pid > 4294967295 {
		return errors.New("invalid fixture PID")
	}
	id, err := jobIdentify(self, uint32(pid), spec)
	if err != nil {
		return err
	}
	if err := jobWrite(spec.dir, spec.role+".json", id); err != nil {
		return err
	}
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
			if spec.role == "tree-grandchild" && strings.Contains(mode, "mutate") {
				return os.WriteFile(filepath.Join(spec.dir, "in.txt"), []byte("changed by retained grandchild"), 0600)
			}
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("product tree safety lifetime expired")
}

type productOutcome struct {
	out      Outcome
	snapshot *surface.Snapshot
	err      error
}
type productHarness struct {
	t           *testing.T
	root, kind  string
	cfg         *config.Config
	opt         Options
	extract     extractOptions
	raw         commandCompletion
	native      func(*windowsLauncher)
	witness     *syscall.Handle
	stream      bytes.Buffer
	approved    []byte
	result      productOutcome
	finished    chan struct{}
	nativeReady chan struct{}
	cancel      context.CancelFunc
	openLog     func(string) (logSink, error)
}

func productNew(t *testing.T, kind string) *productHarness {
	t.Helper()
	root, cfg := stateProject(t, "true")
	h := &productHarness{t: t, root: root, kind: kind, cfg: cfg, nativeReady: make(chan struct{})}
	if kind == "extractor" {
		stateWrite(t, root, "surface.json", `{"schema":1,"items":[]}`)
		h.command("cat surface.json", "30s", "")
		_, err := Extract(root, "api", context.Background())
		jobRequire(t, err)
		preview, err := baseline.Diff(root, "api")
		jobRequire(t, err)
		_, err = baseline.Approve(context.Background(), root, "api", *preview, "reviewer", "native ownership fixture")
		jobRequire(t, err)
		h.approved = observationRead(t, root, ".naru/baselines/api.json")
	}
	h.command(productCommand(root, "output", "foreground_valid"), "30s", "")
	h.opt.Stream = &h.stream
	run := func(ctx context.Context, spec commandSpec) commandResult {
		return runOwnedCommand(ctx, spec, func(ctx context.Context, s shellLaunchSpec) commandCompletion {
			if s.NaturalDrain != 5*time.Second || s.Cleanup != 5*time.Second {
				t.Error("production budgets changed")
			}
			l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
			if h.native != nil {
				h.native(&l)
			}
			close(h.nativeReady)
			h.witness = launcherCaptureProcess(t, &l)
			h.raw = l.run(ctx)
			return h.raw
		})
	}
	h.opt.runCommand = run
	h.extract.run = run
	t.Cleanup(func() {
		if h.cancel != nil {
			h.cancel()
		}
		if h.finished != nil {
			// Fallback release is recorded only after the caller's assertions. It
			// cannot change a failed proof into a successful test.
			_ = jobWrite(root, "exit-root", true)
			_ = jobWrite(root, "release-tree", true)
			select {
			case <-h.finished:
			case <-time.After(productWait):
				t.Error("product caller did not join during fallback cleanup")
			}
		}
	})
	return h
}
func (h *productHarness) command(command, timeout, bind string) {
	h.t.Helper()
	if h.kind == "check" {
		h.cfg = contextConfig(h.t, h.root, command, bind)
	} else {
		extra := ""
		if bind != "" {
			extra = "    bind: " + bind + "\n"
		}
		surfaceConfig(h.t, h.root, command, extra)
	}
	data := string(observationRead(h.t, h.root, ".naru/config.yaml"))
	data = strings.ReplaceAll(strings.ReplaceAll(data, "timeout: 10s", "timeout: "+timeout), "timeout: 2s", "timeout: "+timeout)
	stateWrite(h.t, h.root, ".naru/config.yaml", data)
	var err error
	h.cfg, err = config.Load(h.root)
	jobRequire(h.t, err)
}
func (h *productHarness) start(parent context.Context) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	h.cancel = cancel
	h.finished = make(chan struct{})
	go func() {
		defer close(h.finished)
		if h.kind == "check" {
			h.opt.Context = ctx
			if h.openLog != nil {
				h.result.out, h.result.err = runWithLog(h.root, h.cfg, "c", h.opt, h.openLog)
			} else {
				h.result.out, h.result.err = stateRun(h.root, h.cfg, h.opt)
			}
		} else {
			h.result.snapshot, h.result.err = extractWithOptions(h.root, "api", ctx, h.extract)
		}
	}()
}
func (h *productHarness) await() productOutcome {
	h.t.Helper()
	select {
	case <-h.finished:
	case <-time.After(productWait):
		h.t.Fatal("product completion deadline")
	}
	if h.witness != nil && *h.witness != 0 {
		jobRequire(h.t, jobWait(*h.witness, time.Now().Add(time.Second)))
	}
	for _, s := range h.raw.Streams {
		if s.Required && !s.Done {
			h.t.Fatal("copy work not joined")
		}
	}
	if h.kind == "extractor" && !bytes.Equal(h.approved, observationRead(h.t, h.root, ".naru/baselines/api.json")) {
		h.t.Fatal("extraction changed approved baseline bytes")
	}
	return h.result
}
func (h *productHarness) record() *receipt.Record {
	h.t.Helper()
	r, err := receipt.NewStateStore(h.root).Current("c")
	jobRequire(h.t, err)
	if r == nil {
		h.t.Fatal("missing authority")
	}
	jobRequire(h.t, r.Validate("c"))
	return r
}
func (h *productHarness) candidate() *baseline.State {
	h.t.Helper()
	s, err := (baseline.Store{Root: h.root}).Current("api")
	jobRequire(h.t, err)
	if s == nil {
		h.t.Fatal("missing candidate authority")
	}
	return s
}
func (h *productHarness) tree(mode string) []syscall.Handle {
	h.t.Helper()
	productWaitSignal(h.t, h.nativeReady)
	return launcherWitnesses(h.t, shellLaunchSpec{Dir: h.root})
}
func productBarrier(t *testing.T) (chan struct{}, func()) {
	t.Helper()
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	return release, unblock
}
func productWaitSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(productWait):
		t.Fatal("product barrier deadline")
	}
}
func productPause(ch <-chan struct{}) error {
	select {
	case <-ch:
		return nil
	case <-time.After(productWait):
		return errors.New("product callback barrier deadline")
	}
}

func productFault(h *productHarness, name string) {
	h.native = func(l *windowsLauncher) {
		switch name {
		case "launch_failure":
			launcherInject(l, "create_process")
		case "wait_failure":
			launcherInject(l, "process_wait")
		case "uncertain_cleanup":
			launcherInject(l, "accounting_query")
		case "exit_read_failure":
			l.calls.exit = func(syscall.Handle, *uint32) error { return errLauncherInjected }
		case "copy_failure":
			copyBytes := l.calls.copy
			l.calls.copy = func(stream string, dst io.Writer, src io.Reader) (int64, error) {
				n, err := copyBytes(stream, dst, src)
				if stream == "stdout" {
					err = errors.Join(err, errLauncherInjected)
				}
				return n, err
			}
		case "empty_job_drain_expiry":
			release, unblock := productBarrier(h.t)
			closeHandle := l.calls.closeHandle
			l.calls.closeHandle = func(kind string, handle syscall.Handle) error {
				err := closeHandle(kind, handle)
				if kind == "job" {
					unblock()
				}
				return err
			}
			copyBytes := l.calls.copy
			l.calls.copy = func(stream string, dst io.Writer, src io.Reader) (int64, error) {
				n, err := copyBytes(stream, dst, src)
				if stream == "stdout" {
					err = errors.Join(err, productPause(release))
				}
				return n, err
			}
		}
	}
}

func productAssertFailure(h *productHarness, name string, got productOutcome) {
	t := h.t
	t.Helper()
	if name == "launch_failure" {
		if h.raw.Creation != windowsNotCreated || h.raw.Cleanup != windowsCleanupNoProcess {
			t.Fatalf("creation facts: %+v", h.raw)
		}
	} else if !h.raw.ShellSignaled || !h.raw.JobEmpty {
		t.Fatalf("actual cleanup observations absent: %+v", h.raw)
	}
	uncertain := name == "wait_failure" || name == "uncertain_cleanup"
	if uncertain && h.raw.Cleanup != windowsCleanupUncertain {
		t.Fatal("uncertainty lost")
	}
	if !uncertain && name != "launch_failure" && h.raw.Cleanup != windowsCleanupConfirmed {
		t.Fatal("known disposal lost")
	}
	if name == "empty_job_drain_expiry" {
		if !h.raw.OutputDrainExpired || h.raw.ProcessIncomplete || !strings.Contains(h.raw.err().Error(), "natural-drain") {
			t.Fatalf("empty job transport expiry: %+v", h.raw)
		}
	} else if name != "cancelled" && name != "timeout" && !errors.Is(h.raw.err(), errLauncherInjected) {
		t.Fatalf("missing operation failure: %v", h.raw.err())
	}
	if name == "cancelled" && !errors.Is(h.raw.ContextErr, context.Canceled) {
		t.Fatal("native parent cancellation fact lost")
	}
	if name == "timeout" && !errors.Is(h.raw.ContextErr, context.DeadlineExceeded) {
		t.Fatal("native configured timeout fact lost")
	}
	if h.kind == "check" {
		r := h.record()
		want := receipt.ResultError
		if name == "cancelled" {
			want = receipt.ResultCancelled
			if !errors.Is(got.err, ErrInterrupted) {
				t.Fatal(got.err)
			}
		}
		if name == "timeout" {
			want = receipt.ResultTimeout
		}
		if r.Execution.Result == nil || *r.Execution.Result != want {
			t.Fatalf("execution: %+v", r)
		}
		if uncertain && (r.Inputs.After != nil || r.Inputs.Reason == nil || *r.Inputs.Reason != "owner_lost") {
			t.Fatalf("uncertain authority: %+v", r)
		}
		if name == "launch_failure" || name == "exit_read_failure" {
			if *r.Execution.ExitCode != -1 {
				t.Fatal("unknown exit became zero")
			}
		} else if name != "cancelled" && name != "timeout" && h.raw.ExitKnown && *r.Execution.ExitCode != int(h.raw.ExitCode) {
			t.Fatal("native exit was lost")
		}
		if name == "empty_job_drain_expiry" && !strings.Contains(h.stream.String(), "output did not finish within 5s") {
			t.Fatal("missing output drain diagnostic")
		}
		if uncertain && !strings.Contains(h.stream.String(), ErrRecovery.Error()) {
			t.Fatal("missing recovery diagnostic")
		}
		if name != "empty_job_drain_expiry" && name != "cancelled" && name != "timeout" && !strings.Contains(h.stream.String(), errLauncherInjected.Error()) {
			t.Fatal("native failure diagnostic lost")
		}
	} else {
		s := h.candidate()
		reason := "extractor_failed"
		phase := "failed"
		if uncertain {
			reason = "owner_lost"
			phase = "recovery"
		}
		if name == "cancelled" {
			reason = "cancelled"
			if !errors.Is(got.err, ErrInterrupted) {
				t.Fatal(got.err)
			}
		}
		if name == "timeout" {
			reason = "timeout"
		}
		if s.Phase != phase || s.Reason != reason || s.Snapshot != nil || got.snapshot != nil || got.err == nil {
			t.Fatalf("candidate: %+v %v", s, got.err)
		}
		if name != "empty_job_drain_expiry" && name != "cancelled" && name != "timeout" && !errors.Is(got.err, errLauncherInjected) {
			t.Fatal("native failure cause lost")
		}
		if name == "empty_job_drain_expiry" && !strings.Contains(got.err.Error(), "output did not finish within 5s") {
			t.Fatal("output drain diagnostic lost")
		}
	}
}
