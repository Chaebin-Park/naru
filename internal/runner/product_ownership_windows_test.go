//go:build windows && amd64

package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/surface"
)

func TestWindowsCheckOwnership(t *testing.T) {
	for _, name := range []string{"foreground_exit0", "foreground_exit7", "launch_failure", "wait_failure", "exit_read_failure", "copy_failure", "empty_job_drain_expiry", "cancelled", "timeout", "uncertain_cleanup"} {
		t.Run(name, func(t *testing.T) { productOwnership(t, "check", name) })
	}
	for _, exit := range []int{0, 7} {
		for _, output := range []string{"open_output", "closed_output"} {
			for _, finish := range []string{"finish_within_drain", "remain_at_expiry"} {
				name := fmt.Sprintf("descendants/exit%d/%s/%s", exit, output, finish)
				t.Run(name, func(t *testing.T) { productDescendants(t, "check", name) })
			}
		}
	}
}
func TestWindowsExtractorOwnership(t *testing.T) {
	for _, name := range []string{"foreground_valid", "foreground_failed", "request_eof", "separate_streams", "invalid_output", "exact_limit", "limit_plus_one", "launch_failure", "wait_failure", "exit_read_failure", "copy_failure", "empty_job_drain_expiry", "cancelled", "timeout", "parent_and_output_limit", "output_limit_and_timeout", "output_limit_and_uncertainty"} {
		t.Run(name, func(t *testing.T) { productOwnership(t, "extractor", name) })
	}
	for _, exit := range []int{0, 7} {
		for _, output := range []string{"open_output", "closed_output"} {
			for _, finish := range []string{"finish_within_drain", "remain_at_expiry"} {
				name := fmt.Sprintf("descendants/exit%d/%s/%s", exit, output, finish)
				t.Run(name, func(t *testing.T) { productDescendants(t, "extractor", name) })
			}
		}
	}
}

func productOwnership(t *testing.T, kind, name string) {
	t.Helper()
	h := productNew(t, kind)
	timeout := "30s"
	if name == "timeout" || name == "output_limit_and_timeout" {
		timeout = "10s"
	}
	role := "output"
	if name == "cancelled" || name == "timeout" {
		role = "tree-root"
	}
	h.command(productCommand(h.root, role, name), timeout, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	productFault(h, name)
	if name == "parent_and_output_limit" || name == "output_limit_and_timeout" || name == "output_limit_and_uncertainty" {
		h.native = func(l *windowsLauncher) {
			copyBytes := l.calls.copy
			limited := make(chan struct{})
			l.calls.copy = func(stream string, dst io.Writer, src io.Reader) (int64, error) {
				n, err := copyBytes(stream, dst, src)
				if stream == "stdout" && errors.Is(err, ErrSurfaceOutput) {
					close(limited)
					if name == "parent_and_output_limit" {
						cancel()
					}
					if name == "output_limit_and_timeout" {
						// Delayed transport joins only after the independently configured deadline.
						timer := time.NewTimer(10300 * time.Millisecond)
						defer timer.Stop()
						<-timer.C
					}
				}
				return n, err
			}
			if name == "output_limit_and_uncertainty" {
				wait := l.calls.wait
				injected := false
				l.calls.wait = func(handle syscall.Handle, ms uint32) (uint32, error) {
					select {
					case <-limited:
						if !injected {
							injected = true
							return syscall.WAIT_FAILED, errLauncherInjected
						}
					default:
					}
					return wait(handle, ms)
				}
				// If the shell signals before the output limit, account for the same
				// observation fault at the exact-job query, after actual output arrives.
				active := l.calls.active
				l.calls.active = func(handle syscall.Handle) (uint32, error) {
					// Output-limit cancellation can reach monitoring before
					// the copy-result channel. Wait for that operation's
					// acknowledgement before injecting the query failure.
					if !l.result.CleanupStartedAt.IsZero() {
						if err := productPause(limited); err != nil {
							return 0, err
						}
					}
					n, err := active(handle)
					if err == nil && n == 0 && !injected {
						// A final empty-job query can otherwise race the
						// cancellation inside limitedOutput.Write, before
						// its copy operation acknowledges the limit.
						if pauseErr := productPause(limited); pauseErr != nil {
							return n, pauseErr
						}
					}
					select {
					case <-limited:
						if !injected {
							injected = true
							return n, errors.Join(err, errLauncherInjected)
						}
					default:
					}
					return n, err
				}
			}
		}
	}
	h.start(ctx)
	var handles []syscall.Handle
	if role == "tree-root" {
		handles = h.tree(name)
		if name == "cancelled" {
			cancel()
		}
	}
	got := h.await()
	if len(handles) > 0 {
		launcherObserveDead(t, handles, time.Now().Add(time.Second))
	}
	switch name {
	case "launch_failure", "wait_failure", "exit_read_failure", "copy_failure", "empty_job_drain_expiry", "cancelled", "timeout", "uncertain_cleanup":
		productAssertFailure(h, name, got)
		return
	}
	if name == "limit_plus_one" || strings.Contains(name, "_and_") {
		s := h.candidate()
		reason, phase := "output_limit", "failed"
		if name == "parent_and_output_limit" {
			reason = "cancelled"
			if !errors.Is(got.err, ErrInterrupted) {
				t.Fatal("lost parent cancellation")
			}
		}
		if name == "output_limit_and_uncertainty" {
			reason, phase = "owner_lost", "recovery"
			if !errors.Is(got.err, ErrRecovery) {
				t.Fatal("lost recovery cause")
			}
		}
		if name == "output_limit_and_timeout" && !errors.Is(got.err, context.DeadlineExceeded) {
			t.Fatal("lost independent configured timeout")
		}
		if got.snapshot != nil || !errors.Is(got.err, ErrSurfaceOutput) || s.Phase != phase || s.Reason != reason || s.Snapshot != nil {
			t.Fatalf("limit authority: %+v %v", s, got.err)
		}
		if h.raw.Streams[1].Bytes > surface.MaxOutputBytes || !errors.Is(h.raw.Streams[1].Err, ErrSurfaceOutput) {
			t.Fatalf("stdout limit transport: %+v", h.raw.Streams[1])
		}
		return
	}
	code := uint32(0)
	if name == "foreground_exit7" || name == "foreground_failed" {
		code = 7
	}
	launcherNatural(t, h.raw, code)
	if kind == "check" {
		r := h.record()
		result := receipt.ResultPass
		if code != 0 {
			result = receipt.ResultFail
		}
		if got.err != nil || *r.Execution.Result != result || *r.Execution.ExitCode != int(code) || r.Inputs.Validity != receipt.InputsMatched {
			t.Fatalf("foreground: %+v %v", r, got.err)
		}
		if !strings.Contains(h.stream.String(), `"items":[]`) {
			t.Fatal("actual output not copied")
		}
	} else {
		s := h.candidate()
		reason := ""
		if name == "foreground_failed" {
			reason = "extractor_failed"
		}
		if name == "invalid_output" {
			reason = "output_invalid"
		}
		if reason != "" {
			if s.Phase != "failed" || s.Reason != reason || s.Snapshot != nil || got.snapshot != nil || got.err == nil {
				t.Fatalf("failed output: %+v %v", s, got.err)
			}
		} else if s.Phase != "ready" || got.snapshot == nil || got.err != nil {
			t.Fatalf("natural candidate: %+v %v", s, got.err)
		}
		if name == "exact_limit" && h.raw.Streams[1].Bytes != surface.MaxOutputBytes {
			t.Fatal("exact limit bytes not exercised")
		}
		if name == "separate_streams" && (h.raw.Streams[2].Bytes != int64(len("stderr-only-canary")) || h.raw.Streams[1].Bytes != int64(len(`{"schema":1,"items":[]}`))) {
			t.Fatalf("streams mixed: %+v", h.raw.Streams)
		}
		if name == "request_eof" && h.raw.Streams[0].Bytes != int64(len(observationRead(t, h.root, "request.json"))) {
			t.Fatal("finite request bytes or EOF lost")
		}
	}
}

func productDescendants(t *testing.T, kind, name string) {
	t.Helper()
	h := productNew(t, kind)
	h.command(productCommand(h.root, "tree-root", name), "30s", "")
	var signaled <-chan struct{}
	h.native = func(l *windowsLauncher) { signaled = launcherShellSignal(l) }
	h.start(context.Background())
	handles := h.tree(name)
	// Witness acquisition precedes shell exit. Retained child and grandchild are
	// independent of pipe state and every actual job member still counts.
	for _, handle := range handles {
		jobRequire(t, jobAlive(handle))
	}
	jobRequire(t, jobWrite(h.root, "exit-root", true))
	// Shell signaling uses the actual native wait, not a sleep or process count.
	// Read the assigned channel only after the create/witness barrier.
	productWaitSignal(t, signaled)
	finish := strings.Contains(name, "finish_within_drain")
	if finish {
		jobRequire(t, jobWrite(h.root, "release-tree", true))
	}
	got := h.await()
	launcherObserveDead(t, handles, time.Now().Add(time.Second))
	code := uint32(0)
	if strings.Contains(name, "exit7") {
		code = 7
	}
	if !h.raw.ExitKnown || h.raw.ExitCode != code || h.raw.Cleanup != windowsCleanupConfirmed || !h.raw.ShellSignaled || !h.raw.JobEmpty {
		t.Fatalf("native facts: %+v", h.raw)
	}
	if finish {
		launcherNatural(t, h.raw, code)
	} else if !h.raw.ProcessIncomplete || !h.raw.TerminationRequested || h.raw.CleanupDeadline.Sub(h.raw.CleanupStartedAt) != 5*time.Second {
		t.Fatalf("expiry latch: %+v", h.raw)
	}
	if kind == "check" {
		r := h.record()
		want := receipt.ResultPass
		if code != 0 {
			want = receipt.ResultFail
		}
		if h.raw.OutputDrainExpired {
			want = receipt.ResultError
		}
		if got.err != nil || *r.Execution.Result != want || *r.Execution.ExitCode != int(code) {
			t.Fatalf("shell result: %+v %v", r, got.err)
		}
		if finish {
			if r.Inputs.Validity != receipt.InputsMatched {
				t.Fatal("natural descendant drain rejected")
			}
		} else if r.Inputs.Validity != receipt.InputsUnreadable || r.Inputs.After != nil || *r.Inputs.Reason != "process_incomplete" || !strings.Contains(h.stream.String(), "owned processes did not finish within 5s") {
			t.Fatalf("incomplete evidence: %+v diagnostics=%s", r, h.stream.String())
		}
	} else {
		s := h.candidate()
		if finish && code == 0 {
			if s.Phase != "ready" || got.snapshot == nil || got.err != nil {
				t.Fatalf("natural descendants: %+v %v", s, got.err)
			}
		} else {
			reason := "extractor_failed"
			if !finish {
				reason = "process_incomplete"
			}
			if s.Phase != "failed" || s.Reason != reason || s.Snapshot != nil || got.snapshot != nil || got.err == nil {
				t.Fatalf("descendant candidate: %+v %v", s, got.err)
			}
			if !finish && !errors.Is(got.err, errProcessIncomplete) {
				t.Fatal("incomplete diagnostic lost")
			}
		}
	}
}
