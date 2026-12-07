//go:build windows && amd64

package runner

import (
	"context"
	"errors"
	"time"
)

const windowsCommandBudget = 5 * time.Second

func runCommand(ctx context.Context, spec commandSpec) commandResult {
	return runOwnedCommand(ctx, spec, runWindowsShell)
}

// The per-invocation operation seam permits native fault injection without an
// exec.Cmd fallback. Both callers use the same construction and fact adapter.
func runOwnedCommand(ctx context.Context, spec commandSpec, run func(context.Context, shellLaunchSpec) commandCompletion) commandResult {
	cmd := spec.cmd
	if cmd.Err != nil {
		return commandResult{cleanup: cleanupNoProcess, err: cmd.Err}
	}
	raw := run(ctx, shellLaunchSpec{Path: cmd.Path, Args: cmd.Args, Dir: cmd.Dir, Env: cmd.Env,
		Stdin: spec.stdin, Stdout: cmd.Stdout, Stderr: cmd.Stderr, Combined: spec.combined,
		NaturalDrain: windowsCommandBudget, Cleanup: windowsCommandBudget})
	r := commandResult{exitKnown: raw.ShellSignaled && raw.ExitKnown, exitCode: int(raw.ExitCode), err: raw.err(), incomplete: raw.ProcessIncomplete}
	switch {
	case raw.Creation == windowsNotCreated && raw.Cleanup == windowsCleanupNoProcess:
		r.cleanup = cleanupNoProcess
	case raw.Creation == windowsCreated && raw.Cleanup == windowsCleanupConfirmed && raw.ShellSignaled && raw.JobEmpty:
		r.cleanup = cleanupConfirmed
	default:
		r.cleanup = cleanupUncertain
	}
	for _, stream := range raw.Streams {
		if stream.Required && !stream.Done {
			r.err = errors.Join(r.err, errors.New("command transport did not join"))
		}
	}
	if raw.OutputDrainExpired {
		r.err = errors.Join(r.err, errors.New("output did not finish within 5s after shell exit"))
	}
	return r
}
