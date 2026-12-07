package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/receipt"
)

const contextBinding = `{version: 1, env: [{name: BUILD_MODE, mode: public-value, values: [dev, prod], allow_absent: false}]}`

func contextConfig(t *testing.T, root, command, bind string) *config.Config {
	t.Helper()
	cfg := stateConfig(t, root, command)
	if bind != "" {
		data := observationRead(t, root, ".naru/config.yaml")
		stateWrite(t, root, ".naru/config.yaml", string(data)+"    bind: "+bind+"\n")
		var err error
		cfg, err = config.Load(root)
		if err != nil {
			t.Fatal(err)
		}
	}
	return cfg
}
func contextChildCommand() string {
	return "'" + strings.ReplaceAll(filepath.ToSlash(os.Args[0]), "'", "'\\''") + "' -test.run=^TestContextBindingLaunchChild$"
}
func TestContextBindingLaunchChild(t *testing.T) {
	if os.Getenv("NARU_BINDING_LAUNCH_CHILD") != "1" {
		return
	}
	values := map[string]struct {
		Value   string
		Present bool
	}{}
	for _, name := range []string{"BUILD_MODE", "SYSTEMROOT"} {
		value, present := os.LookupEnv(name)
		values[name] = struct {
			Value   string
			Present bool
		}{value, present}
	}
	data, err := json.Marshal(values)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("NARU_ROOT"), "child-context.json"), data, 0600); err != nil {
		panic(err)
	} // #nosec G703 -- NARU_ROOT is a test-owned temporary root supplied by the real launcher.
	if os.Getenv("NARU_SURFACE") != "" {
		if _, err := fmt.Print(`{"schema":1,"items":[]}`); err != nil {
			panic(err)
		}
	} else {
		if _, err := fmt.Print("captured child completed"); err != nil {
			panic(err)
		}
	}
	os.Exit(0)
}
func TestContextBindingLaunchSnapshot(t *testing.T) {
	t.Setenv("NARU_BINDING_LAUNCH_CHILD", "1")
	scenarios := []string{"same", "changed", "rejected"}
	if runtime.GOOS == "windows" {
		scenarios = append(scenarios, "systemroot")
	}
	for _, launcher := range []string{"check", "extractor"} {
		for _, scenario := range scenarios {
			t.Run(launcher+"/"+scenario, func(t *testing.T) {
				t.Setenv("BUILD_MODE", "dev")
				root, _ := stateProject(t, contextChildCommand())
				binding := contextBinding
				if scenario == "systemroot" {
					t.Setenv("SYSTEMROOT", "")
					if err := os.Unsetenv("SYSTEMROOT"); err != nil {
						t.Fatal(err)
					}
					binding = `{version: 1, env: [{name: SYSTEMROOT, mode: public-value, values: ["", later], allow_absent: true}]}`
				}
				run := func(ctx context.Context, spec commandSpec) commandResult {
					switch scenario {
					case "changed":
						t.Setenv("BUILD_MODE", "prod")
					case "rejected":
						t.Setenv("BUILD_MODE", "rejected-after-canary")
					case "systemroot":
						t.Setenv("SYSTEMROOT", "later")
					}
					return runCommand(ctx, spec)
				}
				if launcher == "check" {
					cfg := contextConfig(t, root, contextChildCommand(), binding)
					out, err := stateRun(root, cfg, Options{runCommand: run})
					if err != nil {
						t.Fatal(err)
					}
					r := out.Record
					if r == nil || r.Validate("c") != nil || r.Inputs.Policy != receipt.PublicContextPolicy || *r.Execution.Result != receipt.ResultPass {
						t.Fatalf("record %+v", r)
					}
					want := receipt.InputsChanged
					if scenario == "same" {
						want = receipt.InputsMatched
					}
					if scenario == "rejected" {
						want = receipt.InputsUnreadable
					}
					if r.Inputs.Validity != want {
						t.Fatalf("after context: %+v", r.Inputs)
					}
					if scenario == "rejected" && (r.Inputs.After != nil || r.Inputs.Reason == nil || *r.Inputs.Reason != "context_env_value") {
						t.Fatalf("unsafe after rejection: %+v", r.Inputs)
					}
				} else {
					surfaceConfig(t, root, contextChildCommand(), "    bind: "+binding+"\n")
					stateWrite(t, root, "surface.json", `{"schema":1,"items":[]}`)
					snapshot, err := extractWithRun(root, "api", context.Background(), run)
					if scenario == "same" {
						if err != nil || snapshot == nil {
							t.Fatalf("extract: %v", err)
						}
					} else {
						if err == nil || snapshot != nil {
							t.Fatal("changed context published snapshot")
						}
						state, err := (baseline.Store{Root: root}).Current("api")
						if err != nil || state == nil || state.Phase != "failed" || state.Snapshot != nil {
							t.Fatalf("failed surface: %+v %v", state, err)
						}
					}
				}
				var actual map[string]struct {
					Value   string
					Present bool
				}
				if err := json.Unmarshal(observationRead(t, root, "child-context.json"), &actual); err != nil {
					t.Fatal(err)
				}
				if actual["BUILD_MODE"].Value != "dev" || !actual["BUILD_MODE"].Present {
					t.Fatalf("real child did not receive capture: %+v", actual)
				}
				if scenario == "systemroot" && (actual["SYSTEMROOT"].Value != "" || !actual["SYSTEMROOT"].Present) {
					t.Fatalf("late SYSTEMROOT fallback in real child: %+v", actual)
				}
			})
		}
	}
}

func TestContextBindingExecutionTransitions(t *testing.T) {
	for _, tc := range []struct{ name, before, after, value, policy, validity, reason string }{
		{"add", "", contextBinding, "dev", receipt.InputPolicy, receipt.InputsChanged, "definition_changed"},
		{"remove", contextBinding, "", "dev", receipt.PublicContextPolicy, receipt.InputsChanged, "definition_changed"},
		{"edit", contextBinding, strings.Replace(contextBinding, "[dev, prod]", "[dev, prod, next]", 1), "dev", receipt.PublicContextPolicy, receipt.InputsChanged, "definition_changed"},
		{"old_to_denied", "", contextBinding, "rejected", receipt.InputPolicy, receipt.InputsUnreadable, "definition_unreadable"},
		{"bound_to_denied", contextBinding, contextBinding, "rejected", receipt.PublicContextPolicy, receipt.InputsUnreadable, "context_env_value"},
		{"invalid_after", contextBinding, "null", "dev", receipt.PublicContextPolicy, receipt.InputsUnreadable, "definition_unreadable"},
		{"old_invalid_after", "", "null", "dev", receipt.InputPolicy, receipt.InputsUnreadable, "definition_unreadable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BUILD_MODE", "dev")
			root, _ := stateProject(t, "true")
			cfg := contextConfig(t, root, "true", tc.before)
			var completion commandResult
			out, err := stateRun(root, cfg, Options{runCommand: func(ctx context.Context, spec commandSpec) commandResult {
				result := runCommand(ctx, spec)
				completion = result
				if result.err != nil {
					return result
				}
				stateConfig(t, root, "true")
				if tc.after != "" {
					stateWrite(t, root, ".naru/config.yaml", string(observationRead(t, root, ".naru/config.yaml"))+"    bind: "+tc.after+"\n")
				}
				t.Setenv("BUILD_MODE", tc.value)
				return result
			}})
			if err != nil || out.Record == nil {
				t.Fatalf("execution: %v", err)
			}
			r, err := receipt.NewStateStore(root).Current("c")
			if err != nil || r == nil || r.Validate("c") != nil || r.Inputs.Policy != tc.policy || r.Inputs.Validity != tc.validity || r.Inputs.Reason == nil || *r.Inputs.Reason != tc.reason || *r.Execution.Result != receipt.ResultPass {
				data, marshalErr := json.Marshal(r)
				t.Fatalf("transition: %s read=%v encode=%v completion=%+v tail=%q", data, err, marshalErr, completion, out.Tail)
			}
		})
	}
	t.Run("unavailable_uses_starting_policy", func(t *testing.T) {
		root, _ := stateProject(t, "true")
		contextConfig(t, root, "true", contextBinding)
		cfg := requireConfig(t, root, "{tools: [naru-never-installed]}")
		out, err := stateRun(root, cfg, Options{})
		if err != nil || out.Record == nil || out.Record.Inputs.Policy != receipt.PublicContextPolicy || out.Record.Execution.Unavailable == nil || out.Record.Inputs.Reason != nil {
			t.Fatalf("prerequisite shape: %+v %v", out, err)
		}
	})
}

func TestContextBindingDenialPublication(t *testing.T) {
	for _, failure := range []string{"none", "open", "header", "sync", "close", "directory"} {
		t.Run(failure, func(t *testing.T) {
			t.Setenv("BUILD_MODE", "dev")
			root, _ := stateProject(t, "printf ran >> invoked")
			cfg := contextConfig(t, root, "printf ran >> invoked", contextBinding)
			first, err := stateRun(root, cfg, Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("BUILD_MODE", "REJECTED-DENIAL-CANARY")
			var stream bytes.Buffer
			opened := false
			if failure == "directory" {
				if err := os.Rename(filepath.Join(root, ".naru/logs"), filepath.Join(root, "saved-logs")); err != nil {
					t.Fatal(err)
				}
				stateWrite(t, root, ".naru/logs", "blocked")
			}
			out, err := runWithLog(root, cfg, "c", Options{Stream: &stream, runCommand: func(context.Context, commandSpec) commandResult {
				t.Fatal("denied command launched")
				return commandResult{}
			}}, func(path string) (logSink, error) {
				opened = true
				r, e := receipt.NewStateStore(root).Current("c")
				if e != nil || r == nil || r.RunID == first.Record.RunID || r.Execution.Result == nil || *r.Execution.Result != receipt.ResultNotRun {
					t.Fatalf("log opened before durable denial: %+v %v", r, e)
				}
				if failure == "open" {
					return nil, errLog
				}
				f, e := os.Create(path) // #nosec G304 G703 -- Runner-generated log path within this test-owned temporary project.
				if e != nil {
					return nil, e
				}
				return &faultyLog{File: f, failure: failure}, nil
			})
			if failure == "none" {
				if err != nil || out.Record == nil {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("log failure disappeared")
			}
			if failure == "directory" && opened {
				t.Fatal("opened non-directory log")
			}
			r, err := receipt.NewStateStore(root).Current("c")
			if err != nil || r == nil || r.RunID == first.Record.RunID || r.Validate("c") != nil || *r.Execution.Result != receipt.ResultNotRun || r.Execution.Unavailable != nil || r.Execution.ExitCode != nil || *r.Execution.DurationMS != 0 || r.Inputs.Before != (receipt.InputDigest{}) || r.Inputs.After != nil || r.Inputs.Validity != receipt.InputsUnobserved || *r.Inputs.Reason != "context_env_value" {
				t.Fatalf("denial lost: %+v %v", r, err)
			}
			if string(observationRead(t, root, "invoked")) != "ran" || stream.Len() != 0 {
				t.Fatal("denied execution ran or streamed")
			}
			archive := observationRead(t, root, ".naru/state/history/c/"+first.Record.RunID+".json")
			if _, err := receipt.DecodeRecord(archive, "c"); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, value := range []string{"prod", "denied"} {
		t.Run("storage_failure_"+value, func(t *testing.T) {
			t.Setenv("BUILD_MODE", "dev")
			root, _ := stateProject(t, "printf ran >> invoked")
			cfg := contextConfig(t, root, "printf ran >> invoked", contextBinding)
			if _, err := stateRun(root, cfg, Options{}); err != nil {
				t.Fatal(err)
			}
			old := observationRead(t, root, ".naru/state/checks/c.json")
			stateWrite(t, root, ".naru/state/history", "block archive directory")
			t.Setenv("BUILD_MODE", value)
			if _, err := stateRun(root, cfg, Options{runCommand: func(context.Context, commandSpec) commandResult {
				t.Fatal("launched despite failed publication")
				return commandResult{}
			}}); err == nil {
				t.Fatal("storage failure ignored")
			}
			if !bytes.Equal(old, observationRead(t, root, ".naru/state/checks/c.json")) || string(observationRead(t, root, "invoked")) != "ran" {
				t.Fatal("failed publication changed prior state or launched")
			}
		})
	}
	t.Run("absent", func(t *testing.T) {
		t.Setenv("BUILD_MODE", "")
		if err := os.Unsetenv("BUILD_MODE"); err != nil {
			t.Fatal(err)
		}
		root, _ := stateProject(t, "touch invoked")
		cfg := contextConfig(t, root, "touch invoked", contextBinding)
		out, err := stateRun(root, cfg, Options{})
		if err != nil || out.Record == nil || *out.Record.Inputs.Reason != "context_env_absent" {
			t.Fatalf("absent denial: %+v %v", out, err)
		}
		if _, err := os.Stat(filepath.Join(root, "invoked")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("absent launch")
		}
	})
}
