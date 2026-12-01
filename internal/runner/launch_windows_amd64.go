//go:build windows && amd64

package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// W1 is preparatory: neither product caller invokes this operation yet.
// Env is an explicit captured child environment, not a nil/ambient fallback.
// Nil Stdin means NUL; nonnil Stdin supplies a finite request followed by EOF.
type shellLaunchSpec struct {
	Path                  string
	Args                  []string
	Dir                   string
	Env                   []string
	Stdin                 []byte
	Stdout, Stderr        io.Writer
	Combined              bool
	NaturalDrain, Cleanup time.Duration
}

type windowsCreation uint8

const (
	windowsCreationUnknown windowsCreation = iota
	windowsNotCreated
	windowsCreated
)

type windowsCleanup uint8

const (
	windowsCleanupUnknown windowsCleanup = iota
	windowsCleanupNoProcess
	windowsCleanupConfirmed
	windowsCleanupUncertain
)

type windowsStreamCompletion struct {
	Required, Done, ClosedByCleanup, EarlyClose bool
	Bytes                                       int64
	Err                                         error
	FinishedAt                                  time.Time
}

// Facts are intentionally independent. In particular a valid DWORD can be 259
// or 0xffffffff, and a signaled process does not imply an empty job or joined I/O.
type commandCompletion struct {
	Creation                                       windowsCreation
	ShellSignaled, ExitKnown, ExitAfterTermination bool
	ExitCode                                       uint32

	LaunchErr, WaitErr, ExitErr, AccountingErr, TerminationErr, ReleaseErr error
	ContextErr                                                             error
	Streams                                                                [3]windowsStreamCompletion // stdin, stdout, stderr (unused when combined)

	Cleanup                                                     windowsCleanup
	ProcessIncomplete, OutputDrainExpired, TerminationRequested bool
	JobEmpty                                                    bool

	ShellObservedAt, NaturalDeadline, CleanupStartedAt, CleanupDeadline, NativeFinishedAt time.Time
	JobEmptyObservedAt                                                                    time.Time
}

func (r commandCompletion) err() error {
	var streamErr error
	if r.OutputDrainExpired {
		streamErr = errors.New("output did not finish before the natural-drain deadline")
	}
	for _, s := range r.Streams {
		if !s.EarlyClose {
			streamErr = errors.Join(streamErr, s.Err)
		}
	}
	return errors.Join(r.LaunchErr, r.WaitErr, r.ExitErr, r.AccountingErr,
		r.TerminationErr, r.ReleaseErr, r.ContextErr, streamErr)
}

// runWindowsShell owns all native state and joins every copying goroutine.
// Native cleanup is bounded; an arbitrary caller's Write can delay return after
// that cleanup indefinitely. Caller writers are never closed by the launcher.
func runWindowsShell(ctx context.Context, spec shellLaunchSpec) commandCompletion {
	l := windowsLauncher{spec: spec, calls: nativeWindowsCalls()}
	return l.run(ctx)
}

type windowsPipe struct {
	file            *os.File
	once            sync.Once
	err             error
	closedByCleanup bool
}

func (p *windowsPipe) close(calls windowsCalls, cleanup bool) error {
	p.once.Do(func() {
		p.closedByCleanup = cleanup
		p.err = calls.closePipe(p.file)
	})
	return p.err
}

type windowsCopy struct {
	index         int
	bytes         int64
	err, closeErr error
	finishedAt    time.Time
}

type windowsLauncher struct {
	spec      shellLaunchSpec
	calls     windowsCalls
	result    commandCompletion
	job       syscall.Handle
	pi        syscall.ProcessInformation
	parents   [3]*windowsPipe
	children  []syscall.Handle
	copies    chan windowsCopy
	copyWork  sync.WaitGroup
	pending   int
	uncertain bool
}

func (l *windowsLauncher) run(ctx context.Context) commandCompletion {
	l.result.Creation = windowsNotCreated
	l.result.Cleanup = windowsCleanupNoProcess
	l.copies = make(chan windowsCopy, 3)
	if l.spec.NaturalDrain <= 0 || l.spec.Cleanup <= 0 {
		l.result.LaunchErr = errors.New("positive natural-drain and cleanup budgets required")
		return l.result
	}
	prepared, err := l.prepare()
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = l.start(ctx, prepared)
	}
	if err != nil {
		l.result.LaunchErr = err
	}
	if l.pi.Process != 0 {
		l.monitor(ctx, err != nil)
	}
	l.closeHandle("thread", &l.pi.Thread)
	l.closeHandle("process", &l.pi.Process)
	l.closeHandle("job", &l.job)
	// Native handles and cleanup facts are finalized before closing pipes or
	// joining copying. No outstanding native wait survives the polling loop.
	l.result.NativeFinishedAt = time.Now()
	for i, pipe := range l.parents {
		if pipe != nil {
			l.result.ReleaseErr = errors.Join(l.result.ReleaseErr, pipe.close(l.calls, true))
			// sync.Once publishes the actual closer, independently of copy-result delivery.
			l.result.Streams[i].ClosedByCleanup = pipe.closedByCleanup
		}
	}
	for l.pending > 0 {
		l.acceptCopy(<-l.copies)
	}
	l.copyWork.Wait()
	l.result.ContextErr = ctx.Err()
	return l.result
}

func (l *windowsLauncher) prepare() (windowsPrepared, error) {
	var p windowsPrepared
	if len(l.spec.Args) == 0 {
		return p, errors.New("empty argument vector")
	}
	args := make([]string, len(l.spec.Args))
	for i, arg := range l.spec.Args {
		if strings.IndexByte(arg, 0) >= 0 {
			return p, errors.New("argument contains NUL")
		}
		args[i] = syscall.EscapeArg(arg)
	}
	path, err := windowsExecutable(l.spec.Path, l.spec.Dir)
	if err != nil {
		return p, fmt.Errorf("prepare executable: %w", err)
	}
	p.app, err = syscall.UTF16PtrFromString(path)
	if err != nil {
		return p, err
	}
	p.command, err = syscall.UTF16PtrFromString(strings.Join(args, " "))
	if err != nil {
		return p, err
	}
	if l.spec.Dir != "" {
		p.dir, err = syscall.UTF16PtrFromString(l.spec.Dir)
		if err != nil {
			return p, err
		}
	}
	p.env, err = windowsEnvironment(l.spec.Env)
	return p, err
}

func (l *windowsLauncher) start(ctx context.Context, p windowsPrepared) (err error) {
	l.job, err = l.calls.createJob()
	if err != nil {
		return fmt.Errorf("create_job: %w", err)
	}
	if err = l.calls.configureJob(l.job); err != nil {
		return fmt.Errorf("configure_job: %w", err)
	}
	defer func() {
		for _, h := range l.children {
			l.result.ReleaseErr = errors.Join(l.result.ReleaseErr, l.calls.closeHandle("child", h))
		}
		l.children = nil
	}()
	stdin, err := l.input()
	if err != nil {
		return err
	}
	stdout, err := l.output(1)
	if err != nil {
		return err
	}
	stderr := stdout
	if !l.spec.Combined {
		stderr, err = l.output(2)
		if err != nil {
			return err
		}
	}
	a := windowsAttributes{jobs: []syscall.Handle{l.job}, handles: l.children}
	defer a.close()
	if err := l.calls.initAttrs(&a); err != nil {
		return fmt.Errorf("initialize_attributes: %w", err)
	}
	if err := l.calls.updateAttr(&a, jobListAttribute, a.jobs); err != nil {
		return fmt.Errorf("update_job_list: %w", err)
	}
	if err := l.calls.updateAttr(&a, jobHandleListAttribute, a.handles); err != nil {
		return fmt.Errorf("update_handle_list: %w", err)
	}
	si := jobStartup{Attributes: a.ptr}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = syscall.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = stdin, stdout, stderr
	if err := ctx.Err(); err != nil {
		return err
	}
	l.pi, err = l.calls.create(p, &si)
	if l.pi.Process != 0 {
		l.result.Creation = windowsCreated
		l.result.Cleanup = windowsCleanupUnknown
	} else if l.pi.Thread != 0 || err == nil {
		// Unexpected partial native results cannot assert that no process exists.
		l.result.Creation = windowsCreationUnknown
		l.result.Cleanup = windowsCleanupUncertain
		l.uncertain = true
	}
	if err != nil {
		return fmt.Errorf("create_process: %w", err)
	}
	if l.pi.Process == 0 || l.pi.Thread == 0 {
		l.uncertain = true
		return errors.New("create_process: missing native process or thread handle")
	}
	if err := l.calls.member(l.pi.Process, l.job, true); err != nil {
		l.uncertain = true
		return fmt.Errorf("membership: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	l.startCopies()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := l.calls.resume(l.pi); err != nil {
		return fmt.Errorf("resume: %w", err)
	}
	l.closeHandle("thread", &l.pi.Thread)
	return nil
}

func (l *windowsLauncher) child(file *os.File) (syscall.Handle, error) {
	h, err := l.calls.duplicate(syscall.Handle(file.Fd()))
	closeErr := l.calls.closePipe(file)
	l.result.ReleaseErr = errors.Join(l.result.ReleaseErr, closeErr)
	if h != 0 {
		l.children = append(l.children, h)
	}
	if err != nil {
		return 0, fmt.Errorf("duplicate_handle: %w", err)
	}
	return h, closeErr
}

func (l *windowsLauncher) input() (syscall.Handle, error) {
	if l.spec.Stdin == nil {
		f, err := os.Open(os.DevNull)
		if err != nil {
			return 0, fmt.Errorf("stdin NUL: %w", err)
		}
		return l.child(f)
	}
	r, w, err := l.calls.pipe()
	if err != nil {
		return 0, fmt.Errorf("pipe_setup stdin: %w", err)
	}
	l.parents[0] = &windowsPipe{file: w}
	return l.child(r)
}

func (l *windowsLauncher) output(index int) (syscall.Handle, error) {
	r, w, err := l.calls.pipe()
	if err != nil {
		return 0, fmt.Errorf("pipe_setup output: %w", err)
	}
	l.parents[index] = &windowsPipe{file: r}
	return l.child(w)
}

func (l *windowsLauncher) startCopies() {
	for i, pipe := range l.parents {
		if pipe == nil {
			continue
		}
		l.result.Streams[i].Required = true
		l.pending++
		l.copyWork.Add(1)
		var src io.Reader = pipe.file
		dst := l.spec.Stdout
		if i == 0 {
			src, dst = bytes.NewReader(l.spec.Stdin), pipe.file
		}
		if i == 2 {
			dst = l.spec.Stderr
		}
		if dst == nil {
			dst = io.Discard
		}
		go func(index int, p *windowsPipe, dst io.Writer, src io.Reader) {
			defer l.copyWork.Done()
			n, err := l.calls.copy([]string{"stdin", "stdout", "stderr"}[index], dst, src)
			closeErr := p.close(l.calls, false)
			l.copies <- windowsCopy{index: index, bytes: n, err: err, closeErr: closeErr, finishedAt: time.Now()}
		}(i, pipe, dst, src)
	}
}

func (l *windowsLauncher) acceptCopy(c windowsCopy) {
	s := &l.result.Streams[c.index]
	s.Done, s.Bytes, s.Err = true, c.bytes, c.err
	s.FinishedAt = c.finishedAt
	if c.index == 0 {
		// Go 1.23 suppresses only these write-to-stdin pipe errors. Keep the
		// original fact alongside its classification, including for nonzero exit.
		var e *os.PathError
		s.EarlyClose = errors.As(c.err, &e) && e.Op == "write" && e.Path == "|1" &&
			(errors.Is(e.Err, syscall.ERROR_BROKEN_PIPE) || errors.Is(e.Err, syscall.Errno(232)))
	}
	l.result.ReleaseErr = errors.Join(l.result.ReleaseErr, c.closeErr)
	l.pending--
}

func (l *windowsLauncher) streamFailed() bool {
	for _, s := range l.result.Streams {
		if s.Err != nil && !s.EarlyClose {
			return true
		}
	}
	return false
}

func (l *windowsLauncher) monitor(ctx context.Context, force bool) {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	exitAttempted := false
	startCleanup := func() {
		if !force || !l.result.CleanupStartedAt.IsZero() {
			return
		}
		l.result.CleanupStartedAt = time.Now()
		l.result.CleanupDeadline = l.result.CleanupStartedAt.Add(l.spec.Cleanup)
		if !l.result.ShellSignaled || !l.result.JobEmpty {
			l.result.TerminationRequested = true
			// Every ordinary disposal request goes through this one boundary.
			if err := l.calls.terminate(l.job); err != nil {
				l.result.TerminationErr = fmt.Errorf("terminate_job: %w", err)
				l.uncertain = true
			}
		}
	}
	cleanupExpired := func() bool {
		if !l.result.CleanupStartedAt.IsZero() && !time.Now().Before(l.result.CleanupDeadline) {
			l.result.Cleanup = windowsCleanupUncertain
			return true
		}
		return false
	}
	expireNatural := func() {
		if force || !l.result.ShellSignaled || time.Now().Before(l.result.NaturalDeadline) {
			return
		}
		// Current emptiness cannot establish that the job was empty in time.
		// A late observation remains useful for disposal, but not eligibility.
		l.result.ProcessIncomplete = l.result.JobEmptyObservedAt.IsZero() || !l.result.JobEmptyObservedAt.Before(l.result.NaturalDeadline)
		for _, stream := range l.result.Streams {
			if stream.Required && (!stream.Done || stream.FinishedAt.IsZero() || !stream.FinishedAt.Before(l.result.NaturalDeadline)) {
				l.result.OutputDrainExpired = true
			}
		}
		force = l.result.ProcessIncomplete || l.result.OutputDrainExpired
	}
	for {
		// Drain already-completed copies without coupling native monitoring to Write.
		for l.pending > 0 {
			select {
			case c := <-l.copies:
				l.acceptCopy(c)
			default:
				goto observedCopies
			}
		}
	observedCopies:
		if ctx.Err() != nil {
			l.result.ContextErr, force = ctx.Err(), true
		}
		force = force || l.streamFailed() || l.result.ReleaseErr != nil
		expireNatural()
		startCleanup()
		if cleanupExpired() {
			return
		}
		if !l.result.ShellSignaled {
			state, err := l.calls.wait(l.pi.Process, 0)
			if err != nil || (state != syscall.WAIT_OBJECT_0 && state != syscall.WAIT_TIMEOUT) {
				if l.result.WaitErr == nil {
					if err == nil {
						err = fmt.Errorf("unexpected wait state %d", state)
					}
					l.result.WaitErr = fmt.Errorf("process_wait: %w", err)
				}
				l.uncertain, force = true, true
				startCleanup()
			} else if state == syscall.WAIT_OBJECT_0 {
				l.result.ShellSignaled = true
				l.result.ShellObservedAt = time.Now()
				l.result.NaturalDeadline = l.result.ShellObservedAt.Add(l.spec.NaturalDrain)
			}
		}
		if cleanupExpired() {
			return
		}
		if l.result.ShellSignaled && !exitAttempted {
			exitAttempted = true
			l.result.ExitAfterTermination = l.result.TerminationRequested
			if err := l.calls.exit(l.pi.Process, &l.result.ExitCode); err != nil {
				l.result.ExitErr = fmt.Errorf("exit_code: %w", err)
				force = true
				startCleanup()
			} else {
				l.result.ExitKnown = true
			}
		}
		if cleanupExpired() {
			return
		}
		active, queryErr := l.calls.active(l.job)
		l.result.JobEmpty = queryErr == nil && active == 0
		if l.result.JobEmpty {
			if l.result.JobEmptyObservedAt.IsZero() {
				l.result.JobEmptyObservedAt = time.Now()
			}
		} else {
			l.result.JobEmptyObservedAt = time.Time{}
		}
		if queryErr != nil {
			if l.result.AccountingErr == nil {
				l.result.AccountingErr = fmt.Errorf("accounting_query: %w", queryErr)
			}
			l.uncertain, force = true, true
		}
		if ctx.Err() != nil {
			l.result.ContextErr, force = ctx.Err(), true
		}
		expireNatural()
		startCleanup()
		if cleanupExpired() {
			return
		}
		if l.result.ShellSignaled && l.result.JobEmpty && (force || l.pending == 0) {
			if l.uncertain {
				l.result.Cleanup = windowsCleanupUncertain
			} else {
				l.result.Cleanup = windowsCleanupConfirmed
			}
			return
		}
		select {
		case c := <-l.copies:
			l.acceptCopy(c)
		case <-ticker.C:
		}
	}
}

func (l *windowsLauncher) closeHandle(kind string, handle *syscall.Handle) {
	if *handle == 0 {
		return
	}
	if err := l.calls.closeHandle(kind, *handle); err != nil {
		l.result.ReleaseErr = errors.Join(l.result.ReleaseErr, fmt.Errorf("%s_close: %w", kind, err))
		if kind == "job" && l.result.Creation != windowsNotCreated {
			l.result.Cleanup = windowsCleanupUncertain
		}
	}
	*handle = 0
}
