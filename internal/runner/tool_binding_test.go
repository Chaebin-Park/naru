package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/receipt"
)

const toolRunnerBinding = `{version: 1, tools: [{path: tools/checker}]}`
const toolRunnerCombined = `{version: 1, symlinks: in-root-files, tools: [{path: tools/checker}]}`

func toolRunnerConfig(t *testing.T, root, caller, binding string) *config.Config {
	t.Helper()
	if caller == "check" {
		return contextConfig(t, root, "printf ran >> invoked", binding)
	}
	extra := ""
	if binding != "" {
		extra = "    bind: " + binding + "\n"
	}
	surfaceConfig(t, root, "printf ran >> invoked; cat surface.json", extra)
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func toolRunnerProject(t *testing.T, caller, binding string) (string, *config.Config) {
	t.Helper()
	root, _ := stateProject(t, "true")
	if err := os.Mkdir(filepath.Join(root, "tools"), 0o700); err != nil {
		t.Fatal(err)
	}
	stateWrite(t, root, "tools/checker", "tool\n")
	stateWrite(t, root, "tools/helper", "helper\n")
	stateWrite(t, root, "surface.json", `{"schema":1,"items":[]}`)
	return root, toolRunnerConfig(t, root, caller, binding)
}

func toolRunnerRemove(t *testing.T, root string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
		t.Fatal(err)
	}
}

func toolRunnerDenial(t *testing.T, root string) *receipt.Record {
	t.Helper()
	r, err := receipt.NewStateStore(root).Current("c")
	if err != nil || r == nil {
		t.Fatalf("missing durable denial: %+v %v", r, err)
	}
	if err := r.Validate("c"); err != nil {
		t.Fatal(err)
	}
	if r.Inputs.Policy != receipt.ToolFilesPolicy || r.Execution.Result == nil || *r.Execution.Result != receipt.ResultNotRun || r.Execution.Unavailable != nil || r.Execution.ExitCode != nil || r.Execution.DurationMS == nil || *r.Execution.DurationMS != 0 || r.Inputs.Before != (receipt.InputDigest{}) || r.Inputs.After != nil || r.Inputs.Validity != receipt.InputsUnobserved || r.Inputs.Reason == nil || *r.Inputs.Reason != "binding_target_rejected" {
		t.Fatalf("invalid tool denial: %+v", r)
	}
	return r
}

func toolRunnerSurfaceState(t *testing.T, root, phase, reason string) *baseline.State {
	t.Helper()
	s, err := (baseline.Store{Root: root}).Current("api")
	if err != nil || s == nil || s.Phase != phase || s.Reason != reason || phase != "ready" && s.Snapshot != nil {
		t.Fatalf("surface state: %+v %v; want %s/%s", s, err, phase, reason)
	}
	return s
}

func TestToolArtifactBindingLifecycle(t *testing.T) {
	for _, caller := range []string{"check", "surface"} {
		t.Run(caller+"_before_denied", func(t *testing.T) {
			for _, binding := range []string{toolRunnerBinding, toolRunnerCombined} {
				t.Run(binding, func(t *testing.T) {
					root, cfg := toolRunnerProject(t, caller, binding)
					if caller == "check" {
						first, err := stateRun(root, cfg, Options{})
						if err != nil || first.Record == nil || first.Record.Inputs.Validity != receipt.InputsMatched || first.Record.Inputs.Before.FileCount != 1 {
							t.Fatalf("initial check: %+v %v", first, err)
						}
						toolRunnerRemove(t, root)
						if _, err := stateRun(root, cfg, Options{runCommand: symlinkNoLaunch(t)}); err != nil {
							t.Fatal(err)
						}
						if toolRunnerDenial(t, root).RunID == first.Record.RunID {
							t.Fatal("old authority survived denial")
						}
					} else {
						if s, err := Extract(root, "api", context.Background()); err != nil || s == nil {
							t.Fatalf("initial extractor: %+v %v", s, err)
						}
						toolRunnerRemove(t, root)
						if s, err := extractWithRun(root, "api", context.Background(), symlinkNoLaunch(t)); s != nil || err == nil {
							t.Fatal("denied extractor returned a candidate")
						}
						toolRunnerSurfaceState(t, root, "failed", "input_error")
					}
					if string(observationRead(t, root, "invoked")) != "ran" {
						t.Fatal("denial launched a command")
					}
				})
			}
		})
		t.Run(caller+"_after_changed", func(t *testing.T) {
			mutations := []string{"content", "same_bytes", "selected_target"}
			if runtime.GOOS != "windows" {
				mutations = append(mutations, "execute_bit")
			}
			for _, binding := range []string{toolRunnerBinding, toolRunnerCombined} {
				for _, mutation := range mutations {
					t.Run(binding+"/"+mutation, func(t *testing.T) {
						root, cfg := toolRunnerProject(t, caller, binding)
						if mutation == "selected_target" {
							stateWrite(t, root, "target.txt", "original")
							symlinkInput(t, root, "target.txt")
						}
						changed := mutation != "same_bytes" && (mutation != "selected_target" || binding == toolRunnerCombined)
						mutate := func(ctx context.Context, spec commandSpec) commandResult {
							result := runCommand(ctx, spec)
							if result.err != nil {
								t.Fatalf("real command failed before mutation: %v", result.err)
							}
							switch mutation {
							case "content":
								stateWrite(t, root, "tools/checker", "changed\n")
							case "same_bytes":
								stateWrite(t, root, "tools/checker", "tool\n")
							case "selected_target":
								stateWrite(t, root, "target.txt", "changed\n")
							case "execute_bit":
								if err := os.Chmod(filepath.Join(root, "tools/checker"), 0o700); err != nil {
									t.Fatal(err)
								} // #nosec G302 -- Fixture intentionally changes executable-bit metadata.
							}
							return result
						}
						if caller == "check" {
							out, err := stateRun(root, cfg, Options{runCommand: mutate})
							if err != nil || out.Record == nil || out.Record.Validate("c") != nil || *out.Record.Execution.Result != receipt.ResultPass || out.Record.Inputs.Policy != receipt.ToolFilesPolicy {
								t.Fatalf("check: %+v %v", out, err)
							}
							i := out.Record.Inputs
							if i.Before.FileCount != 1 || i.After == nil || i.After.FileCount != 1 {
								t.Fatalf("tool inflated selected count: %+v", i)
							}
							if changed {
								if i.Validity != receipt.InputsChanged || i.Reason == nil || *i.Reason != "inputs_changed" {
									t.Fatalf("mutation accepted: %+v", i)
								}
							} else if i.Validity != receipt.InputsMatched {
								t.Fatalf("unchanged inputs rejected: %+v", i)
							}
						} else {
							s, err := extractWithRun(root, "api", context.Background(), mutate)
							if changed {
								if s != nil || err == nil {
									t.Fatal("mutation published candidate")
								}
								toolRunnerSurfaceState(t, root, "failed", "input_changed")
							} else if s == nil || err != nil {
								t.Fatalf("unchanged extractor: %+v %v", s, err)
							}
						}
						if string(observationRead(t, root, "invoked")) != "ran" {
							t.Fatal("real caller did not execute exactly once")
						}
					})
				}
			}
		})
		t.Run(caller+"_after_unreadable", func(t *testing.T) {
			for _, binding := range []string{toolRunnerBinding, toolRunnerCombined} {
				for _, mutation := range []string{"missing", "directory", "oversized", "excluded"} {
					t.Run(binding+"/"+mutation, func(t *testing.T) {
						root, cfg := toolRunnerProject(t, caller, binding)
						mutate := func(ctx context.Context, spec commandSpec) commandResult {
							result := runCommand(ctx, spec)
							if result.err != nil {
								t.Fatalf("real command failed before mutation: %v", result.err)
							}
							switch mutation {
							case "missing":
								toolRunnerRemove(t, root)
							case "directory":
								toolRunnerRemove(t, root)
								if err := os.Mkdir(filepath.Join(root, "tools/checker"), 0o700); err != nil {
									t.Fatal(err)
								}
							case "oversized":
								if err := os.Truncate(filepath.Join(root, "tools/checker"), (256<<20)+1); err != nil {
									t.Fatal(err)
								}
							case "excluded":
								stateWrite(t, root, ".naru/config.yaml", string(observationRead(t, root, ".naru/config.yaml"))+"exclude: [tools/**]\n")
							}
							return result
						}
						if caller == "check" {
							out, err := stateRun(root, cfg, Options{runCommand: mutate})
							want := "binding_target_rejected"
							if mutation == "oversized" {
								want = "binding_limit_exceeded"
							}
							if err != nil || out.Record == nil || out.Record.Validate("c") != nil || out.Record.Inputs.Policy != receipt.ToolFilesPolicy || *out.Record.Execution.Result != receipt.ResultPass || out.Record.Inputs.After != nil || out.Record.Inputs.Validity != receipt.InputsUnreadable || out.Record.Inputs.Reason == nil || *out.Record.Inputs.Reason != want {
								t.Fatalf("after rejection: %+v %v", out, err)
							}
						} else {
							if s, err := extractWithRun(root, "api", context.Background(), mutate); s != nil || err == nil {
								t.Fatal("unreadable extractor published candidate")
							}
							toolRunnerSurfaceState(t, root, "failed", "input_error")
						}
						if string(observationRead(t, root, "invoked")) != "ran" {
							t.Fatal("command did not reach after-observation")
						}
					})
				}
			}
		})
	}
	t.Run("denial_store_failure", func(t *testing.T) {
		t.Run("check", func(t *testing.T) {
			root, cfg := toolRunnerProject(t, "check", toolRunnerBinding)
			if _, err := stateRun(root, cfg, Options{}); err != nil {
				t.Fatal(err)
			}
			before := observationRead(t, root, ".naru/state/checks/c.json")
			stateWrite(t, root, ".naru/state/history", "block archive directory")
			toolRunnerRemove(t, root)
			_, err := runWithLog(root, cfg, "c", Options{runCommand: symlinkNoLaunch(t)}, func(string) (logSink, error) { t.Fatal("log opened before failed denial storage"); return nil, errLog })
			if err == nil {
				t.Fatal("denial storage failure accepted")
			}
			if !bytes.Equal(before, observationRead(t, root, ".naru/state/checks/c.json")) || string(observationRead(t, root, "invoked")) != "ran" {
				t.Fatal("failed denial changed authority or launched")
			}
		})
		t.Run("surface", func(t *testing.T) {
			root, _ := toolRunnerProject(t, "surface", toolRunnerBinding)
			if _, err := Extract(root, "api", context.Background()); err != nil {
				t.Fatal(err)
			}
			toolRunnerRemove(t, root)
			store := &toolFailSurfaceStore{Store: baseline.Store{Root: root}, phase: "failed"}
			if s, err := extractWithOptions(root, "api", context.Background(), extractOptions{run: symlinkNoLaunch(t), store: store}); s != nil || !errors.Is(err, ErrPublication) || !store.reached {
				t.Fatalf("failed denial publication: %+v %v", s, err)
			}
			toolRunnerSurfaceState(t, root, "running", "")
			if string(observationRead(t, root, "invoked")) != "ran" {
				t.Fatal("failed denial launched extractor")
			}
		})
	})
	t.Run("denial_before_log", func(t *testing.T) {
		for _, failure := range []string{"open", "header", "denial_write", "sync", "close"} {
			t.Run(failure, func(t *testing.T) {
				root, cfg := toolRunnerProject(t, "check", toolRunnerBinding)
				toolRunnerRemove(t, root)
				opened := false
				_, err := runWithLog(root, cfg, "c", Options{runCommand: symlinkNoLaunch(t)}, func(path string) (logSink, error) {
					opened = true
					toolRunnerDenial(t, root)
					if failure == "open" {
						return nil, errLog
					}
					f, err := os.Create(path) // #nosec G304 G703 -- Runner-generated path under this test-owned project.
					if err != nil {
						return nil, err
					}
					return &toolDenialLog{faultyLog: &faultyLog{File: f, failure: failure}}, nil
				})
				if !opened || !errors.Is(err, errLog) {
					t.Fatalf("log fault missed: %v", err)
				}
				toolRunnerDenial(t, root)
			})
		}
	})
	t.Run("empty_selection", func(t *testing.T) {
		for _, caller := range []string{"check", "surface"} {
			t.Run(caller, func(t *testing.T) {
				root, cfg := toolRunnerProject(t, caller, toolRunnerBinding)
				text := string(observationRead(t, root, ".naru/config.yaml"))
				text = strings.ReplaceAll(strings.ReplaceAll(text, "[in.txt, surface.json]", "[absent-input]"), "[in.txt]", "[absent-input]")
				stateWrite(t, root, ".naru/config.yaml", text)
				var err error
				if caller == "check" {
					_, err = stateRun(root, cfg, Options{runCommand: symlinkNoLaunch(t)})
				} else {
					_, err = extractWithRun(root, "api", context.Background(), symlinkNoLaunch(t))
					toolRunnerSurfaceState(t, root, "failed", "empty_inputs")
				}
				if !errors.Is(err, ErrEmptyInputs) {
					t.Fatalf("tool rescued empty selection: %v", err)
				}
				if caller == "check" {
					r, err := receipt.NewStateStore(root).Current("c")
					if err != nil || r != nil {
						t.Fatalf("empty inputs fabricated receipt: %+v %v", r, err)
					}
				}
			})
		}
	})
}

type toolDenialLog struct{ *faultyLog }

func (f *toolDenialLog) Write(p []byte) (int, error) {
	if f.failure == "denial_write" && strings.Contains(string(p), "naru: not-run:") {
		return 0, errLog
	}
	return f.faultyLog.Write(p)
}

// Inject only the final surface publication; the real store retains its running authority.
type toolFailSurfaceStore struct {
	baseline.Store
	phase   string
	reached bool
}

func (s *toolFailSurfaceStore) Put(state baseline.State) error {
	if state.Phase == s.phase {
		s.reached = true
		return errLog
	}
	return s.Store.Put(state)
}

func TestToolArtifactBindingTransitions(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		changed             bool
	}{
		{"tools_added", "", toolRunnerBinding, true},
		{"tools_removed", toolRunnerBinding, "", true},
		{"tools_reordered", `{version: 1, tools: [{path: tools/helper}, {path: tools/checker}]}`, `{version: 1, tools: [{path: tools/checker}, {path: tools/helper}]}`, false},
		{"combined_changed", toolRunnerBinding, `{version: 1, symlinks: in-root-files, tools: [{path: tools/helper}, {path: tools/checker}], platform: [os, arch], env: [{name: BUILD_MODE, mode: public-value, values: [dev, prod], allow_absent: false}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, caller := range []string{"check", "surface"} {
				t.Run(caller, func(t *testing.T) {
					t.Setenv("BUILD_MODE", "dev")
					root, cfg := toolRunnerProject(t, caller, tc.before)
					startPolicy := receipt.PolicyFor(cfg.Checks["c"])
					definition := cfg.Fingerprint("c")
					if caller == "surface" {
						definition = cfg.SurfaceFingerprint("api")
					}
					reached := false
					mutate := func(ctx context.Context, spec commandSpec) commandResult {
						result := runCommand(ctx, spec)
						if result.err != nil {
							t.Fatalf("real command failed before transition: %v", result.err)
						}
						reached = true
						after := toolRunnerConfig(t, root, caller, tc.after)
						next := after.Fingerprint("c")
						if caller == "surface" {
							next = after.SurfaceFingerprint("api")
						}
						if (next != definition) != tc.changed {
							t.Fatal("transition fixture changed unrelated definition inputs")
						}
						return result
					}
					if caller == "check" {
						out, err := stateRun(root, cfg, Options{runCommand: mutate})
						if err != nil || out.Record == nil || out.Record.Validate("c") != nil || out.Record.Inputs.Policy != startPolicy || *out.Record.Execution.Result != receipt.ResultPass {
							t.Fatalf("starting policy/result: %+v %v", out, err)
						}
						i := out.Record.Inputs
						if tc.changed {
							if i.Validity != receipt.InputsChanged || i.After == nil || i.Reason == nil || *i.Reason != "definition_changed" {
								t.Fatalf("definition transition accepted: %+v", i)
							}
						} else if i.Validity != receipt.InputsMatched || i.After == nil || i.After.Hash != i.Before.Hash {
							t.Fatalf("reorder invalidated fixed inputs: %+v", i)
						}
					} else {
						s, err := extractWithRun(root, "api", context.Background(), mutate)
						if tc.changed {
							if s != nil || err == nil {
								t.Fatal("definition transition published candidate")
							}
							toolRunnerSurfaceState(t, root, "failed", "input_changed")
						} else {
							if s == nil || err != nil {
								t.Fatalf("canonical reorder rejected: %+v %v", s, err)
							}
							toolRunnerSurfaceState(t, root, "ready", "")
						}
					}
					if !reached || string(observationRead(t, root, "invoked")) != "ran" {
						t.Fatal("transition boundary not reached by real caller")
					}
				})
			}
		})
	}
	t.Run("starting_policy", func(t *testing.T) {
		for _, tc := range []struct{ name, before, after, want string }{
			{"default_add_rejected_tools", "", toolRunnerBinding, "definition_unreadable"},
			{"public_add_rejected_tools", contextBinding, toolRunnerBinding, "definition_unreadable"},
			{"symlink_add_rejected_tools", symlinkBinding, toolRunnerCombined, "binding_target_rejected"},
			{"tools_rejected", toolRunnerBinding, toolRunnerBinding, "binding_target_rejected"},
			{"tools_to_rejected_context", toolRunnerBinding, contextBinding, "context_env_value"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				for _, caller := range []string{"check", "surface"} {
					t.Run(caller, func(t *testing.T) {
						t.Setenv("BUILD_MODE", "dev")
						root, cfg := toolRunnerProject(t, caller, tc.before)
						startPolicy := receipt.PolicyFor(cfg.Checks["c"])
						mutate := func(ctx context.Context, spec commandSpec) commandResult {
							result := runCommand(ctx, spec)
							if result.err != nil {
								t.Fatalf("real command failed: %v", result.err)
							}
							toolRunnerConfig(t, root, caller, tc.after)
							if tc.want == "context_env_value" {
								t.Setenv("BUILD_MODE", "private-rejected-canary")
							} else {
								toolRunnerRemove(t, root)
							}
							return result
						}
						if caller == "check" {
							out, err := stateRun(root, cfg, Options{runCommand: mutate})
							if err != nil || out.Record == nil || out.Record.Validate("c") != nil || out.Record.Inputs.Policy != startPolicy || out.Record.Inputs.After != nil || out.Record.Inputs.Validity != receipt.InputsUnreadable || out.Record.Inputs.Reason == nil || *out.Record.Inputs.Reason != tc.want || *out.Record.Execution.Result != receipt.ResultPass {
								t.Fatalf("starting-policy reason mapping: %+v %v", out, err)
							}
						} else {
							if s, err := extractWithRun(root, "api", context.Background(), mutate); s != nil || err == nil {
								t.Fatal("rejected transition published candidate")
							}
							toolRunnerSurfaceState(t, root, "failed", "input_error")
						}
						if string(observationRead(t, root, "invoked")) != "ran" {
							t.Fatal("after-rejection fixture never ran")
						}
					})
				}
			})
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		for _, caller := range []string{"check", "surface"} {
			for _, failure := range []bool{false, true} {
				name := "observed"
				if failure {
					name = "rejected"
				}
				t.Run(caller+"/"+name, func(t *testing.T) {
					root, cfg := toolRunnerProject(t, caller, toolRunnerBinding)
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					reached := false
					hook := func(observe func() error) error {
						reached = true
						if failure {
							toolRunnerRemove(t, root)
						}
						err := observe()
						if (err != nil) != failure {
							t.Fatalf("real after observation: %v", err)
						}
						cancel()
						return err
					}
					if caller == "check" {
						out, err := stateRun(root, cfg, Options{Context: ctx, observeAfter: hook})
						if !errors.Is(err, ErrInterrupted) || out.Record == nil || *out.Record.Execution.Result != receipt.ResultCancelled || out.Record.Inputs.Policy != receipt.ToolFilesPolicy || out.Record.Validate("c") != nil {
							t.Fatalf("cancellation lost: %+v %v", out, err)
						}
						current, e := receipt.NewStateStore(root).Current("c")
						if e != nil || current == nil || *current.Execution.Result != receipt.ResultCancelled {
							t.Fatalf("cancellation not durable: %+v %v", current, e)
						}
					} else {
						if s, err := extractWithOptions(root, "api", ctx, extractOptions{observeAfter: hook}); s != nil || !errors.Is(err, ErrInterrupted) {
							t.Fatalf("cancelled surface: %+v %v", s, err)
						}
						toolRunnerSurfaceState(t, root, "failed", "cancelled")
					}
					if !reached || string(observationRead(t, root, "invoked")) != "ran" {
						t.Fatal("cancellation bypassed after-observation boundary")
					}
				})
			}
		}
	})
	t.Run("publication_failure", func(t *testing.T) {
		for _, caller := range []string{"check", "surface"} {
			t.Run(caller, func(t *testing.T) {
				root, cfg := toolRunnerProject(t, caller, toolRunnerBinding)
				if caller == "check" {
					first, err := stateRun(root, cfg, Options{})
					if err != nil || first.Record == nil {
						t.Fatalf("first run: %+v %v", first, err)
					}
					out, err := stateRun(root, cfg, Options{store: func(root string) executionStore { return failingCompletion{receipt.NewStateStore(root)} }})
					if !errors.Is(err, ErrPublication) || out.Record != nil {
						t.Fatalf("publication failure became success: %+v %v", out, err)
					}
					r, err := receipt.NewStateStore(root).Current("c")
					if err != nil || r == nil || r.Phase != receipt.PhaseRunning || r.RunID == first.Record.RunID || r.Inputs.Policy != receipt.ToolFilesPolicy {
						t.Fatalf("old pass survived failed publication: %+v %v", r, err)
					}
				} else {
					if _, err := Extract(root, "api", context.Background()); err != nil {
						t.Fatal(err)
					}
					store := &toolFailSurfaceStore{Store: baseline.Store{Root: root}, phase: "ready"}
					if s, err := extractWithOptions(root, "api", context.Background(), extractOptions{store: store}); s != nil || !errors.Is(err, ErrPublication) || !store.reached {
						t.Fatalf("failed candidate publication: %+v %v", s, err)
					}
					toolRunnerSurfaceState(t, root, "running", "")
				}
				if string(observationRead(t, root, "invoked")) != "ranran" {
					t.Fatal("publication fault did not follow real executions")
				}
			})
		}
	})
	t.Run("owner_lost", func(t *testing.T) {
		for _, caller := range []string{"check", "surface"} {
			for _, phase := range []string{"running", "owner_lost"} {
				t.Run(caller+"/"+phase, func(t *testing.T) {
					root, cfg := toolRunnerProject(t, caller, toolRunnerBinding)
					if caller == "check" {
						out, err := stateRun(root, cfg, Options{})
						if err != nil || out.Record == nil {
							t.Fatalf("initial check: %+v %v", out, err)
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
						before := observationRead(t, root, ".naru/state/checks/c.json")
						toolRunnerRemove(t, root)
						for _, binding := range []string{toolRunnerBinding, ""} {
							cfg = toolRunnerConfig(t, root, caller, binding)
							if _, err := stateRun(root, cfg, Options{runCommand: symlinkNoLaunch(t)}); !errors.Is(err, ErrRecovery) {
								t.Fatalf("owner-lost precedence: %v", err)
							}
							if !bytes.Equal(before, observationRead(t, root, ".naru/state/checks/c.json")) {
								t.Fatal("denial replaced recovery authority")
							}
						}
					} else {
						if _, err := Extract(root, "api", context.Background()); err != nil {
							t.Fatal(err)
						}
						state := baseline.State{Schema: 1, SurfaceID: "api", Phase: "running"}
						if phase == "owner_lost" {
							state.Phase, state.Reason = "recovery", "owner_lost"
						}
						store := baseline.Store{Root: root}
						if err := store.Put(state); err != nil {
							t.Fatal(err)
						}
						toolRunnerRemove(t, root)
						for _, binding := range []string{toolRunnerBinding, ""} {
							toolRunnerConfig(t, root, caller, binding)
							if s, err := extractWithRun(root, "api", context.Background(), symlinkNoLaunch(t)); s != nil || !errors.Is(err, ErrRecovery) {
								t.Fatalf("surface recovery precedence: %+v %v", s, err)
							}
							got := toolRunnerSurfaceState(t, root, state.Phase, state.Reason)
							if *got != state {
								t.Fatal("surface denial changed recovery authority")
							}
						}
					}
					if string(observationRead(t, root, "invoked")) != "ran" {
						t.Fatal("recovery refusal launched")
					}
				})
			}
		}
	})
}
