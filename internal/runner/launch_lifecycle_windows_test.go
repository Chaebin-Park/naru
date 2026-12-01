//go:build windows && amd64

package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func launcherShellSignal(l *windowsLauncher) <-chan struct{} {
	signaled := make(chan struct{})
	var once sync.Once
	wait := l.calls.wait
	l.calls.wait = func(h syscall.Handle, ms uint32) (uint32, error) {
		state, err := wait(h, ms)
		if state == syscall.WAIT_OBJECT_0 && err == nil {
			once.Do(func() { close(signaled) })
		}
		return state, err
	}
	return signaled
}

func launcherMembers(t *testing.T, job syscall.Handle) []syscall.Handle {
	t.Helper()
	pids, err := jobMemberPIDs(job)
	jobRequire(t, err)
	active, err := jobActive(job)
	jobRequire(t, err)
	if int64(active) != int64(len(pids)) || active < 2 {
		t.Fatalf("incomplete live member enumeration: active=%d list=%v", active, pids)
	}
	var handles []syscall.Handle
	for _, pid := range pids {
		if pid <= 1 || pid > 1<<32-1 {
			t.Fatalf("invalid member PID: %d", pid)
		}
		h, err := syscall.OpenProcess(syscall.SYNCHRONIZE|jobQueryProcess, false, uint32(pid)) // #nosec G115 -- Explicit DWORD bounds immediately precede the conversion.
		jobRequire(t, err)
		t.Cleanup(func() { jobRequire(t, syscall.CloseHandle(h)) })
		jobRequire(t, jobMember(h, job, true))
		jobRequire(t, jobAlive(h))
		name, err := jobImage(h)
		jobRequire(t, err)
		t.Logf("retained exact member, including any console host: pid=%d image=%s", pid, name)
		handles = append(handles, h)
	}
	return handles
}

func TestWindowsLauncherExitAndCompletion(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		code        uint32
	}{{"zero", "0", 0}, {"nonzero", "7", 7}, {"259", "259", 259}, {"high_dword", "0xffffffff", 0xffffffff}} {
		t.Run("native_exit/"+tc.name, func(t *testing.T) {
			r := launcherRun(t, launcherSpec(t, "exit", tc.value))
			launcherNatural(t, r, tc.code)
			t.Logf("signaled native fixture exited with unsigned DWORD %d", r.ExitCode)
		})
	}
	for _, name := range []string{"exit_code_read_failure", "wait_failure"} {
		t.Run(name, func(t *testing.T) {
			l := windowsLauncher{spec: launcherSpec(t, "exit", "0"), calls: nativeWindowsCalls()}
			if name == "exit_code_read_failure" {
				l.calls.exit = func(syscall.Handle, *uint32) error { return errLauncherInjected }
			} else {
				wait, first := l.calls.wait, true
				l.calls.wait = func(h syscall.Handle, ms uint32) (uint32, error) {
					if first {
						first = false
						return syscall.WAIT_FAILED, errLauncherInjected
					}
					return wait(h, ms)
				}
			}
			r := l.run(context.Background())
			if !r.ShellSignaled || !r.JobEmpty || !errors.Is(r.err(), errLauncherInjected) {
				t.Fatalf("failure facts: %+v", r)
			}
			if name == "exit_code_read_failure" && (r.ExitKnown || r.Cleanup != windowsCleanupConfirmed) {
				t.Fatalf("exit-read failure confused with cleanup: %+v", r)
			}
			if name == "wait_failure" && r.Cleanup != windowsCleanupUncertain {
				t.Fatal("failed native wait was erased by later success")
			}
		})
	}
	for _, code := range []uint32{0, 7} {
		t.Run(fmt.Sprintf("ordinary_foreground/exit%d", code), func(t *testing.T) {
			s := launcherShell(t, fmt.Sprintf("printf foreground; exit %d", code))
			launcherNatural(t, launcherRun(t, s), code)
		})
		for _, output := range []string{"open_output", "closed_output"} {
			for _, finish := range []string{"finish_within_drain", "remain_at_expiry"} {
				t.Run(fmt.Sprintf("descendants/exit%d/%s/%s", code, output, finish), func(t *testing.T) {
					s := launcherTreeSpec(t, fmt.Sprintf("exit%d-%s", code, output))
					ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
					defer cancel()
					l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
					signaled := launcherShellSignal(&l)
					owned := make(chan syscall.Handle, 1)
					member := l.calls.member
					l.calls.member = func(p, j syscall.Handle, want bool) error {
						err := member(p, j, want)
						if err == nil {
							owned <- j
						}
						return err
					}
					done := launcherAsync(t, &l, ctx)
					witnesses := launcherWitnesses(t, s)
					members := launcherMembers(t, <-owned)
					jobRequire(t, jobWrite(s.Dir, "exit-root", true))
					launcherAwaitSignal(t, signaled)
					for _, h := range witnesses {
						jobRequire(t, jobAlive(h))
					}
					if finish == "finish_within_drain" {
						jobRequire(t, jobWrite(s.Dir, "release-tree", true))
					}
					r := launcherAwait(t, done)
					launcherObserveDead(t, append(witnesses, members...), time.Now().Add(time.Second))
					if finish == "finish_within_drain" {
						launcherNatural(t, r, code)
					} else {
						if !r.ProcessIncomplete || !r.TerminationRequested || r.Cleanup != windowsCleanupConfirmed || !r.ExitKnown || r.ExitCode != code || r.CleanupStartedAt.Before(r.NaturalDeadline) || r.NaturalDeadline.Sub(r.ShellObservedAt) != launcherBudget {
							t.Fatalf("survivors at production drain expiry: %+v", r)
						}
						if output == "open_output" && !r.OutputDrainExpired {
							t.Fatal("open descendant output did not preserve transport expiry")
						}
						if output == "closed_output" {
							if r.OutputDrainExpired || r.err() != nil {
								t.Fatalf("closed descendant output confused with process incompleteness: %+v", r)
							}
							for _, stream := range r.Streams {
								if stream.Required && (!stream.Done || stream.ClosedByCleanup || stream.Err != nil) {
									t.Fatalf("closed output did not finish naturally: %+v", stream)
								}
							}
						}
					}
				})
			}
		}
	}
}

func TestWindowsLauncherCancellation(t *testing.T) {
	for _, name := range []string{"before_create", "during_create", "after_create_before_resume"} {
		t.Run(name, func(t *testing.T) {
			s := launcherSpec(t, "snapshot", "")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
			created, resumed := false, false
			create, resume, member := l.calls.create, l.calls.resume, l.calls.member
			var witness syscall.Handle
			l.calls.create = func(p windowsPrepared, si *jobStartup) (syscall.ProcessInformation, error) {
				if name == "during_create" {
					cancel()
				}
				pi, err := create(p, si)
				if err == nil {
					created = true
					witness, err = syscall.OpenProcess(syscall.SYNCHRONIZE|jobQueryProcess, false, pi.ProcessId)
				}
				return pi, err
			}
			l.calls.member = func(p, j syscall.Handle, want bool) error {
				err := member(p, j, want)
				if name == "after_create_before_resume" {
					cancel()
				}
				return err
			}
			l.calls.resume = func(pi syscall.ProcessInformation) error { resumed = true; return resume(pi) }
			if name == "before_create" {
				cancel()
			}
			r := l.run(ctx)
			if witness != 0 {
				defer func() { jobRequire(t, syscall.CloseHandle(witness)) }()
				jobRequire(t, jobWait(witness, time.Now().Add(time.Second)))
			}
			if !errors.Is(r.err(), context.Canceled) || resumed {
				t.Fatalf("cancelled startup resumed: %+v", r)
			}
			if name == "before_create" {
				if created || r.Creation != windowsNotCreated || r.Cleanup != windowsCleanupNoProcess {
					t.Fatalf("precreate cancellation: %+v", r)
				}
			} else if !created || r.Cleanup != windowsCleanupConfirmed || !r.TerminationRequested {
				t.Fatalf("created suspended cancellation: %+v", r)
			}
		})
	}
	for _, name := range []string{"active_tree", "timeout", "blocked_stdin", "during_natural_drain"} {
		t.Run(name, func(t *testing.T) {
			s := launcherTreeSpec(t, "exit0-open")
			if name == "blocked_stdin" {
				s.Stdin = []byte(strings.Repeat("unread input", 1<<20))
			}
			ctx, cancel := context.WithCancel(context.Background())
			if name == "timeout" {
				cancel()
				ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
			}
			defer cancel()
			l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
			signaled := launcherShellSignal(&l)
			done := launcherAsync(t, &l, ctx)
			witnesses := launcherWitnesses(t, s)
			if name == "during_natural_drain" {
				jobRequire(t, jobWrite(s.Dir, "exit-root", true))
				launcherAwaitSignal(t, signaled)
			}
			if name != "timeout" {
				cancel()
			}
			r := launcherAwait(t, done)
			launcherObserveDead(t, witnesses, time.Now().Add(time.Second))
			want := context.Canceled
			if name == "timeout" {
				want = context.DeadlineExceeded
			}
			if !errors.Is(r.ContextErr, want) || r.Cleanup != windowsCleanupConfirmed || !r.TerminationRequested || r.ProcessIncomplete {
				t.Fatalf("cancellation: %+v", r)
			}
			if name == "blocked_stdin" && (!r.Streams[0].Done || r.Streams[0].Bytes == int64(len(s.Stdin))) {
				t.Fatal("did not cancel and join blocked stdin")
			}
		})
	}
	t.Run("natural_exit_race", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		l := windowsLauncher{spec: launcherSpec(t, "exit", "7"), calls: nativeWindowsCalls()}
		exit := l.calls.exit
		l.calls.exit = func(h syscall.Handle, code *uint32) error { err := exit(h, code); cancel(); return err }
		r := l.run(ctx)
		if r.Cleanup != windowsCleanupConfirmed || !r.ExitKnown || r.ExitCode != 7 || !errors.Is(r.ContextErr, context.Canceled) {
			t.Fatalf("exit/cancellation race lost facts: %+v", r)
		}
	})
	t.Run("fixed_cleanup_deadline", func(t *testing.T) {
		launcherDeadlineRegressions(t)
	})
}

func launcherDeadlineRegressions(t *testing.T) {
	t.Helper()
	// Independent launches share the five-second wall interval. No ambient
	// environment or cwd is changed, and every invocation still uses real budgets.
	var results []<-chan commandCompletion
	queries := 0
	for _, mode := range []string{"persistent_failure", "late_cleanup", "late_natural"} {
		l := &windowsLauncher{spec: launcherSpec(t, "exit", "0"), calls: nativeWindowsCalls()}
		active := l.calls.active
		delayed := false
		if mode == "late_cleanup" {
			l.calls.resume = func(syscall.ProcessInformation) error { return errLauncherInjected }
		}
		l.calls.active = func(h syscall.Handle) (uint32, error) {
			if mode == "persistent_failure" {
				queries++
				_, err := active(h)
				return 0, errors.Join(errLauncherInjected, err)
			}
			if mode == "late_natural" && !l.result.ShellSignaled {
				_, err := active(h)
				return 1, err // Do not supply an earlier empty-job observation.
			}
			if !delayed && (mode == "late_natural" || !l.result.CleanupStartedAt.IsZero()) {
				delayed = true
				time.Sleep(launcherBudget + 50*time.Millisecond)
			}
			return active(h)
		}
		results = append(results, launcherAsync(t, l, context.Background()))
	}
	for i, done := range results {
		r := launcherAwait(t, done)
		if i == 2 {
			if !r.ProcessIncomplete || !r.JobEmpty || r.Cleanup != windowsCleanupConfirmed || r.JobEmptyObservedAt.Before(r.NaturalDeadline) {
				t.Fatalf("late natural observation restored eligibility: %+v", r)
			}
			continue
		}
		elapsed := r.NativeFinishedAt.Sub(r.CleanupStartedAt)
		if r.Cleanup != windowsCleanupUncertain || r.CleanupDeadline.Sub(r.CleanupStartedAt) != launcherBudget || elapsed < launcherBudget || elapsed > launcherBudget+time.Second {
			t.Fatalf("cleanup deadline accepted late proof: case=%d duration=%v %+v", i, elapsed, r)
		}
	}
	if queries < 2 {
		t.Fatal("persistent accounting failure did not repeat within one cleanup interval")
	}
	// A completed copy can be delivered after a controller scheduling delay.
	// Preserve its actual finish time, independently of the receive/poll time.
	for _, late := range []bool{false, true} {
		now := time.Now()
		l := windowsLauncher{spec: shellLaunchSpec{NaturalDrain: launcherBudget, Cleanup: launcherBudget}, calls: nativeWindowsCalls()}
		l.result.ShellSignaled, l.result.JobEmpty, l.result.ExitKnown = true, true, true
		l.result.ShellObservedAt = now.Add(-6 * time.Second)
		l.result.NaturalDeadline = now.Add(-time.Second)
		l.result.JobEmptyObservedAt = now.Add(-2 * time.Second)
		finished := now.Add(-2 * time.Second)
		if late {
			finished = now
		}
		l.result.Streams[1] = windowsStreamCompletion{Required: true, Done: true, FinishedAt: finished}
		l.calls.exit = func(syscall.Handle, *uint32) error { return nil }
		l.calls.active = func(syscall.Handle) (uint32, error) { return 0, nil }
		l.monitor(context.Background(), false)
		if l.result.OutputDrainExpired != late || l.result.ProcessIncomplete || l.result.Cleanup != windowsCleanupConfirmed || (!late && !l.result.CleanupStartedAt.IsZero()) {
			t.Fatalf("delayed copy delivery confused actual completion time: late=%t %+v", late, l.result)
		}
	}
}

// Retain a real process observation independently of the launcher's disposal.
func launcherCaptureProcess(t *testing.T, l *windowsLauncher) *syscall.Handle {
	t.Helper()
	var witness syscall.Handle
	create := l.calls.create
	l.calls.create = func(p windowsPrepared, si *jobStartup) (syscall.ProcessInformation, error) {
		pi, err := create(p, si)
		if pi.Process != 0 {
			var openErr error
			witness, openErr = syscall.OpenProcess(syscall.SYNCHRONIZE|jobQueryProcess, false, pi.ProcessId)
			err = errors.Join(err, openErr)
		}
		return pi, err
	}
	t.Cleanup(func() {
		if witness != 0 {
			jobRequire(t, syscall.CloseHandle(witness))
		}
	})
	return &witness
}

func launcherInject(l *windowsLauncher, stage string) {
	switch stage {
	case "create_job":
		create := l.calls.createJob
		l.calls.createJob = func() (syscall.Handle, error) { h, err := create(); return h, errors.Join(err, errLauncherInjected) }
	case "configure_job":
		configure := l.calls.configureJob
		l.calls.configureJob = func(h syscall.Handle) error { return errors.Join(configure(h), errLauncherInjected) }
	case "pipe_setup":
		pipe, count := l.calls.pipe, 0
		l.calls.pipe = func() (*os.File, *os.File, error) {
			count++
			if count == 2 {
				return nil, nil, errLauncherInjected
			}
			return pipe()
		}
	case "duplicate_handle":
		duplicate, count := l.calls.duplicate, 0
		l.calls.duplicate = func(h syscall.Handle) (syscall.Handle, error) {
			count++
			if count == 2 {
				return 0, errLauncherInjected
			}
			return duplicate(h)
		}
	case "initialize_attributes":
		init := l.calls.initAttrs
		l.calls.initAttrs = func(a *windowsAttributes) error { return errors.Join(init(a), errLauncherInjected) }
	case "update_job_list", "update_handle_list":
		update := l.calls.updateAttr
		l.calls.updateAttr = func(a *windowsAttributes, kind uintptr, h []syscall.Handle) error {
			if (stage == "update_job_list" && kind == jobListAttribute) || (stage == "update_handle_list" && kind == jobHandleListAttribute) {
				return errLauncherInjected
			}
			return update(a, kind, h)
		}
	case "create_process", "production_host_denial":
		l.calls.create = func(windowsPrepared, *jobStartup) (syscall.ProcessInformation, error) {
			if stage == "production_host_denial" {
				return syscall.ProcessInformation{}, syscall.ERROR_ACCESS_DENIED
			}
			return syscall.ProcessInformation{}, errLauncherInjected
		}
	case "membership":
		l.calls.member = func(syscall.Handle, syscall.Handle, bool) error { return errLauncherInjected }
	case "resume", "cleanup_error_not_launch_rejection":
		l.calls.resume = func(syscall.ProcessInformation) error { return errLauncherInjected }
	case "process_wait":
		wait, first := l.calls.wait, true
		l.calls.wait = func(h syscall.Handle, ms uint32) (uint32, error) {
			if first {
				first = false
				return syscall.WAIT_FAILED, errLauncherInjected
			}
			return wait(h, ms)
		}
	case "accounting_query":
		active, first := l.calls.active, true
		l.calls.active = func(h syscall.Handle) (uint32, error) {
			if first {
				first = false
				return 0, errLauncherInjected
			}
			return active(h)
		}
	case "terminate_job":
		terminate := l.calls.terminate
		l.calls.resume = func(syscall.ProcessInformation) error { return errLauncherInjected }
		l.calls.terminate = func(h syscall.Handle) error { return errors.Join(terminate(h), errLauncherInjected) }
	case "pipe_close":
		closePipe := l.calls.closePipe
		l.calls.closePipe = func(f *os.File) error {
			err := closePipe(f)
			for _, parent := range l.parents {
				if parent != nil && parent.file == f {
					return errors.Join(err, errLauncherInjected)
				}
			}
			return err
		}
	case "thread_close", "process_close", "job_close":
		closeHandle := l.calls.closeHandle
		l.calls.closeHandle = func(kind string, h syscall.Handle) error {
			err := closeHandle(kind, h)
			if kind+"_close" == stage {
				return errors.Join(err, errLauncherInjected)
			}
			return err
		}
	}
	if stage == "cleanup_error_not_launch_rejection" {
		terminate := l.calls.terminate
		l.calls.terminate = func(h syscall.Handle) error { return errors.Join(terminate(h), errJobCleanupInjected) }
	}
}

func TestWindowsLauncherFailuresAndNesting(t *testing.T) {
	for _, stage := range []string{"create_job", "configure_job", "pipe_setup", "duplicate_handle", "initialize_attributes", "update_job_list", "update_handle_list", "create_process", "membership", "resume", "process_wait", "accounting_query", "terminate_job", "pipe_close", "thread_close", "process_close", "job_close", "cleanup_error_not_launch_rejection", "production_host_denial"} {
		t.Run(stage, func(t *testing.T) {
			l := windowsLauncher{spec: launcherSpec(t, "exit", "7"), calls: nativeWindowsCalls()}
			launcherInject(&l, stage)
			witness := launcherCaptureProcess(t, &l)
			r := l.run(context.Background())
			want := errLauncherInjected
			if stage == "production_host_denial" {
				want = syscall.ERROR_ACCESS_DENIED
			}
			if !errors.Is(r.err(), want) {
				t.Fatalf("missing original %s cause: %+v error=%v", stage, r, r.err())
			}
			operationErr := r.LaunchErr
			switch stage {
			case "process_wait":
				operationErr = r.WaitErr
			case "accounting_query":
				operationErr = r.AccountingErr
			case "terminate_job":
				operationErr = r.TerminationErr
			case "pipe_close", "thread_close", "process_close", "job_close":
				operationErr = r.ReleaseErr
			}
			if !errors.Is(operationErr, want) {
				t.Fatalf("%s cause was moved into an unrelated completion fact: %+v", stage, r)
			}
			if *witness != 0 {
				jobRequire(t, jobWait(*witness, time.Now().Add(time.Second)))
				if r.Creation != windowsCreated || !r.ShellSignaled || !r.JobEmpty {
					t.Fatalf("actual disposal unproven: %+v", r)
				}
			} else if r.Creation != windowsNotCreated || r.Cleanup != windowsCleanupNoProcess {
				t.Fatalf("no-process facts: %+v", r)
			}
			if stage == "cleanup_error_not_launch_rejection" && (!errors.Is(r.TerminationErr, errJobCleanupInjected) || !errors.Is(r.LaunchErr, errLauncherInjected) || r.Cleanup != windowsCleanupUncertain) {
				t.Fatalf("cleanup failure masqueraded as ordinary rejection: %+v", r)
			}
			if stage == "pipe_close" || stage == "thread_close" || stage == "process_close" {
				if !errors.Is(r.ReleaseErr, errLauncherInjected) || r.Cleanup != windowsCleanupConfirmed {
					t.Fatalf("resource-close failure lost its cause or became ownership uncertainty: %+v", r)
				}
			}
			if stage == "membership" || stage == "process_wait" || stage == "accounting_query" || stage == "terminate_job" || stage == "job_close" {
				if r.Cleanup != windowsCleanupUncertain {
					t.Fatalf("%s erased cleanup uncertainty: %+v", stage, r)
				}
			}
		})
	}
	for _, name := range []string{"compatible_nesting", "populated_disjoint_rejection"} {
		t.Run(name, func(t *testing.T) { launcherIsolated(t, "nesting-controller", name, nil) })
	}
}
