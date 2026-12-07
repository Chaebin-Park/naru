//go:build windows && amd64

package runner

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"syscall"
	"testing"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/receipt"
)

type productFailStore struct{ receipt.StateStore }

func (s productFailStore) Put(receipt.Record) error { return errLauncherInjected }

type productFailSurfaceStore struct{ baseline.Store }

func (s productFailSurfaceStore) Put(state baseline.State) error {
	if state.Phase != "running" {
		return errors.Join(baseline.ErrStorage, errLauncherInjected)
	}
	return s.Store.Put(state)
}

type productOutputFault struct {
	short   bool
	once    sync.Once
	entered chan struct{}
}

func (w *productOutputFault) Write([]byte) (int, error) {
	if w.entered != nil {
		w.once.Do(func() { close(w.entered) })
	}
	if w.short {
		return 0, nil
	}
	return 0, errLauncherInjected
}

func TestWindowsOwnershipPublicationFailures(t *testing.T) {
	for _, name := range []string{"checked_output_error", "short_write", "log_write", "log_sync", "log_close", "terminal_store_failure", "surface_store_failure", "cancelled_with_log_failure", "cancelled_with_store_failure", "uncertain_with_output_error"} {
		t.Run(name, func(t *testing.T) {
			kind := "check"
			if name == "surface_store_failure" {
				kind = "extractor"
			}
			h := productNew(t, kind)
			var prior string
			var priorBytes []byte
			if kind == "check" {
				first, err := stateRun(h.root, h.cfg, Options{})
				jobRequire(t, err)
				prior = first.Record.RunID
				priorBytes = observationRead(t, h.root, ".naru/state/checks/c.json")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			want := errLauncherInjected
			switch name {
			case "checked_output_error", "short_write", "uncertain_with_output_error":
				writer := &productOutputFault{short: name == "short_write", entered: make(chan struct{})}
				h.opt.Stream = writer
				if name == "short_write" {
					want = io.ErrShortWrite
				}
				if name == "uncertain_with_output_error" {
					h.native = func(l *windowsLauncher) {
						active := l.calls.active
						injected := false
						l.calls.active = func(handle syscall.Handle) (uint32, error) {
							n, err := active(handle)
							select {
							case <-writer.entered:
								if !injected {
									injected = true
									return n, errors.Join(err, errLauncherInjected)
								}
							default:
							}
							return n, err
						}
					}
				}
			case "log_write", "log_sync", "log_close", "cancelled_with_log_failure":
				want = errLog
				h.openLog = func(path string) (logSink, error) {
					file, err := os.Create(path) // #nosec G304 G703 -- Runner-generated log path in a temporary fixture; only output/finalization failure is injected.
					if err != nil {
						return nil, err
					}
					if name == "cancelled_with_log_failure" {
						return &cancellationLog{file, cancel, errLog}, nil
					}
					failure := "footer"
					if name == "log_sync" {
						failure = "sync"
					}
					if name == "log_close" {
						failure = "close"
					}
					return &faultyLog{File: file, failure: failure}, nil
				}
			case "terminal_store_failure", "cancelled_with_store_failure":
				h.opt.store = func(root string) executionStore { return productFailStore{receipt.NewStateStore(root)} }
				if name == "cancelled_with_store_failure" {
					h.opt.observeAfter = func(observe func() error) error { err := observe(); cancel(); return err }
				}
			case "surface_store_failure":
				h.extract.store = productFailSurfaceStore{baseline.Store{Root: h.root}}
			}
			h.start(ctx)
			got := h.await()
			if !errors.Is(got.err, want) || !errors.Is(got.err, ErrPublication) {
				t.Fatalf("publication cause lost: %v", got.err)
			}
			if name == "cancelled_with_log_failure" || name == "cancelled_with_store_failure" {
				if !errors.Is(got.err, ErrInterrupted) {
					t.Fatal("cancellation lost on publication failure")
				}
			}
			if name == "uncertain_with_output_error" {
				if !errors.Is(got.err, ErrRecovery) || h.raw.Cleanup != windowsCleanupUncertain {
					t.Fatal("uncertainty lost on output failure")
				}
			}
			if !h.raw.ShellSignaled || !h.raw.JobEmpty {
				t.Fatalf("native cleanup evidence absent: %+v", h.raw)
			}
			if kind == "check" {
				current := h.record()
				if got.out.Record != nil || current.Phase != receipt.PhaseRunning || current.RunID == prior {
					t.Fatalf("fabricated terminal result: %+v", current)
				}
				archivedBytes := observationRead(t, h.root, ".naru/state/history/c/"+prior+".json")
				if !bytes.Equal(priorBytes, archivedBytes) {
					t.Fatal("previous history bytes changed")
				}
				archived, err := receipt.DecodeRecord(archivedBytes, "c")
				jobRequire(t, err)
				if *archived.Execution.Result != receipt.ResultPass {
					t.Fatal("previous history damaged")
				}
				if _, err := stateRun(h.root, h.cfg, Options{}); !errors.Is(err, ErrRecovery) {
					t.Fatalf("failed finalization permitted retry: %v", err)
				}
			} else {
				s := h.candidate()
				if got.snapshot != nil || s.Phase != "running" || s.Snapshot != nil {
					t.Fatalf("failed surface publication restored ready: %+v", s)
				}
				if _, err := Extract(h.root, "api", context.Background()); !errors.Is(err, ErrRecovery) {
					t.Fatalf("candidate retry: %v", err)
				}
			}
		})
	}
}
