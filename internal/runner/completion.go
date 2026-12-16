package runner

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/Chaebin-Park/naru/internal/receipt"
)

type cleanupState uint8

const (
	cleanupUnknown cleanupState = iota
	cleanupNoProcess
	cleanupConfirmed
	cleanupUncertain
)

// commandResult is the portable policy boundary, not a replacement for native
// raw facts. Known exit and cleanup proof are independent; zero is no evidence.
type commandResult struct {
	exitKnown  bool
	exitCode   int
	err        error
	exitErr    error
	cleanup    cleanupState
	cleanupErr error
	incomplete bool
	outputWait bool
}

type commandSpec struct {
	cmd      *exec.Cmd // construction/lookup only on Windows amd64
	stdin    []byte
	combined bool
}
type commandRunner func(context.Context, commandSpec) commandResult

type completionDecision struct {
	result                     string
	exitCode                   int
	inputReason, surfaceReason string
	err                        error
}

var errProcessIncomplete = errors.New("owned processes did not finish within 5s after shell exit; make the command wait for its children and rerun")

// decideCompletion is also used at the final publication boundary. It performs
// no I/O or callbacks. Cancellation is sampled by the caller immediately before
// this decision and the authoritative state-write attempt.
func decideCompletion(r commandResult, parentErr error, outputLimit, timedOut bool) completionDecision {
	d := completionDecision{result: receipt.ResultError, exitCode: -1, surfaceReason: "extractor_failed", err: errors.Join(r.err, r.exitErr)}
	if r.exitKnown {
		d.exitCode = r.exitCode
	}
	if r.err == nil && r.exitKnown {
		d.result = receipt.ResultPass
		d.surfaceReason = ""
		if r.exitCode != 0 {
			d.result = receipt.ResultFail
			d.surfaceReason = "extractor_failed"
		}
	} else if d.err == nil {
		d.err = errors.New("command completion is not established")
	}
	if r.exitKnown && r.exitCode != 0 {
		d.err = errors.Join(d.err, fmt.Errorf("command exited %d", r.exitCode))
	}
	if r.incomplete {
		d.inputReason = "process_incomplete"
		d.surfaceReason = "process_incomplete"
		d.err = errors.Join(d.err, errProcessIncomplete)
	}
	if r.outputWait {
		d.err = errors.Join(d.err, errors.New("output drain timed out: a background process kept its output open; it was not waited for"))
	}
	if timedOut {
		d.result, d.exitCode, d.surfaceReason = receipt.ResultTimeout, -1, "timeout"
		d.err = errors.Join(d.err, context.DeadlineExceeded)
	}
	if outputLimit {
		d.result, d.surfaceReason = receipt.ResultFail, "output_limit"
		d.exitCode = -1
		if r.exitKnown {
			d.exitCode = r.exitCode
		}
		d.err = errors.Join(d.err, ErrSurfaceOutput)
	}
	if parentErr != nil {
		d.result, d.exitCode, d.surfaceReason = receipt.ResultCancelled, -1, "cancelled"
		d.err = errors.Join(d.err, ErrInterrupted, parentErr)
	}
	if r.cleanup != cleanupConfirmed && r.cleanup != cleanupNoProcess {
		d.inputReason = "owner_lost"
		d.err = errors.Join(d.err, r.cleanupErr, fmt.Errorf("process cleanup could not be confirmed; manual recovery required: %w", ErrRecovery))
	}
	return d
}

// ErrPublication distinguishes undurable finalization from a recorded failure.
// CLI interruption mapping must not claim that an unpersisted cancellation was saved.
var ErrPublication = errors.New("execution finalization failed")
