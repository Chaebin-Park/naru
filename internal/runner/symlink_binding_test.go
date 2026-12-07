package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/receipt"
)

const symlinkBinding = `{version: 1, symlinks: in-root-files}`

func symlinkProject(t *testing.T, command string) (string, *config.Config) {
	t.Helper()
	root, _ := stateProject(t, command)
	stateWrite(t, root, "target.txt", "original")
	symlinkInput(t, root, "target.txt")
	return root, contextConfig(t, root, command, symlinkBinding)
}

func symlinkInput(t *testing.T, root, target string) {
	t.Helper()
	name := filepath.Join(root, "in.txt")
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		t.Fatalf("real file symlink required: %v", err)
	}
}

func symlinkDenied(t *testing.T, root string) {
	t.Helper()
	stateWrite(t, root, ".naru/private.txt", "not an eligible dependency")
	symlinkInput(t, root, ".naru/private.txt")
}

func symlinkNoLaunch(t *testing.T) commandRunner {
	t.Helper()
	return func(context.Context, commandSpec) commandResult {
		t.Fatal("rejected observation launched a command")
		return commandResult{}
	}
}

func assertSymlinkDenial(t *testing.T, root string) *receipt.Record {
	t.Helper()
	r, err := receipt.NewStateStore(root).Current("c")
	if err != nil || r == nil {
		t.Fatalf("denial missing: %+v %v", r, err)
	}
	if err := r.Validate("c"); err != nil {
		t.Fatal(err)
	}
	if r.Inputs.Policy != receipt.SymlinkFilesPolicy || r.Execution.Result == nil || *r.Execution.Result != receipt.ResultNotRun || r.Execution.Unavailable != nil || r.Execution.ExitCode != nil || r.Execution.DurationMS == nil || *r.Execution.DurationMS != 0 || r.Inputs.Before != (receipt.InputDigest{}) || r.Inputs.After != nil || r.Inputs.Validity != receipt.InputsUnobserved || r.Inputs.Reason == nil || *r.Inputs.Reason != "binding_target_rejected" {
		t.Fatalf("invalid symlink denial: %+v", r)
	}
	return r
}

func TestSymlinkBindingLifecycle(t *testing.T) {
	t.Run("check_before_denied", func(t *testing.T) {
		root, cfg := symlinkProject(t, "printf ran >> invoked")
		first, err := stateRun(root, cfg, Options{})
		if err != nil || first.Record == nil || first.Record.Inputs.Validity != receipt.InputsMatched {
			t.Fatalf("initial execution: %+v %v", first, err)
		}
		symlinkDenied(t, root)
		if _, err := stateRun(root, cfg, Options{runCommand: symlinkNoLaunch(t)}); err != nil {
			t.Fatal(err)
		}
		if assertSymlinkDenial(t, root).RunID == first.Record.RunID || string(observationRead(t, root, "invoked")) != "ran" {
			t.Fatal("denial failed to replace old authority or launched")
		}
	})
	t.Run("surface_before_denied", func(t *testing.T) {
		root, _ := symlinkProject(t, "true")
		stateWrite(t, root, "surface.json", `{"schema":1,"items":[]}`)
		surfaceConfig(t, root, "printf ran >> invoked; cat surface.json", "    bind: "+symlinkBinding+"\n")
		if _, err := Extract(root, "api", context.Background()); err != nil {
			t.Fatal(err)
		}
		symlinkDenied(t, root)
		if candidate, err := extractWithRun(root, "api", context.Background(), symlinkNoLaunch(t)); candidate != nil || err == nil {
			t.Fatal("rejected target produced a candidate")
		}
		current, err := (baseline.Store{Root: root}).Current("api")
		if err != nil || current == nil || current.Phase != "failed" || current.Snapshot != nil || string(observationRead(t, root, "invoked")) != "ran" {
			t.Fatalf("failed extractor state: %+v %v", current, err)
		}
	})
	for _, caller := range []string{"check", "surface"} {
		t.Run(caller+"_after_changed", func(t *testing.T) {
			for _, mutation := range []string{"content", "rejected"} {
				t.Run(mutation, func(t *testing.T) {
					root, cfg := symlinkProject(t, "printf ran >> invoked")
					mutate := func(ctx context.Context, spec commandSpec) commandResult {
						result := runCommand(ctx, spec)
						if mutation == "content" {
							stateWrite(t, root, "target.txt", "changed")
						} else {
							symlinkDenied(t, root)
						}
						return result
					}
					if caller == "check" {
						out, err := stateRun(root, cfg, Options{runCommand: mutate})
						if err != nil || out.Record == nil || out.Record.Validate("c") != nil || out.Record.Inputs.Policy != receipt.SymlinkFilesPolicy || *out.Record.Execution.Result != receipt.ResultPass {
							t.Fatalf("real check: %+v %v", out, err)
						}
						i := out.Record.Inputs
						if mutation == "content" && (i.Validity != receipt.InputsChanged || i.After == nil || i.Reason == nil || *i.Reason != "inputs_changed") {
							t.Fatalf("target content change accepted: %+v", i)
						}
						if mutation == "rejected" && (i.Validity != receipt.InputsUnreadable || i.After != nil || i.Reason == nil || *i.Reason != "binding_target_rejected") {
							t.Fatalf("after rejection accepted: %+v", i)
						}
					} else {
						stateWrite(t, root, "surface.json", `{"schema":1,"items":[]}`)
						surfaceConfig(t, root, "printf ran >> invoked; cat surface.json", "    bind: "+symlinkBinding+"\n")
						if candidate, err := extractWithRun(root, "api", context.Background(), mutate); candidate != nil || err == nil {
							t.Fatal("changed dependency published snapshot")
						}
						current, err := (baseline.Store{Root: root}).Current("api")
						if err != nil || current == nil || current.Phase != "failed" || current.Snapshot != nil {
							t.Fatalf("failed state: %+v %v", current, err)
						}
					}
					if string(observationRead(t, root, "invoked")) != "ran" {
						t.Fatal("real caller did not execute exactly once")
					}
				})
			}
		})
	}
	t.Run("denial_store_failure", func(t *testing.T) {
		root, cfg := symlinkProject(t, "printf ran >> invoked")
		if _, err := stateRun(root, cfg, Options{}); err != nil {
			t.Fatal(err)
		}
		old := observationRead(t, root, ".naru/state/checks/c.json")
		stateWrite(t, root, ".naru/state/history", "block archive directory")
		symlinkDenied(t, root)
		if _, err := stateRun(root, cfg, Options{runCommand: symlinkNoLaunch(t)}); err == nil {
			t.Fatal("failed denial publication was accepted")
		}
		if !bytes.Equal(old, observationRead(t, root, ".naru/state/checks/c.json")) || string(observationRead(t, root, "invoked")) != "ran" {
			t.Fatal("failed publication changed current state or launched")
		}
	})
	t.Run("denial_before_log", func(t *testing.T) {
		for _, failure := range []string{"open", "header", "sync", "close"} {
			t.Run(failure, func(t *testing.T) {
				root, cfg := symlinkProject(t, "true")
				symlinkDenied(t, root)
				opened := false
				_, err := runWithLog(root, cfg, "c", Options{runCommand: symlinkNoLaunch(t)}, func(path string) (logSink, error) {
					opened = true
					assertSymlinkDenial(t, root)
					if failure == "open" {
						return nil, errLog
					}
					f, err := os.Create(path) // #nosec G304 G703 -- Runner-generated log path within this test-owned project.
					if err != nil {
						return nil, err
					}
					return &faultyLog{File: f, failure: failure}, nil
				})
				if !opened || err == nil {
					t.Fatal("log failure did not execute or disappeared")
				}
				assertSymlinkDenial(t, root)
			})
		}
	})
	t.Run("starting_policy", func(t *testing.T) {
		for _, before := range []string{"", contextBinding, symlinkBinding} {
			t.Run(before, func(t *testing.T) {
				t.Setenv("BUILD_MODE", "dev")
				root, _ := symlinkProject(t, "true")
				cfg := contextConfig(t, root, "true", before)
				policy := receipt.PolicyFor(cfg.Checks["c"])
				out, err := stateRun(root, cfg, Options{runCommand: func(ctx context.Context, spec commandSpec) commandResult {
					result := runCommand(ctx, spec)
					contextConfig(t, root, "true", symlinkBinding)
					symlinkDenied(t, root)
					return result
				}})
				want := "definition_unreadable"
				if policy == receipt.SymlinkFilesPolicy {
					want = "binding_target_rejected"
				}
				if err != nil || out.Record == nil || out.Record.Validate("c") != nil || out.Record.Inputs.Policy != policy || out.Record.Inputs.After != nil || out.Record.Inputs.Reason == nil || *out.Record.Inputs.Reason != want {
					t.Fatalf("starting policy lost: %+v %v", out, err)
				}
			})
		}
	})
	t.Run("owner_lost", func(t *testing.T) {
		for _, phase := range []string{"running", "owner_lost"} {
			t.Run(phase, func(t *testing.T) {
				root, cfg := symlinkProject(t, "true")
				out, err := stateRun(root, cfg, Options{})
				if err != nil {
					t.Fatal(err)
				}
				r := *out.Record
				if phase == "running" {
					r.Phase, r.FinishedAt = receipt.PhaseRunning, nil
					r.Execution.Result, r.Execution.ExitCode, r.Execution.DurationMS = nil, nil, nil
					r.Inputs.After, r.Inputs.Reason, r.Inputs.Validity = nil, nil, receipt.InputsPending
				} else {
					setUnreadable(&r.Inputs, "owner_lost")
				}
				if err := receipt.NewStateStore(root).Put(r); err != nil {
					t.Fatal(err)
				}
				old := observationRead(t, root, ".naru/state/checks/c.json")
				symlinkDenied(t, root)
				if _, err := stateRun(root, cfg, Options{runCommand: symlinkNoLaunch(t)}); !errors.Is(err, ErrRecovery) {
					t.Fatalf("recovery precedence: %v", err)
				}
				if !bytes.Equal(old, observationRead(t, root, ".naru/state/checks/c.json")) {
					t.Fatal("binding denial replaced recovery authority")
				}
			})
		}
	})
}
