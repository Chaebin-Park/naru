package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/environment"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/surface"
)

var ErrSurfaceOutput = errors.New("extractor stdout exceeds 1 MiB")

// Extract publishes a candidate only after successful execution and matching
// before/after inputs. It never writes an approved baseline.
func Extract(root, name string, parent context.Context) (snapshot *surface.Snapshot, retErr error) {
	return extractWithOptions(root, name, parent, extractOptions{})
}

type surfaceStore interface {
	Current(string) (*baseline.State, error)
	Put(baseline.State) error
}

type extractOptions struct {
	run          commandRunner
	observeAfter func(func() error) error
	store        surfaceStore
}

func extractWithRun(root, name string, parent context.Context, run commandRunner) (*surface.Snapshot, error) {
	return extractWithOptions(root, name, parent, extractOptions{run: run})
}

func extractWithOptions(root, name string, parent context.Context, opt extractOptions) (snapshot *surface.Snapshot, retErr error) {
	if parent == nil {
		parent = context.Background()
	}
	if parent.Err() != nil {
		return nil, ErrInterrupted
	}
	lock, err := baseline.Acquire(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { retErr = errors.Join(retErr, lock.Close()) }()
	root = lock.Root
	cfg, err := config.Load(root)
	if err != nil {
		return nil, err
	}
	def, ok := cfg.Surfaces[name]
	if !ok {
		return nil, fmt.Errorf("unknown surface %q", name)
	}
	var store surfaceStore = baseline.Store{Root: root}
	if opt.store != nil {
		store = opt.store
	}
	old, err := store.Current(name)
	if err != nil {
		return nil, err
	}
	if old != nil && (old.Phase == "running" || old.Phase == "recovery") {
		return nil, ErrRecovery
	}
	state := baseline.State{Schema: 1, SurfaceID: name, Phase: "running"}
	if parent.Err() != nil {
		return nil, ErrInterrupted
	}
	if err := store.Put(state); err != nil {
		return nil, err
	}
	finish := func(reason string, cause error, recovery bool, candidate *surface.Snapshot) (*surface.Snapshot, error) {
		// This is the final decision boundary, also for failed observations.
		// Do not call user code or observe inputs before the state-write attempt.
		if parentErr := parent.Err(); parentErr != nil {
			reason = "cancelled"
			cause = errors.Join(cause, ErrInterrupted, parentErr)
		}
		state.Phase, state.Reason, state.Snapshot = "ready", "", candidate
		if reason != "" {
			state.Phase, state.Reason, state.Snapshot = "failed", reason, nil
		}
		if recovery {
			state.Phase, state.Reason, state.Snapshot = "recovery", "owner_lost", nil
		}
		writeErr := store.Put(state)
		if writeErr != nil {
			return nil, errors.Join(ErrPublication, writeErr, cause)
		}
		if reason != "" || recovery {
			return nil, errors.Join(surface.ErrExtraction, cause)
		}
		return candidate, nil
	}
	fail := func(reason string, cause error) (*surface.Snapshot, error) { return finish(reason, cause, false, nil) }
	if missing := environment.Inspect(def.Requires); missing != nil {
		return fail(missing.Reason, errors.New(missing.Message()))
	}
	if def.Workdir != "" {
		if err := config.ValidateWorkdir(root, def.Workdir); err != nil {
			return fail("workdir_invalid", err)
		}
	}
	var captured *observation.Context
	if def.Bind != nil {
		captured = observation.Capture()
	}
	before, err := observation.Surface(root, cfg, name, captured)
	if err != nil {
		return fail("input_error", err)
	}
	if before.FileCount == 0 {
		return fail("empty_inputs", ErrEmptyInputs)
	}
	request := surface.Request{Schema: surface.Schema, SurfaceID: name, ExtractorVersion: def.ExtractorVersion, InputDigest: strings.TrimPrefix(before.Hash, "sha256:")}
	stdin, err := surface.RequestBytes(request)
	if err != nil {
		return fail("request_invalid", err)
	}
	deadlineCtx, deadlineCancel := context.WithTimeout(parent, def.TimeoutDuration())
	defer deadlineCancel()
	ctx, cancel := context.WithCancel(deadlineCtx)
	defer cancel()
	stdout := limitedOutput{limit: surface.MaxOutputBytes, cancel: cancel}
	stderr := tailBuffer{}
	cmd := exec.CommandContext(ctx, "sh", "-c", def.Run) // #nosec G204 -- Explicit trusted project extractor command, same shell boundary as checks.
	cmd.Dir = filepath.Join(root, filepath.FromSlash(def.Workdir))
	if captured != nil {
		cmd.Env = append([]string(nil), captured.Env...)
	} else {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "NARU_SURFACE="+name, "NARU_ROOT="+root)
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay
	run := opt.run
	if run == nil {
		run = runCommand
	}
	completion := run(ctx, commandSpec{cmd: cmd, stdin: stdin})
	timedOut := deadlineCtx.Err() == context.DeadlineExceeded
	cancel()
	deadlineCancel()
	d := decideCompletion(completion, parent.Err(), stdout.exceeded, timedOut)
	if d.surfaceReason != "" || d.inputReason == "owner_lost" {
		return finish(d.surfaceReason, errors.Join(d.err, stderrError(stderr.String())), d.inputReason == "owner_lost", nil)
	}
	snapshot, err = surface.Build(request, stdout.Bytes(), nil)
	if err != nil {
		return fail("output_invalid", err)
	}
	reason := ""
	observe := func() error {
		afterCfg, err := config.Load(root)
		if err != nil {
			reason = "definition_unreadable"
			return err
		}
		if _, ok := afterCfg.Surfaces[name]; !ok {
			reason = "definition_changed"
			return baseline.ErrStale
		}
		after, err := observation.Surface(root, afterCfg, name, nil)
		if err != nil {
			reason = "input_error"
			return err
		}
		if before.Hash != after.Hash || before.FileCount != after.FileCount {
			reason = "input_changed"
			return baseline.ErrStale
		}
		return nil
	}
	if opt.observeAfter != nil {
		err = opt.observeAfter(observe)
	} else {
		err = observe()
	}
	if err != nil && reason == "" {
		reason = "input_error"
	}
	return finish(reason, err, false, snapshot)
}

func stderrError(text string) error {
	if text == "" {
		return nil
	}
	return fmt.Errorf("extractor stderr: %s", text)
}

type limitedOutput struct {
	buffer   bytes.Buffer
	limit    int
	exceeded bool
	cancel   context.CancelFunc
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buffer.Len() {
		b.exceeded = true
		b.cancel()
		return 0, ErrSurfaceOutput
	}
	return b.buffer.Write(p)
}

func (b *limitedOutput) Bytes() []byte { return b.buffer.Bytes() }
