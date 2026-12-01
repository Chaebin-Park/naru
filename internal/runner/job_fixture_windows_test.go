//go:build windows && amd64

package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// These bindings are an amd64, test-only feasibility experiment, not a runner.
// No job handle is named, inherited, or duplicated. Fixtures need no inherited
// stdio; bInheritHandles is FALSE. Production I/O would need its own HANDLE_LIST.
const (
	jobKillOnClose       = 0x2000
	jobBreakawayOK       = 0x0800
	jobSilentBreakawayOK = 0x1000
	jobCreateSuspended   = 0x00000004
	jobCreateBreakaway   = 0x01000000
	jobCreateNoWindow    = 0x08000000
	jobExtendedStartup   = 0x00080000
	jobListAttribute     = 0x0002000d
	jobQueryProcess      = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION
	jobObserve           = 10 * time.Second
	jobInvalidHandle     = syscall.Errno(6)  // ERROR_INVALID_HANDLE
	jobInvalidParameter  = syscall.Errno(87) // ERROR_INVALID_PARAMETER
)

var (
	jobKernel             = syscall.NewLazyDLL("kernel32.dll")
	jobCreate             = jobKernel.NewProc("CreateJobObjectW")
	jobSetInfo            = jobKernel.NewProc("SetInformationJobObject")
	jobQueryInfo          = jobKernel.NewProc("QueryInformationJobObject")
	jobContains           = jobKernel.NewProc("IsProcessInJob")
	jobTerminate          = jobKernel.NewProc("TerminateJobObject")
	jobInitAttrs          = jobKernel.NewProc("InitializeProcThreadAttributeList")
	jobUpdateAttrs        = jobKernel.NewProc("UpdateProcThreadAttribute")
	jobDeleteAttrs        = jobKernel.NewProc("DeleteProcThreadAttributeList")
	jobResumeThread       = jobKernel.NewProc("ResumeThread")
	jobHandleInfo         = jobKernel.NewProc("GetHandleInformation")
	jobHandleCount        = jobKernel.NewProc("GetProcessHandleCount")
	jobProcessImage       = jobKernel.NewProc("QueryFullProcessImageNameW")
	errJobInjected        = errors.New("injected fixture setup failure")
	errJobCleanupInjected = errors.New("injected cleanup failure after successful disposal")
)

type jobBasicLimits struct {
	ProcessTime, JobTime   int64
	Flags                  uint32
	MinWorking, MaxWorking uintptr
	ActiveLimit            uint32
	Affinity               uintptr
	Priority, Scheduling   uint32
}

type jobLimits struct {
	Basic                                          jobBasicLimits
	IO                                             [6]uint64
	ProcessMemory, JobMemory, PeakProcess, PeakJob uintptr
}

type jobAccounting struct {
	User, Kernel, PeriodUser, PeriodKernel int64
	Faults, Total, Active, Terminated      uint32
}

type jobProcessList struct {
	Assigned, Listed uint32
	IDs              [64]uintptr
}

type jobStartup struct {
	syscall.StartupInfo
	Attributes *byte
}

type jobSpec struct {
	role, dir string
	deadline  time.Time
}

// Creation timestamps, a live-process check, and fresh bounded handshakes bind
// each announcement to a retained handle. A mismatched handle is only closed;
// cleanup never reopens a PID from persisted metadata.
type jobIdentity struct {
	Role     string
	PID      uint32
	Created  syscall.Filetime
	Deadline int64
}

type jobAnnouncement struct {
	Processes []jobIdentity
}

// Negative acceptance distinguishes a native rejection from cleanup failure.
// The original cause remains inspectable, but it never hides Cleanup.
type jobLaunchFailure struct {
	Stage   string
	Cause   error
	Cleanup error
}

func (e *jobLaunchFailure) Error() string {
	return fmt.Sprintf("%s: %v; cleanup: %v", e.Stage, e.Cause, e.Cleanup)
}

func (e *jobLaunchFailure) Unwrap() error { return e.Cause }

func jobExpectedFailure(stage string, err error) bool {
	if err == nil {
		return false
	}
	var native *jobLaunchFailure
	if errors.As(err, &native) && native.Cleanup != nil {
		return false
	}
	switch stage {
	case "invalid-job":
		return native != nil && native.Stage == "CreateProcessW" &&
			(errors.Is(native.Cause, jobInvalidHandle) || errors.Is(native.Cause, jobInvalidParameter))
	case "invalid-attribute":
		return native != nil && native.Stage == "UpdateProcThreadAttribute JOB_LIST" &&
			(errors.Is(native.Cause, syscall.Errno(24)) || errors.Is(native.Cause, jobInvalidParameter)) // ERROR_BAD_LENGTH
	case "missing-image":
		return native != nil && native.Stage == "CreateProcessW" && errors.Is(native.Cause, syscall.ERROR_FILE_NOT_FOUND)
	default:
		return errors.Is(err, errJobInjected)
	}
}

func jobFault(stage, failAt string) error {
	if stage == failAt {
		return fmt.Errorf("%s: %w", stage, errJobInjected)
	}
	return nil
}

func jobNew(failAt string) (h syscall.Handle, err error) {
	r, _, e := jobCreate.Call(0, 0)
	if r == 0 {
		return 0, fmt.Errorf("CreateJobObjectW: %w", e)
	}
	h = syscall.Handle(r)
	defer func() {
		if err != nil {
			if closeErr := syscall.CloseHandle(h); closeErr != nil {
				// Do not let an expected injection hide a cleanup failure.
				err = fmt.Errorf("job setup failed (%v); close: %w", err, closeErr)
			}
			h = 0
		}
	}()
	if err = jobFault("job-created", failAt); err != nil {
		return h, err
	}
	limits := jobLimits{Basic: jobBasicLimits{Flags: jobKillOnClose}}
	// #nosec G103 -- ABI-checked Win32 structure used only for this owned test job.
	r, _, e = jobSetInfo.Call(uintptr(h), 9, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	runtime.KeepAlive(&limits)
	if r == 0 {
		return h, fmt.Errorf("SetInformationJobObject: %w", e)
	}
	if err = jobFault("job-configured", failAt); err != nil {
		return h, err
	}
	var flags uint32
	// #nosec G103 -- Win32 writes a DWORD to this live, correctly sized local.
	r, _, e = jobHandleInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&flags)))
	if r == 0 {
		return h, fmt.Errorf("GetHandleInformation: %w", e)
	}
	if flags&syscall.HANDLE_FLAG_INHERIT != 0 {
		return h, errors.New("job handle is inheritable")
	}
	var got jobLimits
	// #nosec G103 -- ABI-checked Win32 output buffer for this owned test job.
	r, _, e = jobQueryInfo.Call(uintptr(h), 9, uintptr(unsafe.Pointer(&got)), unsafe.Sizeof(got), 0)
	if r == 0 {
		return h, fmt.Errorf("QueryInformationJobObject limits: %w", e)
	}
	if got.Basic.Flags != jobKillOnClose || got.Basic.Flags&(jobBreakawayOK|jobSilentBreakawayOK) != 0 {
		return h, fmt.Errorf("unexpected job limits: %#x", got.Basic.Flags)
	}
	return h, nil
}

// jobLaunch only starts this test executable. Ordinary descendants deliberately
// use no attribute list: inheritance must come from their parent's job chain.
// failAt is bounded fault injection; it is never exposed to production code.
func jobLaunch(jobs []syscall.Handle, spec jobSpec, flags uint32, failAt string) (pi syscall.ProcessInformation, err error) {
	exe, err := os.Executable()
	if err != nil {
		return pi, err
	}
	if failAt == "missing-image" {
		exe = filepath.Join(spec.dir, "missing-fixture.exe")
	}
	app, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return pi, err
	}
	args := []string{exe, "-test.run=^TestWindowsJobFixture$", "-test.timeout=75s", "--", spec.role, strconv.FormatInt(spec.deadline.UnixNano(), 10)}
	for i := range args {
		args[i] = syscall.EscapeArg(args[i])
	}
	command, err := syscall.UTF16PtrFromString(strings.Join(args, " "))
	if err != nil {
		return pi, err
	}
	dir, err := syscall.UTF16PtrFromString(spec.dir)
	if err != nil {
		return pi, err
	}
	si := jobStartup{}
	si.Cb = uint32(unsafe.Sizeof(si.StartupInfo))
	if len(jobs) != 0 {
		var size uintptr
		// #nosec G103 -- Documented Win32 size probe; no process exists yet.
		r, _, e := jobInitAttrs.Call(0, 1, 0, uintptr(unsafe.Pointer(&size)))
		if r != 0 || !errors.Is(e, syscall.ERROR_INSUFFICIENT_BUFFER) || size == 0 || size > 1<<20 {
			return pi, fmt.Errorf("attribute size probe: result=%d size=%d error=%v", r, size, e)
		}
		// uintptr storage supplies native alignment. Go retains both the buffer
		// and the handle array until AFTER DeleteProcThreadAttributeList.
		attrs := make([]uintptr, (size+unsafe.Sizeof(uintptr(0))-1)/unsafe.Sizeof(uintptr(0)))
		// #nosec G103 -- Aligned backing storage for the opaque Win32 attribute list.
		si.Attributes = (*byte)(unsafe.Pointer(&attrs[0]))
		// #nosec G103 -- Pointers stay live through list destruction below.
		r, _, e = jobInitAttrs.Call(uintptr(unsafe.Pointer(si.Attributes)), 1, 0, uintptr(unsafe.Pointer(&size)))
		if r == 0 {
			return pi, fmt.Errorf("InitializeProcThreadAttributeList: %w", e)
		}
		defer func() {
			// #nosec G103 -- Delete has no return value; the list was initialized above.
			_, _, _ = jobDeleteAttrs.Call(uintptr(unsafe.Pointer(si.Attributes)))
			runtime.KeepAlive(attrs)
			runtime.KeepAlive(jobs)
		}()
		if err = jobFault("attributes-initialized", failAt); err != nil {
			return pi, err
		}
		jobBytes := uintptr(len(jobs)) * unsafe.Sizeof(jobs[0])
		if failAt == "invalid-attribute" {
			jobBytes = 0
		}
		// #nosec G103 -- Job handles are values, not inherited handles; storage remains live.
		r, _, e = jobUpdateAttrs.Call(uintptr(unsafe.Pointer(si.Attributes)), 0, jobListAttribute, uintptr(unsafe.Pointer(&jobs[0])), jobBytes, 0, 0)
		if r == 0 {
			return pi, &jobLaunchFailure{Stage: "UpdateProcThreadAttribute JOB_LIST", Cause: e}
		}
		if err = jobFault("attributes-updated", failAt); err != nil {
			return pi, err
		}
		si.Cb = uint32(unsafe.Sizeof(si))
		flags |= jobExtendedStartup
	}
	// Always retain both native handles, including on an unexpected partial
	// failure. In failure tests CREATE_SUSPENDED prevents any fixture execution.
	err = syscall.CreateProcess(app, command, nil, nil, false, flags|jobCreateNoWindow, nil, dir, &si.StartupInfo, &pi)
	runtime.KeepAlive(&si)
	if err == nil {
		err = jobFault("process-created", failAt)
		if failAt == "cleanup-failed" {
			err = errJobInjected
		}
	}
	if err != nil {
		cleanupErr := jobDisposeProcess(pi)
		if failAt == "cleanup-failed" && cleanupErr == nil {
			// Actually dispose the handles, then inject the error signal. The
			// regression must fail classification without leaking native state.
			cleanupErr = errJobCleanupInjected
		}
		return syscall.ProcessInformation{}, &jobLaunchFailure{Stage: "CreateProcessW", Cause: err, Cleanup: cleanupErr}
	}
	return pi, nil
}

func jobResume(pi syscall.ProcessInformation) error {
	r, _, e := jobResumeThread.Call(uintptr(pi.Thread))
	if r != 1 {
		return fmt.Errorf("ResumeThread: previous count=%d error=%v", r, e)
	}
	return nil
}

func jobMember(process, job syscall.Handle, want bool) error {
	var member int32
	// #nosec G103 -- Win32 BOOL output for retained process and job handles.
	r, _, e := jobContains.Call(uintptr(process), uintptr(job), uintptr(unsafe.Pointer(&member)))
	if r == 0 {
		return fmt.Errorf("IsProcessInJob: %w", e)
	}
	if (member != 0) != want {
		return fmt.Errorf("exact job membership: got=%t want=%t", member != 0, want)
	}
	return nil
}

func jobActive(job syscall.Handle) (uint32, error) {
	var accounting jobAccounting
	// #nosec G103 -- ABI-checked accounting buffer for a retained test job handle.
	r, _, e := jobQueryInfo.Call(uintptr(job), 1, uintptr(unsafe.Pointer(&accounting)), unsafe.Sizeof(accounting), 0)
	if r == 0 {
		return 0, fmt.Errorf("QueryInformationJobObject accounting: %w", e)
	}
	return accounting.Active, nil
}

func jobMemberPIDs(job syscall.Handle) ([]uintptr, error) {
	var members jobProcessList
	// #nosec G103 -- Bounded, ABI-checked PID-list buffer for an owned fixture job.
	r, _, e := jobQueryInfo.Call(uintptr(job), 3, uintptr(unsafe.Pointer(&members)), unsafe.Sizeof(members), 0)
	if r == 0 {
		return nil, fmt.Errorf("QueryInformationJobObject process IDs: %w", e)
	}
	if members.Assigned != members.Listed || members.Listed > uint32(len(members.IDs)) {
		return nil, errors.New("incomplete fixture job process list")
	}
	return members.IDs[:members.Listed], nil
}

func jobImage(process syscall.Handle) (string, error) {
	var name [32768]uint16
	size := uint32(len(name))
	// #nosec G103 -- Bounded UTF-16 output and DWORD length for a retained process handle.
	r, _, e := jobProcessImage.Call(uintptr(process), 0, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return "", fmt.Errorf("QueryFullProcessImageNameW: %w", e)
	}
	if size == 0 || size > uint32(len(name)) {
		return "", errors.New("invalid fixture process image length")
	}
	return syscall.UTF16ToString(name[:size]), nil
}

func jobWaitEmpty(job syscall.Handle) error {
	deadline := time.Now().Add(jobObserve)
	for {
		n, err := jobActive(job)
		if err != nil || n == 0 {
			return err
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("job still has %d active processes", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func jobStop(job syscall.Handle) error {
	r, _, e := jobTerminate.Call(uintptr(job), 1)
	if r == 0 {
		return fmt.Errorf("TerminateJobObject: %w", e)
	}
	return jobWaitEmpty(job)
}

func jobWait(process syscall.Handle, deadline time.Time) error {
	remaining := time.Until(deadline)
	if remaining < 0 {
		remaining = 0
	}
	state, err := syscall.WaitForSingleObject(process, uint32(remaining/time.Millisecond))
	if err != nil || state != syscall.WAIT_OBJECT_0 {
		return fmt.Errorf("process handle not signaled: state=%d error=%v", state, err)
	}
	return nil
}

func jobAlive(process syscall.Handle) error {
	state, err := syscall.WaitForSingleObject(process, 0)
	if err != nil || state != syscall.WAIT_TIMEOUT {
		return fmt.Errorf("process not alive: state=%d error=%v", state, err)
	}
	return nil
}

func jobDisposeProcess(pi syscall.ProcessInformation) error {
	var result error
	if pi.Process != 0 {
		state, err := syscall.WaitForSingleObject(pi.Process, 0)
		if err != nil || state != syscall.WAIT_OBJECT_0 {
			result = errors.Join(result, err, syscall.TerminateProcess(pi.Process, 1), jobWait(pi.Process, time.Now().Add(jobObserve)))
		}
		result = errors.Join(result, syscall.CloseHandle(pi.Process))
	}
	if pi.Thread != 0 {
		result = errors.Join(result, syscall.CloseHandle(pi.Thread))
	}
	return result
}

func jobIdentify(process syscall.Handle, pid uint32, spec jobSpec) (jobIdentity, error) {
	id := jobIdentity{Role: spec.role, PID: pid, Deadline: spec.deadline.UnixNano()}
	var exit, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(process, &id.Created, &exit, &kernel, &user); err != nil {
		return id, err
	}
	return id, jobAlive(process)
}

func jobOpen(id jobIdentity, deadline time.Time) (syscall.Handle, error) {
	if id.PID <= 1 || id.Deadline != deadline.UnixNano() || time.Until(deadline) < 30*time.Second {
		return 0, errors.New("invalid fixture identity or insufficient safety lifetime")
	}
	h, err := syscall.OpenProcess(syscall.SYNCHRONIZE|syscall.PROCESS_TERMINATE|jobQueryProcess, false, id.PID)
	if err != nil {
		return 0, err
	}
	got, err := jobIdentify(h, id.PID, jobSpec{role: id.Role, deadline: deadline})
	if err != nil || got.Created != id.Created {
		return 0, errors.Join(errors.New("fixture process identity changed"), err, syscall.CloseHandle(h))
	}
	return h, nil
}

func jobWrite(dir, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	// #nosec G703 -- Fixed protocol names in a test-owned temporary directory.
	if err := os.WriteFile(filepath.Join(dir, name+".tmp"), data, 0o600); err != nil {
		return err
	}
	return os.Rename(filepath.Join(dir, name+".tmp"), filepath.Join(dir, name))
}

func jobRead(dir, name string, value any) error {
	// #nosec G304 -- Fixed protocol names in a test-owned temporary directory.
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func jobReadPending(err error) bool {
	// Rename publication can briefly deny opens on Windows. These states are
	// pending, never a received signal; callers retain their original deadline.
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.Errno(32)) || errors.Is(err, syscall.Errno(33))
}

func jobAwait(dir, name string, value any, deadline time.Time) error {
	for {
		err := jobRead(dir, name, value)
		if !jobReadPending(err) {
			return err
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("fixture handshake deadline: %s: %w", name, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func jobSignal(dir, name string) (bool, error) {
	var got bool
	err := jobRead(dir, name, &got)
	if jobReadPending(err) {
		return false, nil
	}
	if err == nil && !got {
		return false, fmt.Errorf("invalid fixture signal: %s", name)
	}
	return got, err
}

// A fixture process has a 60-second safety lifetime from the parent's launch
// decision, not a fresh deadline at each generation. Expiry is always failure.
func TestWindowsJobFixture(t *testing.T) {
	if len(os.Args) < 4 || os.Args[len(os.Args)-3] != "--" {
		return
	}
	deadline, err := strconv.ParseInt(os.Args[len(os.Args)-1], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	spec := jobSpec{role: os.Args[len(os.Args)-2], dir: ".", deadline: time.Unix(0, deadline)}
	if remaining := time.Until(spec.deadline); remaining <= 0 || remaining > time.Minute {
		t.Fatal("invalid fixture safety deadline")
	}
	switch spec.role {
	case "child", "grandchild", "unrelated":
		err = jobTree(spec)
	case "controller-suspended", "controller-tree":
		err = jobController(spec)
	case "nested", "incompatible", "breakaway", "churn":
		err = jobIsolatedCase(spec)
	default:
		err = errors.New("unknown job fixture role")
	}
	result := "ok"
	if err != nil {
		result = err.Error()
	}
	if writeErr := jobWrite(spec.dir, spec.role+"-result.json", result); writeErr != nil {
		t.Error(writeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func jobTree(spec jobSpec) (err error) {
	var grandchild syscall.ProcessInformation
	if spec.role == "child" {
		childSpec := spec
		childSpec.role = "grandchild"
		// Ordinary immediate creation: no JOB_LIST, assignment, or breakaway.
		grandchild, err = jobLaunch(nil, childSpec, 0, "")
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, jobDisposeProcess(grandchild)) }()
	}
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return err
	}
	pid := os.Getpid()
	if pid <= 1 || pid > 1<<32-1 {
		return errors.New("invalid native fixture PID")
	}
	id, err := jobIdentify(self, uint32(pid), spec)
	if err != nil {
		return err
	}
	if err := jobWrite(spec.dir, spec.role+".json", id); err != nil {
		return err
	}
	for time.Now().Before(spec.deadline) {
		release, err := jobSignal(spec.dir, "release-"+spec.role)
		if err != nil {
			return err
		}
		if release {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("fixture safety deadline expired")
}

func jobController(spec jobSpec) (err error) {
	job, err := jobNew("")
	if err != nil {
		return err
	}
	var owned []syscall.ProcessInformation
	// On ANY error or pre-ack abort the controller terminates the job, waits
	// for ActiveProcesses=0 and retained handles, then closes everything. An
	// intentional TerminateProcess bypasses this defer in the crash test.
	defer func() {
		err = errors.Join(err, jobStop(job))
		for _, pi := range owned {
			err = errors.Join(err, jobWait(pi.Process, time.Now().Add(jobObserve)), jobDisposeProcess(pi))
		}
		err = errors.Join(err, syscall.CloseHandle(job))
	}()
	childSpec := spec
	childSpec.role = "child"
	pi, err := jobLaunch([]syscall.Handle{job}, childSpec, jobCreateSuspended, "")
	if err != nil {
		return err
	}
	owned = append(owned, pi)
	if err := jobMember(pi.Process, job, true); err != nil {
		return err
	}
	id, err := jobIdentify(pi.Process, pi.ProcessId, childSpec)
	if err != nil {
		return err
	}
	announcement := jobAnnouncement{Processes: []jobIdentity{id}}
	if spec.role == "controller-tree" {
		if err := jobResume(pi); err != nil {
			return err
		}
		var grandchild jobIdentity
		if err := jobAwait(spec.dir, "grandchild.json", &grandchild, time.Now().Add(jobObserve)); err != nil {
			return err
		}
		h, err := jobOpen(grandchild, spec.deadline)
		if err != nil {
			return err
		}
		owned = append(owned, syscall.ProcessInformation{Process: h})
		if err := jobMember(h, job, true); err != nil {
			return err
		}
		announcement.Processes = append(announcement.Processes, grandchild)
	}
	if err := jobWrite(spec.dir, "announcement.json", announcement); err != nil {
		return err
	}
	acknowledged := false
	for time.Now().Before(spec.deadline) {
		abort, err := jobSignal(spec.dir, "abort")
		if err != nil || abort {
			return err
		}
		if !acknowledged {
			var ack jobAnnouncement
			err := jobRead(spec.dir, "ack.json", &ack)
			if err == nil {
				if len(ack.Processes) != len(announcement.Processes) {
					return errors.New("incomplete process-handle acknowledgement")
				}
				for i := range ack.Processes {
					if ack.Processes[i] != announcement.Processes[i] {
						return errors.New("process-handle acknowledgement mismatch")
					}
				}
				if time.Until(spec.deadline) < 30*time.Second {
					return errors.New("controller has insufficient safety lifetime")
				}
				if err := jobWrite(spec.dir, "armed", true); err != nil {
					return err
				}
				acknowledged = true
			} else if !jobReadPending(err) {
				return err
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("controller safety deadline expired")
}

func jobIsolatedCase(spec jobSpec) (err error) {
	if spec.role == "churn" {
		return jobChurn(spec)
	}
	childSpec := spec
	childSpec.role = "grandchild"
	if spec.role == "breakaway" {
		pi, launchErr := jobLaunch(nil, childSpec, jobCreateSuspended|jobCreateBreakaway, "")
		// Even an unexpectedly successful breakaway stays suspended and is
		// cleaned through the returned handles before reporting the failure.
		if launchErr == nil {
			return errors.Join(errors.New("CREATE_BREAKAWAY_FROM_JOB unexpectedly succeeded"), jobDisposeProcess(pi))
		}
		var failure *jobLaunchFailure
		if !errors.As(launchErr, &failure) || failure.Stage != "CreateProcessW" || failure.Cleanup != nil || !errors.Is(failure.Cause, syscall.ERROR_ACCESS_DENIED) {
			return fmt.Errorf("breakaway did not return ERROR_ACCESS_DENIED: %w", launchErr)
		}
		return nil
	}
	outer, err := jobNew("")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, jobStop(outer), syscall.CloseHandle(outer)) }()
	inner, err := jobNew("")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, jobStop(inner), syscall.CloseHandle(inner)) }()
	if spec.role == "incompatible" {
		// Two populated, disjoint jobs cannot be turned into an ordered
		// parent/child chain: the inner job already contains a process that
		// is not in the proposed outer job. Establish this actual topology
		// rather than assuming UI limits forbid creation-time JOB_LIST.
		first, launchErr := jobLaunch([]syscall.Handle{outer}, childSpec, jobCreateSuspended, "")
		if launchErr != nil {
			return launchErr
		}
		defer func() { err = errors.Join(err, jobDisposeProcess(first)) }()
		second, launchErr := jobLaunch([]syscall.Handle{inner}, childSpec, jobCreateSuspended, "")
		if launchErr != nil {
			return launchErr
		}
		defer func() { err = errors.Join(err, jobDisposeProcess(second)) }()
		if err := errors.Join(jobMember(first.Process, outer, true), jobMember(first.Process, inner, false),
			jobMember(second.Process, inner, true), jobMember(second.Process, outer, false)); err != nil {
			return err
		}
		for _, h := range []syscall.Handle{outer, inner} {
			active, queryErr := jobActive(h)
			if queryErr != nil || active != 1 {
				return fmt.Errorf("disjoint suspended topology not established: active=%d error=%v", active, queryErr)
			}
		}
		pi, rejection := jobLaunch([]syscall.Handle{outer, inner}, childSpec, jobCreateSuspended, "")
		if rejection == nil {
			return errors.Join(errors.New("creation across incompatible populated jobs unexpectedly succeeded"), jobDisposeProcess(pi))
		}
		var failure *jobLaunchFailure
		if !errors.As(rejection, &failure) || failure.Stage != "CreateProcessW" || failure.Cleanup != nil || !errors.Is(failure.Cause, syscall.ERROR_ACCESS_DENIED) {
			return fmt.Errorf("incompatible topology did not cleanly reject with ERROR_ACCESS_DENIED: %w", rejection)
		}
		// Failed creation must not terminate or move either existing owner.
		if err := errors.Join(jobAlive(first.Process), jobAlive(second.Process),
			jobMember(first.Process, inner, false), jobMember(second.Process, outer, false)); err != nil {
			return err
		}
		return nil
	}
	pi, launchErr := jobLaunch([]syscall.Handle{outer, inner}, childSpec, jobCreateSuspended, "")
	if launchErr == nil {
		defer func() { err = errors.Join(err, jobDisposeProcess(pi)) }()
	}
	if launchErr != nil {
		return launchErr
	}
	if err := errors.Join(jobMember(pi.Process, outer, true), jobMember(pi.Process, inner, true)); err != nil {
		return err
	}
	if err := jobResume(pi); err != nil {
		return err
	}
	var ready jobIdentity
	if err := jobAwait(spec.dir, "grandchild.json", &ready, time.Now().Add(jobObserve)); err != nil {
		return err
	}
	if err := errors.Join(jobMember(pi.Process, outer, true), jobMember(pi.Process, inner, true)); err != nil {
		return err
	}
	return errors.Join(jobStop(inner), jobWait(pi.Process, time.Now().Add(jobObserve)), jobWaitEmpty(outer))
}

func jobCountHandles() (uint32, error) {
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0, err
	}
	var count uint32
	// #nosec G103 -- DWORD output for this isolated fixture's pseudo process handle.
	r, _, e := jobHandleCount.Call(uintptr(self), uintptr(unsafe.Pointer(&count)))
	if r == 0 {
		return 0, fmt.Errorf("GetProcessHandleCount: %w", e)
	}
	return count, nil
}

func jobChurn(spec jobSpec) error {
	round := func(stage string) (err error) {
		job, err := jobNew(stage)
		if jobExpectedFailure(stage, err) {
			return nil
		}
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, jobStop(job), syscall.CloseHandle(job)) }()
		pi, launchErr := jobLaunch([]syscall.Handle{job}, spec, jobCreateSuspended, stage)
		if launchErr == nil {
			defer func() { err = errors.Join(err, jobDisposeProcess(pi)) }()
		}
		if stage != "" && !jobExpectedFailure(stage, launchErr) {
			return fmt.Errorf("missing injected failure at %s: %v", stage, launchErr)
		}
		if stage == "" && launchErr != nil {
			return launchErr
		}
		return nil
	}
	stages := []string{"", "job-created", "job-configured", "attributes-initialized", "attributes-updated", "process-created"}
	// Warm the loader, timer, and native-call paths before counting. No other
	// tests run in this process; no t.Parallel or os.Process finalizers apply.
	for _, stage := range stages {
		if err := round(stage); err != nil {
			return err
		}
	}
	before, err := jobCountHandles()
	if err != nil {
		return err
	}
	for i := 0; i < 32; i++ {
		if !time.Now().Before(spec.deadline) {
			return errors.New("handle churn safety deadline expired")
		}
		for _, stage := range stages {
			if err := round(stage); err != nil {
				return err
			}
		}
	}
	after, err := jobCountHandles()
	if err != nil {
		return err
	}
	// Four handles tolerate bounded runtime initialization, while 32 rounds
	// expose even a single leaked handle per round in any exercised stage.
	if after > before+4 {
		return fmt.Errorf("handle churn leaked: before=%d after=%d tolerance=4", before, after)
	}
	return jobWrite(spec.dir, "handles.json", []uint32{before, after})
}
