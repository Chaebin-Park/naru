//go:build windows && amd64

package runner

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestWindowsJobABI(t *testing.T) {
	for _, check := range []struct {
		name      string
		got, want uintptr
	}{
		{"HANDLE", unsafe.Sizeof(syscall.Handle(0)), 8},
		{"STARTUPINFOW", unsafe.Sizeof(syscall.StartupInfo{}), 104},
		{"STARTUPINFOEXW", unsafe.Sizeof(jobStartup{}), 112},
		{"attribute pointer", unsafe.Offsetof(jobStartup{}.Attributes), 104},
		{"startup flags", unsafe.Offsetof(syscall.StartupInfo{}.Flags), 60},
		{"stdin handle", unsafe.Offsetof(syscall.StartupInfo{}.StdInput), 80},
		{"PROCESS_INFORMATION", unsafe.Sizeof(syscall.ProcessInformation{}), 24},
		{"primary thread", unsafe.Offsetof(syscall.ProcessInformation{}.Thread), 8},
		{"process ID", unsafe.Offsetof(syscall.ProcessInformation{}.ProcessId), 16},
		{"basic limits", unsafe.Sizeof(jobBasicLimits{}), 64},
		{"limit flags", unsafe.Offsetof(jobBasicLimits{}.Flags), 16},
		{"working set", unsafe.Offsetof(jobBasicLimits{}.MinWorking), 24},
		{"active limit", unsafe.Offsetof(jobBasicLimits{}.ActiveLimit), 40},
		{"affinity", unsafe.Offsetof(jobBasicLimits{}.Affinity), 48},
		{"extended limits", unsafe.Sizeof(jobLimits{}), 144},
		{"IO counters", unsafe.Offsetof(jobLimits{}.IO), 64},
		{"memory limit", unsafe.Offsetof(jobLimits{}.ProcessMemory), 112},
		{"accounting", unsafe.Sizeof(jobAccounting{}), 48},
		{"active processes", unsafe.Offsetof(jobAccounting{}.Active), 40},
		{"process ID list", unsafe.Offsetof(jobProcessList{}.IDs), 8},
		{"bounded process ID buffer", unsafe.Sizeof(jobProcessList{}), 520},
	} {
		if check.got != check.want {
			t.Errorf("%s ABI: got=%d want=%d", check.name, check.got, check.want)
		}
	}
	t.Logf("native test-only ABI: %s %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

func jobRequire(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func jobTestSpec(t *testing.T, role string) jobSpec {
	t.Helper()
	return jobSpec{role: role, dir: t.TempDir(), deadline: time.Now().Add(time.Minute)}
}

func jobTestJob(t *testing.T) syscall.Handle {
	t.Helper()
	h, err := jobNew("")
	jobRequire(t, err)
	t.Cleanup(func() {
		if err := errors.Join(jobStop(h), syscall.CloseHandle(h)); err != nil {
			t.Error(err)
		}
	})
	return h
}

func jobTestProcess(t *testing.T, jobs []syscall.Handle, spec jobSpec, flags uint32) syscall.ProcessInformation {
	t.Helper()
	pi, err := jobLaunch(jobs, spec, flags, "")
	jobRequire(t, err)
	t.Cleanup(func() {
		if err := jobDisposeProcess(pi); err != nil {
			t.Error(err)
		}
	})
	return pi
}

func jobTestOpen(t *testing.T, id jobIdentity, deadline time.Time) syscall.Handle {
	t.Helper()
	h, err := jobOpen(id, deadline)
	jobRequire(t, err)
	t.Cleanup(func() {
		if err := jobDisposeProcess(syscall.ProcessInformation{Process: h}); err != nil {
			t.Error(err)
		}
	})
	return h
}

func jobTestUnrelated(t *testing.T) syscall.Handle {
	t.Helper()
	spec := jobTestSpec(t, "unrelated")
	pi := jobTestProcess(t, nil, spec, 0)
	var ready jobIdentity
	jobRequire(t, jobAwait(spec.dir, "unrelated.json", &ready, time.Now().Add(jobObserve)))
	t.Cleanup(func() {
		if err := errors.Join(jobWrite(spec.dir, "release-unrelated", true), jobWait(pi.Process, time.Now().Add(jobObserve))); err != nil {
			t.Error(err)
		}
	})
	return pi.Process
}

func TestWindowsJobCreationAndTermination(t *testing.T) {
	job := jobTestJob(t)
	unrelated := jobTestUnrelated(t)
	jobRequire(t, jobMember(unrelated, job, false))
	spec := jobTestSpec(t, "child")
	child := jobTestProcess(t, []syscall.Handle{job}, spec, jobCreateSuspended)
	jobRequire(t, jobAlive(child.Process))
	jobRequire(t, jobMember(child.Process, job, true))
	active, err := jobActive(job)
	jobRequire(t, err)
	if active != 1 {
		t.Fatalf("suspended job active processes: got=%d want=1", active)
	}
	t.Log("suspended child: exact job membership established before ResumeThread")
	jobRequire(t, jobResume(child))
	var id jobIdentity
	jobRequire(t, jobAwait(spec.dir, "grandchild.json", &id, time.Now().Add(jobObserve)))
	if id.Role != "grandchild" {
		t.Fatal("unexpected descendant role")
	}
	grandchild := jobTestOpen(t, id, spec.deadline)
	jobRequire(t, jobMember(child.Process, job, true))
	jobRequire(t, jobMember(grandchild, job, true))
	active, err = jobActive(job)
	jobRequire(t, err)
	if active < 2 {
		t.Fatalf("live tree has fewer than its two known members: got=%d", active)
	}
	// Windows can add console-host processes even with CREATE_NO_WINDOW.
	// Identify and retain every listed member; never accept unexplained extras.
	pids, err := jobMemberPIDs(job)
	jobRequire(t, err)
	known := map[uintptr]bool{uintptr(child.ProcessId): false, uintptr(id.PID): false}
	var members []syscall.Handle
	for _, pid := range pids {
		if pid <= 1 || pid > 1<<32-1 {
			t.Fatalf("invalid native member PID: %d", pid)
		}
		// Observation-only handles: a PID-list race can never grant termination
		// rights over an unrelated process. Exact membership is checked again.
		h, err := syscall.OpenProcess(syscall.SYNCHRONIZE|jobQueryProcess, false, uint32(pid)) // #nosec G115 -- The preceding explicit bounds require 1 < pid <= 2^32-1 before DWORD conversion.
		jobRequire(t, err)
		t.Cleanup(func() { jobRequire(t, syscall.CloseHandle(h)) })
		jobRequire(t, jobMember(h, job, true))
		name, err := jobImage(h)
		jobRequire(t, err)
		if _, ok := known[pid]; ok {
			known[pid] = true
		} else if !strings.EqualFold(filepath.Base(name), "conhost.exe") {
			t.Fatalf("unexpected extra job member: pid=%d image=%s", pid, name)
		}
		t.Logf("retained job member: pid=%d image=%s", pid, name)
		members = append(members, h)
	}
	for pid, found := range known {
		if !found {
			t.Fatalf("known fixture PID %d absent from native job list", pid)
		}
	}
	jobRequire(t, jobStop(job))
	deadline := time.Now().Add(jobObserve)
	jobRequire(t, jobWait(child.Process, deadline))
	jobRequire(t, jobWait(grandchild, deadline))
	for _, h := range members {
		jobRequire(t, jobWait(h, deadline))
	}
	jobRequire(t, jobAlive(unrelated))
	t.Log("TerminateJobObject: child and grandchild signaled; ActiveProcesses=0; unrelated fixture alive")
}

func TestWindowsJobControllerDeathSuspended(t *testing.T) {
	jobTestController(t, "controller-suspended", false)
}

func TestWindowsJobControllerDeathTree(t *testing.T) {
	jobTestController(t, "controller-tree", false)
}

func TestWindowsJobControllerAbort(t *testing.T) {
	for _, role := range []string{"controller-suspended", "controller-tree"} {
		t.Run(role, func(t *testing.T) { jobTestController(t, role, true) })
	}
}

func jobTestController(t *testing.T, role string, abort bool) {
	t.Helper()
	unrelated := jobTestUnrelated(t)
	spec := jobTestSpec(t, role)
	controller := jobTestProcess(t, nil, spec, 0)
	// The local defer runs BEFORE t.Cleanup fallbacks: ordinary errors request
	// controller-owned abort cleanup first. None of the fallbacks can run
	// inside the protected ten-second observation window.
	var descendants []syscall.Handle
	intentionalKill := false
	defer func() {
		if !intentionalKill {
			if err := errors.Join(jobWrite(spec.dir, "abort", true), jobWait(controller.Process, time.Now().Add(jobObserve))); err != nil {
				t.Error(err)
			}
		}
	}()
	var announcement jobAnnouncement
	jobRequire(t, jobAwait(spec.dir, "announcement.json", &announcement, time.Now().Add(jobObserve)))
	want := 1
	if role == "controller-tree" {
		want = 2
	}
	if len(announcement.Processes) != want {
		t.Fatal("controller did not publish every owned process")
	}
	for i, id := range announcement.Processes {
		if id.Role != []string{"child", "grandchild"}[i] {
			t.Fatal("controller published an unexpected role")
		}
		descendants = append(descendants, jobTestOpen(t, id, spec.deadline))
	}
	if abort {
		// No acknowledgement is sent: the controller must do explicit abort
		// cleanup, even for a child whose initial thread has never executed.
		jobRequire(t, jobWrite(spec.dir, "abort", true))
		jobRequire(t, jobWait(controller.Process, time.Now().Add(jobObserve)))
		jobTestExit(t, controller.Process, spec)
		for _, h := range descendants {
			jobRequire(t, jobWait(h, time.Now()))
		}
		jobRequire(t, jobAlive(unrelated))
		t.Log("pre-ack abort: controller waited for job emptiness and all retained process handles")
		return
	}
	jobRequire(t, jobWrite(spec.dir, "ack.json", announcement))
	var armed bool
	jobRequire(t, jobAwait(spec.dir, "armed", &armed, time.Now().Add(jobObserve)))
	if !armed || time.Until(spec.deadline) < 30*time.Second {
		t.Fatal("missing acknowledgement or less than 30s safety lifetime remaining")
	}
	for _, h := range descendants {
		jobRequire(t, jobAlive(h))
	}
	jobRequire(t, jobAlive(controller.Process))
	start := time.Now()
	if spec.deadline.Sub(start) < 30*time.Second {
		t.Fatal("less than 30s safety lifetime at observation start")
	}
	jobRequire(t, syscall.TerminateProcess(controller.Process, 99))
	intentionalKill = true
	deadline := start.Add(jobObserve)
	// No release, TerminateJobObject, CloseHandle(job), or fallback termination
	// occurs here. The harness has never possessed any job handle.
	var observation error
	for _, h := range append([]syscall.Handle{controller.Process}, descendants...) {
		observation = errors.Join(observation, jobWait(h, deadline))
	}
	if time.Since(start) > jobObserve {
		observation = errors.Join(observation, errors.New("kill-on-close observation exceeded ten seconds"))
	}
	if observation != nil {
		// Record failure BEFORE cleanup is allowed. t.Cleanup owns the already
		// acknowledged process handles, including any still-suspended child.
		t.Errorf("kill-on-close observation failed: %v", observation)
	}
	var exit uint32
	jobRequire(t, syscall.GetExitCodeProcess(controller.Process, &exit))
	if exit != 99 {
		t.Errorf("controller did not exit through intentional native termination: code=%d", exit)
	}
	jobRequire(t, jobAlive(unrelated))
	t.Logf("%s: %d descendant handles signaled=%t within 10s; unrelated alive; no cooperative release", role, len(descendants), observation == nil)
}

func jobTestExit(t *testing.T, process syscall.Handle, spec jobSpec) {
	t.Helper()
	var code uint32
	jobRequire(t, syscall.GetExitCodeProcess(process, &code))
	var result string
	jobRequire(t, jobRead(spec.dir, spec.role+"-result.json", &result))
	if code != 0 || result != "ok" {
		t.Fatalf("%s: exit=%d result=%s", spec.role, code, result)
	}
}

func jobTestIsolated(t *testing.T, role string, jobs []syscall.Handle) jobSpec {
	t.Helper()
	spec := jobTestSpec(t, role)
	pi := jobTestProcess(t, jobs, spec, jobCreateSuspended)
	for _, job := range jobs {
		jobRequire(t, jobMember(pi.Process, job, true))
	}
	jobRequire(t, jobResume(pi))
	jobRequire(t, jobWait(pi.Process, spec.deadline))
	jobTestExit(t, pi.Process, spec)
	return spec
}

func TestWindowsJobNested(t *testing.T) {
	jobTestIsolated(t, "nested", nil)
	t.Log("controlled outer/inner jobs: exact membership before and after resume; termination emptied both")
}

func TestWindowsJobIncompatibleNested(t *testing.T) {
	jobTestIsolated(t, "incompatible", nil)
	t.Log("established populated disjoint jobs: incompatible nested creation rejected with ERROR_ACCESS_DENIED")
}

func TestWindowsJobBreakawayDenied(t *testing.T) {
	job := jobTestJob(t)
	jobTestIsolated(t, "breakaway", []syscall.Handle{job})
	jobRequire(t, jobWaitEmpty(job))
	t.Log("ordinary CREATE_BREAKAWAY_FROM_JOB rejected with ERROR_ACCESS_DENIED")
}

func TestWindowsJobSetupFailures(t *testing.T) {
	for _, stage := range []string{"job-created", "job-configured", "attributes-initialized", "attributes-updated", "process-created", "missing-image", "invalid-job", "invalid-attribute"} {
		t.Run(stage, func(t *testing.T) {
			job, err := jobNew(stage)
			if job != 0 {
				t.Cleanup(func() {
					if err := errors.Join(jobStop(job), syscall.CloseHandle(job)); err != nil {
						t.Error(err)
					}
				})
			}
			if stage == "job-created" || stage == "job-configured" {
				if job != 0 || !jobExpectedFailure(stage, err) {
					t.Fatalf("job setup did not fail closed: handle=%d err=%v", job, err)
				}
				return
			}
			jobRequire(t, err)
			jobs := []syscall.Handle{job}
			if stage == "invalid-job" {
				jobs = []syscall.Handle{0}
			}
			pi, launchErr := jobLaunch(jobs, jobTestSpec(t, "grandchild"), jobCreateSuspended, stage)
			// A surprise success is still suspended, so no fixture code can run.
			if launchErr == nil || pi.Process != 0 || pi.Thread != 0 {
				t.Error("creation/setup failure unexpectedly returned owned handles or success")
				if err := jobDisposeProcess(pi); err != nil {
					t.Error(err)
				}
			}
			if !jobExpectedFailure(stage, launchErr) {
				t.Errorf("expected rejection at %s without cleanup error: %v", stage, launchErr)
			}
			jobRequire(t, jobWaitEmpty(job))
		})
	}
	t.Run("cleanup-error-rejected", func(t *testing.T) {
		job := jobTestJob(t)
		pi, err := jobLaunch([]syscall.Handle{job}, jobTestSpec(t, "grandchild"), jobCreateSuspended, "cleanup-failed")
		if pi.Process != 0 || pi.Thread != 0 {
			jobRequire(t, jobDisposeProcess(pi))
			t.Fatal("cleanup injection returned live handles")
		}
		var failure *jobLaunchFailure
		if !errors.As(err, &failure) || failure.Cleanup != errJobCleanupInjected || !errors.Is(err, errJobInjected) || jobExpectedFailure("process-created", err) {
			t.Fatalf("cleanup failure did not override the expected creation rejection: %v", err)
		}
		for _, stage := range []string{"invalid-job", "invalid-attribute", "missing-image"} {
			if jobExpectedFailure(stage, err) {
				t.Errorf("%s accepted a cleanup failure", stage)
			}
		}
		for _, tc := range []struct {
			stage, native string
			cause         error
		}{
			{"invalid-job", "CreateProcessW", jobInvalidHandle},
			{"invalid-attribute", "UpdateProcThreadAttribute JOB_LIST", jobInvalidParameter},
			{"missing-image", "CreateProcessW", syscall.ERROR_FILE_NOT_FOUND},
		} {
			rejection := &jobLaunchFailure{Stage: tc.native, Cause: tc.cause}
			if !jobExpectedFailure(tc.stage, rejection) {
				t.Errorf("%s did not accept its expected native rejection", tc.stage)
			}
			rejection.Cleanup = errors.New("cleanup failed after rejection")
			if jobExpectedFailure(tc.stage, rejection) {
				t.Errorf("%s let an expected native cause hide cleanup failure", tc.stage)
			}
		}
		jobRequire(t, jobWaitEmpty(job))
	})
	t.Run("publication-sharing-is-pending", func(t *testing.T) {
		dir := t.TempDir()
		jobRequire(t, jobWrite(dir, "signal", true))
		path, err := syscall.UTF16PtrFromString(filepath.Join(dir, "signal"))
		jobRequire(t, err)
		// Hold the signal without file sharing to reproduce the native error.
		h, err := syscall.CreateFile(path, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		jobRequire(t, err)
		closed := false
		t.Cleanup(func() {
			if !closed {
				jobRequire(t, syscall.CloseHandle(h))
			}
		})
		var value bool
		err = jobRead(dir, "signal", &value)
		if !errors.Is(err, syscall.Errno(32)) {
			t.Fatalf("fixture did not reproduce sharing violation: %v", err)
		}
		got, err := jobSignal(dir, "signal")
		if err != nil || got {
			t.Fatalf("inaccessible signal must remain pending: got=%t err=%v", got, err)
		}
		if err := jobAwait(dir, "signal", &value, time.Now()); err == nil {
			t.Fatal("pending sharing violation escaped the original deadline")
		}
		jobRequire(t, syscall.CloseHandle(h))
		closed = true
		jobRequire(t, jobAwait(dir, "signal", &value, time.Now().Add(jobObserve)))
		if !value || jobReadPending(syscall.ERROR_ACCESS_DENIED) {
			t.Fatal("received signal or permanent error classified incorrectly")
		}
	})
}

func TestWindowsJobHandleChurn(t *testing.T) {
	spec := jobTestIsolated(t, "churn", nil)
	var counts []uint32
	jobRequire(t, jobRead(spec.dir, "handles.json", &counts))
	if len(counts) != 2 || counts[1] > counts[0]+4 {
		t.Fatalf("invalid isolated handle count evidence: %v", counts)
	}
	t.Logf("32 rounds after warmup: handles before=%d after=%d tolerance=4", counts[0], counts[1])
}
