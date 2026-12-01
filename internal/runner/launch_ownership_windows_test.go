//go:build windows && amd64

package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Compare kernel objects, not handle integers: the child's runtime can reuse a
// noninherited handle value for another object. The imported observation handle
// is closed immediately and never participates in owned-job lifetime.
func launcherInheritedObject(process, original syscall.Handle) (bool, error) {
	// CompareObjectHandles is exported by KernelBase, not Kernel32. Resolve
	// before importing a handle so an unavailable procedure cannot leak it.
	compare := syscall.NewLazyDLL("kernelbase.dll").NewProc("CompareObjectHandles")
	if err := compare.Find(); err != nil {
		return false, err
	}
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return false, err
	}
	var imported syscall.Handle
	err = syscall.DuplicateHandle(process, original, self, &imported, 0, false, syscall.DUPLICATE_SAME_ACCESS)
	if errors.Is(err, jobInvalidHandle) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	r, _, _ := compare.Call(uintptr(original), uintptr(imported))
	return r != 0, syscall.CloseHandle(imported)
}

func launcherInheritanceChild(t *testing.T, mode string) {
	if mode == "breakaway" {
		jobRequire(t, jobIsolatedCase(jobSpec{role: "breakaway", dir: ".", deadline: time.Now().Add(time.Minute)}))
		return
	}
	for _, which := range []int{syscall.STD_INPUT_HANDLE, syscall.STD_OUTPUT_HANDLE, syscall.STD_ERROR_HANDLE} {
		h, err := syscall.GetStdHandle(which)
		jobRequire(t, err)
		if h == 0 || h == syscall.InvalidHandle {
			t.Fatal("missing child standard handle")
		}
	}
	input, err := io.ReadAll(os.Stdin)
	jobRequire(t, err)
	_, err = os.Stdout.Write(input)
	jobRequire(t, err)
	_, err = io.WriteString(os.Stderr, "stderr")
	jobRequire(t, err)
}

func TestWindowsLauncherInheritanceAndIsolation(t *testing.T) {
	t.Run("standard_handles_only", func(t *testing.T) {
		for _, combined := range []bool{false, true} {
			s := launcherSpec(t, "inheritance", "")
			s.Stdin = []byte("stdin")
			var out, stderr bytes.Buffer
			s.Stdout, s.Stderr, s.Combined = &out, &stderr, combined
			l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
			var forbidden []syscall.Handle
			for _, name := range []string{"sentinel", "lock"} {
				f, err := os.Create(filepath.Join(s.Dir, name)) // #nosec G304 G703 -- Fixed test-owned sentinel and lock filenames.
				jobRequire(t, err)
				t.Cleanup(func() { jobRequire(t, f.Close()) })
				h := syscall.Handle(f.Fd())
				jobRequire(t, syscall.SetHandleInformation(h, syscall.HANDLE_FLAG_INHERIT, syscall.HANDLE_FLAG_INHERIT))
				if name == "lock" {
					var overlapped syscall.Overlapped
					// #nosec G103 -- Standard-library OVERLAPPED, synchronous test-owned lock call.
					r, _, err := jobKernel.NewProc("LockFileEx").Call(uintptr(h), 3, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
					runtime.KeepAlive(&overlapped)
					if r == 0 {
						t.Fatalf("lock fixture: %v", err)
					}
				}
				forbidden = append(forbidden, h)
			}
			duplicate := l.calls.duplicate
			l.calls.duplicate = func(h syscall.Handle) (syscall.Handle, error) {
				var flags uint32
				// #nosec G103 -- Live DWORD output for a retained original standard handle.
				r, _, err := jobHandleInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&flags)))
				if r == 0 || flags&syscall.HANDLE_FLAG_INHERIT != 0 {
					return 0, fmt.Errorf("original child handle inheritable or unreadable: flags=%d error=%v", flags, err)
				}
				return duplicate(h)
			}
			var standard []syscall.Handle
			create := l.calls.create
			l.calls.create = func(p windowsPrepared, si *jobStartup) (syscall.ProcessInformation, error) {
				standard = []syscall.Handle{si.StdInput, si.StdOutput, si.StdErr}
				return create(p, si)
			}
			member := l.calls.member
			l.calls.member = func(p, j syscall.Handle, want bool) error {
				if err := member(p, j, want); err != nil {
					return err
				}
				for _, h := range standard {
					got, err := launcherInheritedObject(p, h)
					if err != nil || !got {
						return fmt.Errorf("standard handle not inherited: %v", err)
					}
				}
				forbidden = append(forbidden, j)
				for _, parent := range l.parents {
					if parent != nil {
						forbidden = append(forbidden, syscall.Handle(parent.file.Fd()))
					}
				}
				for _, h := range forbidden {
					got, err := launcherInheritedObject(p, h)
					if err != nil || got {
						return fmt.Errorf("unrelated object inherited: handle=%d error=%v", h, err)
					}
				}
				wantHandles := 3
				if combined {
					wantHandles = 2
				}
				if len(l.children) != wantHandles {
					return fmt.Errorf("duplicate Handle List entries: %v", l.children)
				}
				return nil
			}
			launcherNatural(t, l.run(context.Background()), 0)
			if combined {
				if out.String() != "stdinstderr" || stderr.Len() != 0 {
					t.Fatal("combined child standard handles differ")
				}
			} else if out.String() != "stdin" || stderr.String() != "stderr" {
				t.Fatal("child standard streams differ")
			}
		}
	})
	t.Run("descendant_membership", func(t *testing.T) {
		s := launcherTreeSpec(t, "exit0-open")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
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
		job := <-owned
		for _, h := range witnesses {
			jobRequire(t, jobMember(h, job, true))
		}
		members := launcherMembers(t, job)
		cancel()
		r := launcherAwait(t, done)
		launcherObserveDead(t, append(witnesses, members...), time.Now().Add(time.Second))
		if r.Cleanup != windowsCleanupConfirmed {
			t.Fatalf("member cleanup: %+v", r)
		}
	})
	t.Run("concurrent_launches", func(t *testing.T) {
		var completions []<-chan commandCompletion
		var cancels []context.CancelFunc
		var witnesses [][]syscall.Handle
		for i := 0; i < 2; i++ {
			s := launcherTreeSpec(t, "exit0-open")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			l := &windowsLauncher{spec: s, calls: nativeWindowsCalls()}
			completions = append(completions, launcherAsync(t, l, ctx))
			cancels = append(cancels, cancel)
			witnesses = append(witnesses, launcherWitnesses(t, s))
		}
		cancels[0]()
		r := launcherAwait(t, completions[0])
		if r.Cleanup != windowsCleanupConfirmed {
			t.Fatalf("first cleanup: %+v", r)
		}
		launcherObserveDead(t, witnesses[0], time.Now().Add(time.Second))
		for _, h := range witnesses[1] {
			jobRequire(t, jobAlive(h))
		}
		cancels[1]()
		r = launcherAwait(t, completions[1])
		if r.Cleanup != windowsCleanupConfirmed {
			t.Fatalf("second cleanup: %+v", r)
		}
		launcherObserveDead(t, witnesses[1], time.Now().Add(time.Second))
	})
	t.Run("unrelated_survives", func(t *testing.T) {
		unrelated := jobTestUnrelated(t)
		l := windowsLauncher{spec: launcherSpec(t, "exit", "0"), calls: nativeWindowsCalls()}
		launcherInject(&l, "resume")
		r := l.run(context.Background())
		if r.Cleanup != windowsCleanupConfirmed || !r.TerminationRequested {
			t.Fatalf("owned disposal: %+v", r)
		}
		jobRequire(t, jobAlive(unrelated))
	})
	t.Run("breakaway_denied", func(t *testing.T) { launcherNatural(t, launcherRun(t, launcherSpec(t, "inheritance", "breakaway")), 0) })
}

func launcherNestingController(t *testing.T, mode, dir string) {
	if mode == "populated_disjoint_rejection" {
		jobRequire(t, jobIsolatedCase(jobSpec{role: "incompatible", dir: dir, deadline: time.Now().Add(time.Minute)}))
		return
	}
	if mode == "inner" {
		self, err := syscall.GetCurrentProcess()
		jobRequire(t, err)
		jobRequire(t, jobMember(self, 0, true))
		launcherNatural(t, launcherRun(t, launcherSpec(t, "exit", "0")), 0)
		return
	}
	if mode != "compatible_nesting" {
		t.Fatal("unknown nesting fixture")
	}
	// The controller child is already in the outer launcher's job. Its own
	// native launcher adds a fresh inner job at creation without breakaway.
	launcherNatural(t, launcherRun(t, launcherSpec(t, "nesting-controller", "inner")), 0)
}

func launcherChurnController(t *testing.T) {
	round := func(parent context.Context, stage string) {
		s := launcherSpec(t, "exit", "0")
		l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		defer cancel()
		if stage == "cancel" {
			member := l.calls.member
			l.calls.member = func(p, j syscall.Handle, want bool) error { err := member(p, j, want); cancel(); return err }
		} else if stage != "success" {
			launcherInject(&l, stage)
		}
		r := l.run(ctx)
		if stage == "success" {
			launcherNatural(t, r, 0)
		} else if r.err() == nil {
			t.Fatalf("churn failure returned success: %s %+v", stage, r)
		}
		if r.Cleanup != windowsCleanupConfirmed && r.Cleanup != windowsCleanupNoProcess {
			t.Fatalf("churn disposal uncertain: %s %+v", stage, r)
		}
		for _, stream := range r.Streams {
			if stream.Required && !stream.Done {
				t.Fatal("churn left copy work")
			}
		}
	}
	stages := []string{"success", "duplicate_handle", "resume", "cancel"}
	initial, err := jobCountHandles()
	jobRequire(t, err)
	initialThreads, _ := runtime.ThreadCreateProfile(nil)
	// A single round can leave lazy runtime thread resources uninitialized.
	// Use a fixed full workload before the baseline, never retry until counts
	// pass. The measured workload and four-handle allowance remain unchanged.
	warm, stopWarm := context.WithTimeout(context.Background(), 30*time.Second)
	defer stopWarm()
	for i := 0; i < 32; i++ {
		for _, stage := range stages {
			jobRequire(t, warm.Err())
			round(warm, stage)
		}
	}
	jobRequire(t, warm.Err())
	stopWarm()
	runtime.GC()
	before, err := jobCountHandles()
	jobRequire(t, err)
	beforeGoroutines := runtime.NumGoroutine()
	beforeThreads, _ := runtime.ThreadCreateProfile(nil)
	for i := 0; i < 32; i++ {
		for _, stage := range stages {
			round(context.Background(), stage)
		}
	}
	runtime.GC()
	after, err := jobCountHandles()
	jobRequire(t, err)
	afterGoroutines := runtime.NumGoroutine()
	afterThreads, _ := runtime.ThreadCreateProfile(nil)
	_, err = fmt.Fprintf(os.Stdout, "32 warmup rounds, then 32 measured success/failure/cancel rounds: handles initial=%d baseline=%d final=%d; thread creation records=%d/%d/%d; goroutines=%d -> %d; allowance=4, every stream joined\n", initial, before, after, initialThreads, beforeThreads, afterThreads, beforeGoroutines, afterGoroutines)
	jobRequire(t, err)
	if after > before+4 || afterGoroutines > beforeGoroutines {
		t.Fatalf("churn leaked handles/goroutines: handles=%d -> %d; goroutines=%d -> %d", before, after, beforeGoroutines, afterGoroutines)
	}
}

func TestWindowsLauncherHandleChurn(t *testing.T) {
	t.Run("success_failure_cancel_32_rounds", func(t *testing.T) { launcherIsolated(t, "churn-controller", "", nil) })
}

func launcherDeathAnnouncement(job syscall.Handle, spec jobSpec) (jobAnnouncement, []syscall.Handle, error) {
	var announcement jobAnnouncement
	var retained []syscall.Handle
	pids, err := jobMemberPIDs(job)
	if err != nil {
		return announcement, retained, err
	}
	active, err := jobActive(job)
	if err != nil || active == 0 || int64(active) != int64(len(pids)) {
		return announcement, retained, fmt.Errorf("incomplete death membership: active=%d list=%v error=%v", active, pids, err)
	}
	for _, pid := range pids {
		if pid <= 1 || pid > 1<<32-1 {
			return announcement, retained, errors.New("invalid member PID")
		}
		h, err := syscall.OpenProcess(syscall.SYNCHRONIZE|jobQueryProcess, false, uint32(pid)) // #nosec G115 -- PID is explicitly bounded to a DWORD above.
		if err != nil {
			return announcement, retained, err
		}
		retained = append(retained, h)
		if err := jobMember(h, job, true); err != nil {
			return announcement, retained, err
		}
		memberSpec := spec
		memberSpec.role = fmt.Sprintf("member-%d", pid)
		id, err := jobIdentify(h, uint32(pid), memberSpec) // #nosec G115 -- Same explicitly bounded PID as OpenProcess above.
		if err != nil {
			return announcement, retained, err
		}
		announcement.Processes = append(announcement.Processes, id)
	}
	return announcement, retained, nil
}

// Only this isolated controller possesses the owned job handle. All ordinary
// TerminateJobObject AND last-handle-close paths pass the same protected pause.
func launcherDeathController(spec jobSpec, mode string) (retErr error) {
	childMode := "exit0-open"
	if strings.Contains(mode, "closed_output") {
		childMode = "exit0-closed"
	}
	args := launcherFixtureArgs("tree-root", spec.dir, childMode, spec.deadline)
	cmd := exec.Command("sh", "-c", launcherQuoted(args)) // #nosec G204 -- Real shell with individually quoted native fixture arguments; lookup only.
	if cmd.Err != nil {
		return cmd.Err
	}
	s := shellLaunchSpec{Path: cmd.Path, Args: cmd.Args, Dir: spec.dir, Env: os.Environ(), NaturalDrain: launcherBudget, Cleanup: launcherBudget}
	l := windowsLauncher{spec: s, calls: nativeWindowsCalls()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	paused := false
	var expected []uint32
	pause := func() error {
		if paused {
			return nil
		}
		paused = true
		announcement, retained, err := launcherDeathAnnouncement(l.job, spec)
		defer func() {
			for _, h := range retained {
				retErr = errors.Join(retErr, syscall.CloseHandle(h))
			}
		}()
		if err != nil {
			return err
		}
		if !l.result.ShellSignaled {
			expected = append(expected, l.pi.ProcessId)
		}
		for _, pid := range expected {
			found := false
			for _, id := range announcement.Processes {
				found = found || id.PID == pid
			}
			if !found {
				return fmt.Errorf("live expected descendant %d is outside exact job membership", pid)
			}
		}
		if err := jobWrite(spec.dir, "announcement.json", announcement); err != nil {
			return err
		}
		var ack jobAnnouncement
		for time.Now().Before(spec.deadline) {
			abort, err := jobSignal(spec.dir, "abort")
			if err != nil || abort {
				return err
			}
			err = jobRead(spec.dir, "ack.json", &ack)
			if err == nil {
				break
			}
			if !jobReadPending(err) {
				return err
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !reflect.DeepEqual(ack, announcement) || time.Until(spec.deadline) < 30*time.Second {
			return errors.New("invalid acknowledgement or insufficient death-fixture lifetime")
		}
		for _, h := range retained {
			if err := jobAlive(h); err != nil {
				return err
			}
		}
		if err := jobWrite(spec.dir, "armed", true); err != nil {
			return err
		}
		for time.Now().Before(spec.deadline) {
			abort, err := jobSignal(spec.dir, "abort")
			if err != nil || abort {
				return err
			}
			time.Sleep(10 * time.Millisecond)
		}
		return errors.New("death controller safety deadline expired")
	}
	terminate, closeHandle := l.calls.terminate, l.calls.closeHandle
	l.calls.terminate = func(h syscall.Handle) error {
		pauseErr := pause()
		markErr := jobWrite(spec.dir, "ordinary-termination", true)
		return errors.Join(pauseErr, markErr, terminate(h))
	}
	l.calls.closeHandle = func(kind string, h syscall.Handle) error {
		var pauseErr error
		if kind == "job" && l.result.Creation == windowsCreated {
			pauseErr = pause()
			pauseErr = errors.Join(pauseErr, jobWrite(spec.dir, "ordinary-termination", true))
		}
		return errors.Join(pauseErr, closeHandle(kind, h))
	}
	if mode == "assigned_suspended" {
		member := l.calls.member
		l.calls.member = func(p, j syscall.Handle, want bool) error {
			if err := member(p, j, want); err != nil {
				return err
			}
			err := pause()
			cancel()
			return err
		}
	} else {
		resume := l.calls.resume
		l.calls.resume = func(pi syscall.ProcessInformation) error {
			if err := resume(pi); err != nil {
				return err
			}
			for _, role := range []string{"tree-child", "tree-grandchild"} {
				var id jobIdentity
				if err := jobAwait(spec.dir, role+".json", &id, time.Now().Add(jobObserve)); err != nil {
					return err
				}
				expected = append(expected, id.PID)
			}
			if strings.HasPrefix(mode, "shell_exit_before_kill/") {
				return jobWrite(spec.dir, "exit-root", true)
			}
			cancel()
			return nil
		}
	}
	r := l.run(ctx)
	return errors.Join(retErr, r.err())
}

func TestWindowsLauncherControllerDeath(t *testing.T) {
	for _, mode := range []string{"assigned_suspended", "active_tree/open_output", "active_tree/closed_output", "shell_exit_before_kill/open_output", "shell_exit_before_kill/closed_output"} {
		t.Run(mode, func(t *testing.T) {
			unrelated := jobTestUnrelated(t)
			s := launcherSpec(t, "death-controller", mode)
			log, err := os.Create(filepath.Join(s.Dir, "controller.log"))
			jobRequire(t, err) // #nosec G703 -- Test-owned controller log, never a lifetime-signaling pipe.
			t.Cleanup(func() { jobRequire(t, log.Close()) })
			cmd := exec.Command(s.Path, s.Args[1:]...) // #nosec G204 -- Isolated native controller; no harness job handle or pipe.
			cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = s.Dir, s.Env, log, log
			jobRequire(t, cmd.Start())
			controller, err := syscall.OpenProcess(syscall.SYNCHRONIZE|syscall.PROCESS_TERMINATE|jobQueryProcess, false, uint32(cmd.Process.Pid)) // #nosec G115 -- Windows child PID originates as DWORD in PROCESS_INFORMATION.
			jobRequire(t, err)
			t.Cleanup(func() { jobRequire(t, jobDisposeProcess(syscall.ProcessInformation{Process: controller})) })
			intentional := false
			defer func() {
				if !intentional {
					if err := errors.Join(jobWrite(s.Dir, "abort", true), jobWait(controller, time.Now().Add(jobObserve))); err != nil {
						t.Error(err)
					}
				}
				_ = cmd.Wait()
			}()
			var announcement jobAnnouncement
			jobRequire(t, jobAwait(s.Dir, "announcement.json", &announcement, time.Now().Add(20*time.Second)))
			if len(announcement.Processes) == 0 {
				t.Fatal("missing exact member witnesses")
			}
			if mode != "assigned_suspended" {
				for _, role := range []string{"tree-child", "tree-grandchild"} {
					var id jobIdentity
					jobRequire(t, jobRead(s.Dir, role+".json", &id))
					found := false
					for _, member := range announcement.Processes {
						found = found || member.PID == id.PID && member.Created == id.Created
					}
					if !found {
						t.Fatalf("exact membership omitted live %s", role)
					}
				}
			}
			var witnesses []syscall.Handle
			for _, id := range announcement.Processes {
				witnesses = append(witnesses, jobTestOpen(t, id, time.Unix(0, id.Deadline)))
			}
			jobRequire(t, jobWrite(s.Dir, "ack.json", announcement))
			var armed bool
			jobRequire(t, jobAwait(s.Dir, "armed", &armed, time.Now().Add(jobObserve)))
			if !armed {
				t.Fatal("controller did not acknowledge witness ownership")
			}
			for _, h := range witnesses {
				jobRequire(t, jobAlive(h))
			}
			jobRequire(t, jobAlive(controller))
			if _, err := os.Stat(filepath.Join(s.Dir, "ordinary-termination")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("ordinary cleanup preceded controller death: %v", err)
			}
			start := time.Now()
			for _, id := range announcement.Processes {
				if time.Unix(0, id.Deadline).Sub(start) < 30*time.Second {
					t.Fatal("less than 30s safety lifetime at protected observation start")
				}
			}
			jobRequire(t, syscall.TerminateProcess(controller, 99))
			intentional = true
			observationDeadline := start.Add(jobObserve)
			var observation error
			for _, h := range append([]syscall.Handle{controller}, witnesses...) {
				observation = errors.Join(observation, jobWait(h, observationDeadline))
			}
			if time.Since(start) > jobObserve {
				observation = errors.Join(observation, errors.New("protected observation exceeded ten seconds"))
			}
			// Record the protected result before any release or t.Cleanup fallback.
			if observation != nil {
				t.Errorf("controller-death cleanup observation: %v", observation)
			}
			var code uint32
			jobRequire(t, syscall.GetExitCodeProcess(controller, &code))
			if code != 99 {
				t.Errorf("controller exit=%d, want intentional 99", code)
			}
			jobRequire(t, jobAlive(unrelated))
			if _, err := os.Stat(filepath.Join(s.Dir, "ordinary-termination")); !errors.Is(err, os.ErrNotExist) {
				t.Error("ordinary termination path bypassed the protected pause")
			}
			t.Logf("%s: %d exact live member witnesses signaled=%t before fallback; controller exited 99; unrelated alive; no harness job handle", mode, len(witnesses), observation == nil)
		})
	}
}
