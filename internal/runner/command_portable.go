//go:build !windows || !amd64

package runner

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
)

func runCommand(ctx context.Context, spec commandSpec) commandResult {
	return runPortableCommand(ctx, spec, (*exec.Cmd).Run)
}

func runPortableCommand(ctx context.Context, spec commandSpec, run func(*exec.Cmd) error) commandResult {
	cmd := spec.cmd
	setProcessGroup(cmd)
	err := run(cmd)
	r := commandResult{cleanup: cleanupNoProcess, err: err, outputWait: errors.Is(err, exec.ErrWaitDelay)}
	if cmd.Process != nil {
		r.cleanup = cleanupConfirmed
	}
	if cmd.ProcessState != nil {
		r.exitKnown = true
		r.exitCode = cmd.ProcessState.ExitCode()
	}
	var exit *exec.ExitError
	// Preserve the portable exit/WaitDelay behavior; unresolved ownership remains
	// an independent qualifier, including on unsupported Windows architectures.
	if errors.As(err, &exit) || errors.Is(err, exec.ErrWaitDelay) {
		r.err, r.exitErr = nil, err
	}
	r.cleanupErr = processGroupError(cmd)
	if r.cleanupErr != nil || r.outputWait || (runtime.GOOS == "windows" && ctx.Err() != nil) {
		r.cleanup = cleanupUncertain
	}
	return r
}
