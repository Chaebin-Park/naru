//go:build windows && amd64

package runner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// Concrete call boundary for the owned launcher. Tests substitute individual
// operations; failure protocols and process witnesses are not production code.
type windowsCalls struct {
	createJob    func() (syscall.Handle, error)
	configureJob func(syscall.Handle) error
	pipe         func() (*os.File, *os.File, error)
	duplicate    func(syscall.Handle) (syscall.Handle, error)
	initAttrs    func(*windowsAttributes) error
	updateAttr   func(*windowsAttributes, uintptr, []syscall.Handle) error
	create       func(windowsPrepared, *jobStartup) (syscall.ProcessInformation, error)
	member       func(syscall.Handle, syscall.Handle, bool) error
	resume       func(syscall.ProcessInformation) error
	wait         func(syscall.Handle, uint32) (uint32, error)
	exit         func(syscall.Handle, *uint32) error
	active       func(syscall.Handle) (uint32, error)
	terminate    func(syscall.Handle) error
	closeHandle  func(string, syscall.Handle) error
	closePipe    func(*os.File) error
	copy         func(string, io.Writer, io.Reader) (int64, error)
}

func nativeWindowsCalls() windowsCalls {
	return windowsCalls{
		createJob: windowsCreateJob, configureJob: windowsConfigureJob,
		pipe: windowsMakePipe, duplicate: windowsDuplicate,
		initAttrs: windowsInitAttributes, updateAttr: windowsUpdateAttribute,
		create: windowsCreateProcess, member: jobMember, resume: jobResume,
		wait: syscall.WaitForSingleObject, exit: syscall.GetExitCodeProcess,
		active: jobActive, terminate: windowsTerminateJob,
		closeHandle: func(_ string, h syscall.Handle) error { return syscall.CloseHandle(h) },
		closePipe:   (*os.File).Close,
		copy: func(_ string, dst io.Writer, src io.Reader) (int64, error) {
			// Avoid File.WriteTo/ReaderFrom retaining a pipe reference across an
			// arbitrary application's Write. Close must not depend on that writer.
			return io.Copy(struct{ io.Writer }{dst}, struct{ io.Reader }{src})
		},
	}
}

func windowsMakePipe() (*os.File, *os.File, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	// Unlike Unix, os.Pipe's original Windows handles are inheritable.
	err = errors.Join(
		syscall.SetHandleInformation(syscall.Handle(r.Fd()), syscall.HANDLE_FLAG_INHERIT, 0),
		syscall.SetHandleInformation(syscall.Handle(w.Fd()), syscall.HANDLE_FLAG_INHERIT, 0))
	if err != nil {
		return nil, nil, errors.Join(err, r.Close(), w.Close())
	}
	return r, w, nil
}

func windowsCreateJob() (syscall.Handle, error) {
	r, _, err := jobCreate.Call(0, 0)
	if r == 0 {
		return 0, fmt.Errorf("CreateJobObjectW: %w", err)
	}
	return syscall.Handle(r), nil
}

func windowsConfigureJob(h syscall.Handle) error {
	limits := jobLimits{Basic: jobBasicLimits{Flags: jobKillOnClose}}
	// #nosec G103 -- AMD64 ABI assertions cover the live synchronous input buffer.
	r, _, err := jobSetInfo.Call(uintptr(h), 9, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	runtime.KeepAlive(&limits)
	if r == 0 {
		return fmt.Errorf("SetInformationJobObject: %w", err)
	}
	var flags uint32
	// #nosec G103 -- Live DWORD output; no job handle is ever duplicated or exported.
	r, _, err = jobHandleInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&flags)))
	if r == 0 {
		return fmt.Errorf("GetHandleInformation: %w", err)
	}
	if flags&syscall.HANDLE_FLAG_INHERIT != 0 {
		return errors.New("job handle is inheritable")
	}
	return nil
}

func windowsDuplicate(h syscall.Handle) (syscall.Handle, error) {
	self, err := syscall.GetCurrentProcess()
	if err != nil {
		return 0, err
	}
	var dup syscall.Handle
	err = syscall.DuplicateHandle(self, h, self, &dup, 0, true, syscall.DUPLICATE_SAME_ACCESS)
	return dup, err
}

type windowsAttributes struct {
	storage       []uintptr
	jobs, handles []syscall.Handle
	ptr           *byte
	initialized   bool
}

func windowsInitAttributes(a *windowsAttributes) error {
	var size uintptr
	// #nosec G103 -- Documented size probe for exactly two startup attributes.
	r, _, err := jobInitAttrs.Call(0, 2, 0, uintptr(unsafe.Pointer(&size)))
	if r != 0 || !errors.Is(err, syscall.ERROR_INSUFFICIENT_BUFFER) || size == 0 || size > 1<<20 {
		return fmt.Errorf("attribute size probe: result=%d size=%d error=%v", r, size, err)
	}
	a.storage = make([]uintptr, (size+7)/8)
	// #nosec G103 -- uintptr storage gives native alignment and is kept through deletion.
	a.ptr = (*byte)(unsafe.Pointer(&a.storage[0]))
	// #nosec G103 -- Aligned backing buffer and live SIZE_T; two attributes were probed.
	r, _, err = jobInitAttrs.Call(uintptr(unsafe.Pointer(a.ptr)), 2, 0, uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return fmt.Errorf("InitializeProcThreadAttributeList: %w", err)
	}
	a.initialized = true
	return nil
}

func windowsUpdateAttribute(a *windowsAttributes, kind uintptr, handles []syscall.Handle) error {
	if len(handles) == 0 {
		return errors.New("empty startup handle attribute")
	}
	// #nosec G103 -- Owned handle arrays remain reachable until attribute-list deletion.
	r, _, err := jobUpdateAttrs.Call(uintptr(unsafe.Pointer(a.ptr)), 0, kind, uintptr(unsafe.Pointer(&handles[0])), uintptr(len(handles))*unsafe.Sizeof(handles[0]), 0, 0)
	runtime.KeepAlive(handles)
	if r == 0 {
		return fmt.Errorf("UpdateProcThreadAttribute: %w", err)
	}
	return nil
}

func (a *windowsAttributes) close() {
	if a.initialized {
		// #nosec G103 -- Win32 deletion has no failure return; the list was initialized.
		_, _, _ = jobDeleteAttrs.Call(uintptr(unsafe.Pointer(a.ptr)))
	}
	runtime.KeepAlive(a.storage)
	runtime.KeepAlive(a.jobs)
	runtime.KeepAlive(a.handles)
}

type windowsPrepared struct {
	app, command, dir *uint16
	env               []uint16
}

func windowsCreateProcess(p windowsPrepared, si *jobStartup) (syscall.ProcessInformation, error) {
	var pi syscall.ProcessInformation
	// The only inherited handles are the standard handles in HANDLE_LIST.
	err := syscall.CreateProcess(p.app, p.command, nil, nil, true,
		syscall.CREATE_UNICODE_ENVIRONMENT|jobExtendedStartup|jobCreateSuspended,
		&p.env[0], p.dir, &si.StartupInfo, &pi)
	runtime.KeepAlive(p)
	runtime.KeepAlive(si)
	return pi, err
}

func windowsTerminateJob(h syscall.Handle) error {
	r, _, err := jobTerminate.Call(uintptr(h), 1)
	if r == 0 {
		return fmt.Errorf("TerminateJobObject: %w", err)
	}
	return nil
}
