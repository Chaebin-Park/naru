package runner

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/receipt"
)

type cancellationLog struct {
	*os.File
	cancel  context.CancelFunc
	failure error
}

func (f *cancellationLog) Sync() error {
	f.cancel()
	return errors.Join(f.File.Sync(), f.failure)
}

func TestCancellationDuringLogFinalization(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "success"
		if fail {
			name = "failure"
		}
		t.Run(name, func(t *testing.T) {
			root, cfg := stateProject(t, "true")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			out, err := runWithLog(root, cfg, "c", Options{Context: ctx}, func(path string) (logSink, error) {
				f, e := os.Create(path) // #nosec G304 G703 -- Runner-generated log path in a temporary fixture; the callback injects finalization failure only.
				var failure error
				if fail {
					failure = errLog
				}
				return &cancellationLog{f, cancel, failure}, e
			})
			if !errors.Is(err, ErrInterrupted) {
				t.Fatalf("lost final cancellation: %v", err)
			}
			current, e := receipt.NewStateStore(root).Current("c")
			if e != nil || current == nil {
				t.Fatalf("current: %+v %v", current, e)
			}
			if fail {
				if !errors.Is(err, errLog) || current.Phase != receipt.PhaseRunning || out.Record != nil {
					t.Fatalf("fabricated durable cancellation: %+v %v", current, err)
				}
			} else if current.Execution.Result == nil || *current.Execution.Result != receipt.ResultCancelled {
				t.Fatalf("published success after cancellation: %+v", current)
			}
		})
	}
}

// The same publication boundary is exercised portably and by the native named
// barrier leaves. A failed observation must not bypass the cancellation sample.
func TestCancellationDuringAfterObservation(t *testing.T) {
	for _, kind := range []string{"check", "extractor"} {
		for _, fail := range []bool{false, true} {
			name := kind + "/success"
			if fail {
				name = kind + "/failure"
			}
			t.Run(name, func(t *testing.T) {
				root, cfg := stateProject(t, "true")
				if kind == "extractor" {
					stateWrite(t, root, "surface.json", `{"schema":1,"items":[]}`)
					surfaceConfig(t, root, "cat surface.json", "")
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				entered, release := make(chan struct{}), make(chan struct{})
				var once sync.Once
				unblock := func() { once.Do(func() { close(release) }) }
				defer unblock()
				observationFailure := errors.New("after observation failed")
				hook := func(observe func() error) error {
					close(entered)
					select {
					case <-release:
					case <-time.After(10 * time.Second):
						return errors.New("observation barrier deadline")
					}
					err := observe()
					if fail {
						err = errors.Join(err, observationFailure)
					}
					return err
				}
				done := make(chan error, 1)
				go func() {
					if kind == "check" {
						_, err := stateRun(root, cfg, Options{Context: ctx, observeAfter: hook})
						done <- err
					} else {
						_, err := extractWithOptions(root, "api", ctx, extractOptions{observeAfter: hook})
						done <- err
					}
				}()
				select {
				case <-entered:
				case <-time.After(10 * time.Second):
					t.Fatal("observation did not begin")
				}
				cancel()
				unblock()
				var err error
				select {
				case err = <-done:
				case <-time.After(10 * time.Second):
					t.Fatal("caller did not join")
				}
				if !errors.Is(err, ErrInterrupted) || (fail && !errors.Is(err, observationFailure)) {
					t.Fatalf("lost causes: %v", err)
				}
				if kind == "check" {
					r, e := receipt.NewStateStore(root).Current("c")
					if e != nil || r == nil || *r.Execution.Result != receipt.ResultCancelled {
						t.Fatalf("record: %+v %v", r, e)
					}
				} else {
					s, e := (baseline.Store{Root: root}).Current("api")
					if e != nil || s == nil || s.Phase != "failed" || s.Reason != "cancelled" || s.Snapshot != nil {
						t.Fatalf("candidate: %+v %v", s, e)
					}
				}
			})
		}
	}
}

func TestCommandTimeoutFreezesBeforeObservation(t *testing.T) {
	for _, kind := range []string{"check", "extractor"} {
		t.Run(kind, func(t *testing.T) {
			root, cfg := stateProject(t, "true")
			if kind == "extractor" {
				stateWrite(t, root, "surface.json", `{"schema":1,"items":[]}`)
				surfaceConfig(t, root, "cat surface.json", "")
			}
			data := string(observationRead(t, root, ".naru/config.yaml"))
			data = strings.ReplaceAll(strings.ReplaceAll(data, "timeout: 10s", "timeout: 500ms"), "timeout: 2s", "timeout: 500ms")
			stateWrite(t, root, ".naru/config.yaml", data)
			var commandDeadline time.Time
			run := func(ctx context.Context, spec commandSpec) commandResult {
				commandDeadline, _ = ctx.Deadline()
				return runCommand(ctx, spec)
			}
			hook := func(observe func() error) error {
				timer := time.NewTimer(time.Until(commandDeadline) + 30*time.Millisecond)
				defer timer.Stop()
				<-timer.C
				return observe()
			}
			if kind == "check" {
				out, err := stateRun(root, cfg, Options{runCommand: run, observeAfter: hook})
				if err != nil || out.Record == nil || *out.Record.Execution.Result != receipt.ResultPass {
					t.Fatalf("observation charged as command time: %+v %v", out, err)
				}
			} else {
				snapshot, err := extractWithOptions(root, "api", context.Background(), extractOptions{run: run, observeAfter: hook})
				if err != nil || snapshot == nil {
					t.Fatalf("observation charged as command time: %v", err)
				}
			}
		})
	}
}
