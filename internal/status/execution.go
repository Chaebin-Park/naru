package status

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/environment"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/runlock"
)

const (
	NotRun       State = "not-run"
	Running      State = "running"
	Interrupted  State = "interrupted"
	Cancelled    State = "cancelled"
	Invalid      State = "invalid"
	Incompatible State = "incompatible"
	InputChanged State = "input-changed"
	InputError   State = "input-error"
)

// UnverifiedState is independent of whether a selected mode's checks pass.
type UnverifiedState struct {
	Present bool    `json:"present"`
	Reason  *string `json:"reason"`
}

func unverifiedState(root string) UnverifiedState {
	path := filepath.Join(root, ".naru/state/unverified.json")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return UnverifiedState{}
	}
	reason := "not_verified"
	data, err := os.ReadFile(path) // #nosec G304 -- Fixed marker under the selected local project root.
	var marker struct {
		Reason string `json:"reason"`
	}
	if err != nil {
		reason = "marker_unreadable"
	} else if json.Unmarshal(data, &marker) != nil || marker.Reason == "" {
		reason = "invalid_marker"
	}
	return UnverifiedState{Present: true, Reason: &reason}
}

// EvaluateState holds each check's lock while reading its state and inputs.
// Busy checks are never inferred to pass from an older record.
func EvaluateState(root string, cfg *config.Config, mode string) (Report, error) {
	return EvaluateAt(root, cfg, mode, time.Now().UTC())
}

// EvaluateAt evaluates current files and evidence at one instant for the entire
// report. It does not reconstruct historical files or evidence.
func EvaluateAt(root string, cfg *config.Config, mode string, now time.Time) (Report, error) {
	names, err := cfg.ModeChecks(mode)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Schema: 2, Mode: mode, Satisfied: true, Unverified: unverifiedState(root)}
	for _, name := range names {
		row, err := evaluateCheck(root, cfg, name, now)
		if err != nil {
			return Report{}, fmt.Errorf("check %q: %w", name, err)
		}
		if row.State != Pass {
			rep.Satisfied = false
		}
		rep.Checks = append(rep.Checks, row)
	}
	if err := evaluateSurfaces(root, cfg, &rep); err != nil {
		return Report{}, err
	}
	if err := evaluatePolicy(root, cfg, &rep); err != nil {
		return Report{}, err
	}
	return rep, nil
}
func evaluateCheck(root string, cfg *config.Config, name string, now time.Time) (row CheckStatus, retErr error) {
	row.Check = name
	set := func(state State, reason, message string) (CheckStatus, error) {
		row.State = state
		row.Reason = reason
		row.Message = message
		return row, nil
	}
	lock, err := runlock.Acquire(root, name)
	if errors.Is(err, runlock.ErrBusy) {
		return set(Running, "execution_active", "check is already running")
	}
	if err != nil {
		return row, err
	}
	defer func() { retErr = errors.Join(retErr, lock.Close()) }()
	root = lock.Root
	e, err := receipt.NewStateStore(root).Read(name)
	if errors.Is(err, receipt.ErrUnsupported) {
		return set(Incompatible, "unsupported_contract", "receipt schema or policy is unsupported")
	}
	if errors.Is(err, receipt.ErrInvalid) {
		return set(Invalid, "invalid_receipt", "receipt is corrupt or inconsistent; preserve it before recovery")
	}
	if err != nil {
		return row, err
	}
	row.Record = e.Record
	row.Receipt = e.Legacy
	if e.Relay != nil {
		return evaluateRelay(root, cfg, name, *e.Relay, now)
	}
	if r := e.Record; r != nil {
		row.RunID = &r.RunID
		row.Provenance = &r.Provenance
		if r.Phase == receipt.PhaseRunning {
			return set(Interrupted, "owner_lost", "execution owner exited without a terminal record; manual recovery required")
		}
		if r.Inputs.Reason != nil && *r.Inputs.Reason == "owner_lost" {
			return set(InputError, "owner_lost", "execution cleanup was not confirmed; inspect surviving processes before manual recovery")
		}
		if r.Inputs.Policy != receipt.PolicyFor(cfg.Checks[name]) {
			return set(Incompatible, "policy_mismatch", "receipt input policy does not match the current binding; rerun the check")
		}
	}
	ch := cfg.Checks[name]
	if r := e.Record; r != nil && r.Execution.Result != nil && *r.Execution.Result == receipt.ResultNotRun {
		if r.Execution.Unavailable != nil {
			return set(NotRun, r.Execution.Unavailable.Reason, r.Execution.Unavailable.Message())
		}
		if r.Inputs.Policy == receipt.SymlinkFilesPolicy || r.Inputs.Policy == receipt.ToolFilesPolicy {
			return set(NotRun, *r.Inputs.Reason, "declared dependency was rejected; correct inputs and rerun the check")
		}
		return set(NotRun, *r.Inputs.Reason, "declared public context was rejected; correct context and rerun the check")
	}
	if unavailable := environment.Inspect(ch.Requires); unavailable != nil {
		return set(NotRun, unavailable.Reason, unavailable.Message())
	}
	d, err := observation.Check(root, cfg, name, observation.Local, nil)
	if err != nil {
		if reason := observation.ContextReason(err); reason != "" {
			return set(InputError, reason, err.Error())
		}
		return row, err
	}
	row.CurrentHash = d.Hash
	if d.FileCount == 0 {
		return set(Empty, "empty_inputs", "inputs match no files")
	}
	if e.Record == nil && e.Legacy == nil {
		return set(Missing, "not_run", "never run")
	}
	if r := e.Legacy; r != nil {
		row.Provenance = &receipt.Provenance{Kind: r.Evidence}
		if r.InputsHash != d.Hash {
			return set(Stale, "inputs_changed", "inputs or check definition changed since the last run")
		}
		if r.Result != receipt.ResultPass {
			return set(Fail, "command_failed", fmt.Sprintf("%s (exit %d)", r.Result, r.ExitCode))
		}
		return set(Incompatible, "policy_mismatch", "legacy receipt has no after-input evidence; rerun the check")
	}
	r := e.Record
	switch r.Inputs.Validity {
	case receipt.InputsChanged:
		return set(InputChanged, *r.Inputs.Reason, "inputs changed while the check ran; rerun the check")
	case receipt.InputsUnreadable:
		if *r.Inputs.Reason == "process_incomplete" {
			return set(InputError, "process_incomplete", "owned processes did not finish within 5s after shell exit; make the command wait for its children and rerun")
		}
		return set(InputError, *r.Inputs.Reason, "execution inputs could not be verified")
	}
	if r.Inputs.After.Hash != d.Hash || r.Inputs.After.FileCount != d.FileCount {
		return set(Stale, "inputs_changed", "inputs or check definition changed since the last run")
	}
	switch *r.Execution.Result {
	case receipt.ResultPass:
		return set(Pass, "verified", "check passed and before/after/current inputs match")
	case receipt.ResultCancelled:
		return set(Cancelled, "cancelled", "check was cancelled; rerun the check")
	case receipt.ResultInterrupted:
		return set(Interrupted, "owner_lost", "execution was interrupted; inspect surviving processes")
	default:
		code := "unknown"
		if r.Execution.ExitCode != nil {
			code = fmt.Sprint(*r.Execution.ExitCode)
		}
		return set(Fail, "command_failed", fmt.Sprintf("%s (exit %s) running `%s`, log %s", *r.Execution.Result, code, r.Execution.Command, r.Execution.LogPath))
	}
}
