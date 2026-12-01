//go:build windows && amd64

package runner

import (
	"fmt"
	"syscall"
	"unsafe"
)

// Shared Win32 ABI, promoted from the native feasibility acceptance. Keep the
// process protocols and witness handles in test files. The launcher is amd64-only.
const (
	jobKillOnClose         = 0x2000
	jobExtendedStartup     = 0x00080000
	jobCreateSuspended     = 0x00000004
	jobListAttribute       = 0x0002000d
	jobHandleListAttribute = 0x00020002
)

var (
	jobKernel       = syscall.NewLazyDLL("kernel32.dll")
	jobCreate       = jobKernel.NewProc("CreateJobObjectW")
	jobSetInfo      = jobKernel.NewProc("SetInformationJobObject")
	jobQueryInfo    = jobKernel.NewProc("QueryInformationJobObject")
	jobContains     = jobKernel.NewProc("IsProcessInJob")
	jobTerminate    = jobKernel.NewProc("TerminateJobObject")
	jobInitAttrs    = jobKernel.NewProc("InitializeProcThreadAttributeList")
	jobUpdateAttrs  = jobKernel.NewProc("UpdateProcThreadAttribute")
	jobDeleteAttrs  = jobKernel.NewProc("DeleteProcThreadAttributeList")
	jobResumeThread = jobKernel.NewProc("ResumeThread")
	jobHandleInfo   = jobKernel.NewProc("GetHandleInformation")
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

type jobStartup struct {
	syscall.StartupInfo
	Attributes *byte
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
	// #nosec G103 -- ABI-checked accounting buffer for the retained exact job handle.
	r, _, e := jobQueryInfo.Call(uintptr(job), 1, uintptr(unsafe.Pointer(&accounting)), unsafe.Sizeof(accounting), 0)
	if r == 0 {
		return 0, fmt.Errorf("QueryInformationJobObject accounting: %w", e)
	}
	return accounting.Active, nil
}

func jobResume(pi syscall.ProcessInformation) error {
	r, _, e := jobResumeThread.Call(uintptr(pi.Thread))
	if r != 1 {
		return fmt.Errorf("ResumeThread: previous count=%d error=%v", r, e)
	}
	return nil
}
