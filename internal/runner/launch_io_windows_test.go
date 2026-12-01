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
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestWindowsLauncherABI(t *testing.T) {
	t.Run("structures", func(t *testing.T) {
		for _, item := range []struct {
			name      string
			got, want uintptr
		}{
			{"handle", unsafe.Sizeof(syscall.Handle(0)), 8}, {"startup", unsafe.Sizeof(jobStartup{}), 112},
			{"limits", unsafe.Sizeof(jobLimits{}), 144}, {"accounting", unsafe.Sizeof(jobAccounting{}), 48},
			{"process", unsafe.Sizeof(syscall.ProcessInformation{}), 24},
		} {
			if item.got != item.want {
				t.Errorf("%s size %d, want %d", item.name, item.got, item.want)
			}
		}
	})
	t.Run("offsets", func(t *testing.T) {
		for _, item := range []struct {
			name      string
			got, want uintptr
		}{
			{"attributes", unsafe.Offsetof(jobStartup{}.Attributes), 104}, {"flags", unsafe.Offsetof(syscall.StartupInfo{}.Flags), 60},
			{"stdin", unsafe.Offsetof(syscall.StartupInfo{}.StdInput), 80}, {"stdout", unsafe.Offsetof(syscall.StartupInfo{}.StdOutput), 88},
			{"stderr", unsafe.Offsetof(syscall.StartupInfo{}.StdErr), 96}, {"active", unsafe.Offsetof(jobAccounting{}.Active), 40},
			{"job flags", unsafe.Offsetof(jobBasicLimits{}.Flags), 16},
		} {
			if item.got != item.want {
				t.Errorf("%s offset %d, want %d", item.name, item.got, item.want)
			}
		}
	})
	t.Run("attribute_alignment", func(t *testing.T) {
		a := windowsAttributes{}
		jobRequire(t, windowsInitAttributes(&a))
		defer a.close()
		// #nosec G103 -- Inspect the alignment of the owned native attribute buffer.
		if uintptr(unsafe.Pointer(a.ptr))%8 != 0 || len(a.storage) == 0 {
			t.Fatal("unaligned or empty attributes")
		}
	})
	t.Run("native_calls", func(t *testing.T) { launcherNatural(t, launcherRun(t, launcherSpec(t, "exit", "0")), 0) })
}

type launcherErrorWriter struct{ short bool }

func (w launcherErrorWriter) Write([]byte) (int, error) {
	if w.short {
		return 0, nil
	}
	return 0, errLauncherInjected
}

type launcherBlockedWriter struct {
	entered, release chan struct{}
	once             sync.Once
	buffer           bytes.Buffer
}

func (w *launcherBlockedWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.entered) })
	<-w.release
	return w.buffer.Write(p)
}
func launcherBlock(t *testing.T) (*launcherBlockedWriter, func()) {
	t.Helper()
	w := &launcherBlockedWriter{entered: make(chan struct{}), release: make(chan struct{})}
	var once sync.Once
	release := func() { once.Do(func() { close(w.release) }) }
	t.Cleanup(release)
	return w, release
}
func launcherAwaitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(jobObserve):
		t.Fatal("fixture signal deadline")
	}
}

func TestWindowsLauncherIO(t *testing.T) {
	for _, name := range []string{"check_stdin_eof", "extractor_request_eof"} {
		t.Run(name, func(t *testing.T) {
			s := launcherSpec(t, "snapshot", "")
			if name == "extractor_request_eof" {
				s.Stdin = []byte("{\"schema\":1}\n")
			}
			var out, stderr bytes.Buffer
			s.Stdout, s.Stderr = &out, &stderr
			r := launcherRun(t, s)
			launcherNatural(t, r, 0)
			var got launcherSnapshot
			jobRequire(t, json.Unmarshal(out.Bytes(), &got))
			if got.Input != string(s.Stdin) || stderr.Len() != 0 {
				t.Fatalf("stdin/stream identity: %+v stderr=%q", got, stderr.String())
			}
			if r.Streams[0].Bytes != int64(len(s.Stdin)) || r.Streams[1].Bytes != int64(out.Len()) || r.Streams[2].Bytes != 0 {
				t.Fatalf("stdin/stream copied byte counts: %+v", r.Streams)
			}
		})
	}
	for _, code := range []string{"0", "7"} {
		t.Run("early_closed_stdin/exit"+code, func(t *testing.T) {
			s := launcherSpec(t, "early-stdin", code)
			s.Stdin = bytes.Repeat([]byte("request"), 1<<20)
			cmd := exec.Command(s.Path, s.Args[1:]...) // #nosec G204 -- Native fixture through Go's reference launcher.
			cmd.Args, cmd.Dir, cmd.Env, cmd.Stdin = s.Args, s.Dir, s.Env, bytes.NewReader(s.Stdin)
			cmd.WaitDelay = launcherBudget
			refErr := cmd.Run()
			want := uint32(0)
			if code == "7" {
				want = 7
			}
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != int(want) || (want == 0 && refErr != nil) {
				t.Fatalf("Go reference: state=%v error=%v", cmd.ProcessState, refErr)
			}
			r := launcherRun(t, s)
			launcherNatural(t, r, want)
			if r.Streams[0].Err == nil || !r.Streams[0].EarlyClose {
				t.Fatalf("did not exercise the early pipe-close case: %+v", r.Streams[0])
			}
		})
	}
	for _, combined := range []bool{true, false} {
		name := "separate_large_output"
		if combined {
			name = "combined_large_output"
		}
		t.Run(name, func(t *testing.T) {
			s := launcherSpec(t, "output", "")
			var out, stderr bytes.Buffer
			s.Stdout, s.Stderr, s.Combined = &out, &stderr, combined
			r := launcherRun(t, s)
			launcherNatural(t, r, 0)
			wantOut, wantErr := strings.Repeat("A", 2<<20), strings.Repeat("B", 2<<20)
			if combined {
				wantOut, wantErr = wantOut+wantErr, ""
			}
			if out.String() != wantOut || stderr.String() != wantErr {
				t.Fatalf("large stream bytes: stdout=%d stderr=%d", out.Len(), stderr.Len())
			}
			if r.Streams[1].Bytes != int64(out.Len()) || r.Streams[2].Bytes != int64(stderr.Len()) || r.Streams[2].Required == combined {
				t.Fatalf("large output copy paths/counts differ: %+v", r.Streams)
			}
		})
	}
	for _, name := range []string{"returning_writer_error", "short_write", "stdin_copy_error", "stdout_copy_error", "stderr_copy_error"} {
		t.Run(name, func(t *testing.T) {
			s := launcherSpec(t, "output", "")
			s.Stdin = []byte("request")
			l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
			want := errLauncherInjected
			if name == "returning_writer_error" || name == "short_write" {
				l.spec.Stdout = launcherErrorWriter{short: name == "short_write"}
				if name == "short_write" {
					want = io.ErrShortWrite
				}
			} else {
				copyBytes := l.calls.copy
				l.calls.copy = func(stream string, dst io.Writer, src io.Reader) (int64, error) {
					if name == stream+"_copy_error" {
						return 0, errLauncherInjected
					}
					return copyBytes(stream, dst, src)
				}
			}
			r := l.run(context.Background())
			if !errors.Is(r.err(), want) || r.Cleanup != windowsCleanupConfirmed || !r.JobEmpty {
				t.Fatalf("copy failure: %+v error=%v", r, r.err())
			}
			failedStream := 1
			switch name {
			case "stdin_copy_error":
				failedStream = 0
			case "stderr_copy_error":
				failedStream = 2
			}
			if !errors.Is(r.Streams[failedStream].Err, want) {
				t.Fatalf("lost %s stream error: %+v", name, r.Streams)
			}
			for _, stream := range r.Streams {
				if stream.Required && !stream.Done {
					t.Fatal("unjoined copy")
				}
			}
		})
	}
	t.Run("blocked_writer_cleanup_before_release", func(t *testing.T) {
		s := launcherTreeSpec(t, "exit0-open")
		w, release := launcherBlock(t)
		s.Stdout, s.Combined = w, true
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
		nativeDone := make(chan commandCompletion, 1)
		closeHandle := l.calls.closeHandle
		l.calls.closeHandle = func(kind string, h syscall.Handle) error {
			err := closeHandle(kind, h)
			if kind == "job" {
				nativeDone <- l.result
			}
			return err
		}
		done := launcherAsync(t, &l, ctx)
		witnesses := launcherWitnesses(t, s)
		jobRequire(t, jobWrite(s.Dir, "emit-root", true))
		launcherAwaitSignal(t, w.entered)
		cancel()
		deadline := time.Now().Add(launcherBudget + time.Second)
		launcherObserveDead(t, witnesses, deadline)
		select {
		case r := <-nativeDone:
			if r.Cleanup != windowsCleanupConfirmed || !r.JobEmpty || !r.TerminationRequested {
				t.Fatalf("native cleanup before writer release: %+v", r)
			}
		case <-time.After(time.Until(deadline)):
			t.Fatal("native cleanup waited for application Write")
		}
		select {
		case <-done:
			t.Fatal("launcher returned with an outstanding Write")
		default:
		}
		t.Log("retained descendant handles signaled and native cleanup confirmed while Write is still blocked")
		release()
		r := launcherAwait(t, done)
		if !errors.Is(r.ContextErr, context.Canceled) || !r.Streams[1].Done {
			t.Fatalf("copy/cancellation after release: %+v", r)
		}
	})
	t.Run("empty_job_output_drain_expiry", func(t *testing.T) {
		s := launcherSpec(t, "snapshot", "")
		w, release := launcherBlock(t)
		s.Stdout = w
		l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
		nativeDone := make(chan commandCompletion, 1)
		closeHandle := l.calls.closeHandle
		l.calls.closeHandle = func(kind string, h syscall.Handle) error {
			err := closeHandle(kind, h)
			if kind == "job" {
				nativeDone <- l.result
			}
			return err
		}
		done := launcherAsync(t, &l, context.Background())
		launcherAwaitSignal(t, w.entered)
		var r commandCompletion
		select {
		case r = <-nativeDone:
		case <-time.After(12 * time.Second):
			t.Fatal("empty-job native drain did not finish")
		}
		if r.Cleanup != windowsCleanupConfirmed || !r.OutputDrainExpired || r.ProcessIncomplete || r.TerminationRequested || time.Since(r.ShellObservedAt) < launcherBudget {
			t.Fatalf("empty job output expiry: %+v", r)
		}
		select {
		case <-done:
			t.Fatal("returned before joining delayed writer")
		default:
		}
		release()
		r = launcherAwait(t, done)
		if !r.OutputDrainExpired || !r.Streams[1].Done {
			t.Fatal("late successful Write erased expiry or did not join")
		}
		launcherDelayedNaturalClose(t)
	})
}

func launcherDelayedNaturalClose(t *testing.T) {
	t.Helper()
	l := windowsLauncher{spec: launcherSpec(t, "snapshot", ""), calls: nativeWindowsCalls()}
	entered, release, nativeDone := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	closePipe := l.calls.closePipe
	l.calls.closePipe = func(f *os.File) error {
		err := closePipe(f)
		if l.parents[1] != nil && f == l.parents[1].file {
			// The worker already closed the pipe. Delay completion publication
			// until the native cleanup phase has finished independently.
			close(entered)
			<-release
		}
		return err
	}
	closeHandle := l.calls.closeHandle
	l.calls.closeHandle = func(kind string, h syscall.Handle) error {
		err := closeHandle(kind, h)
		if kind == "job" {
			close(nativeDone)
		}
		return err
	}
	done := launcherAsync(t, &l, context.Background())
	launcherAwaitSignal(t, entered)
	launcherAwaitSignal(t, nativeDone)
	unblock()
	r := launcherAwait(t, done)
	if !r.OutputDrainExpired || !r.Streams[1].Done || r.Streams[1].ClosedByCleanup || r.Cleanup != windowsCleanupConfirmed {
		t.Fatalf("delayed publication changed the actual pipe closer: %+v", r)
	}
}
