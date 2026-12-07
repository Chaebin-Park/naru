package receipt

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
)

func TestSymlinkBindingRecordValidation(t *testing.T) {
	t.Run("policy_selection", func(t *testing.T) {
		if SymlinkFilesPolicy != "before-after-symlink-files-v1" {
			t.Fatal("symlink policy wire name changed")
		}
		for _, tc := range []struct {
			name   string
			bind   *config.Binding
			policy string
		}{
			{"unbound", nil, InputPolicy},
			{"public", &config.Binding{Version: 1, Platform: []string{"os"}}, PublicContextPolicy},
			{"symlinks", &config.Binding{Version: 1, Symlinks: "in-root-files"}, SymlinkFilesPolicy},
			{"combined", &config.Binding{Version: 1, Symlinks: "in-root-files", Platform: []string{"os"}, Env: []config.PublicEnv{{Name: "MODE", Mode: "public-value", Values: []string{"dev"}}}}, SymlinkFilesPolicy},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if got := PolicyFor(config.Check{Bind: tc.bind}); got != tc.policy {
					t.Fatalf("policy = %s, want %s", got, tc.policy)
				}
			})
		}
	})
	for _, policy := range []string{InputPolicy, PublicContextPolicy, SymlinkFilesPolicy, "before-after-symlink-files-v2"} {
		t.Run(policy, func(t *testing.T) {
			known := policy != "before-after-symlink-files-v2"
			for _, r := range []Record{recordFixture(), terminalFixture(), notRunFixture()} {
				r.Inputs.Policy = policy
				_, err := DecodeRecord(jsonRecord(t, r), r.Check)
				if (known && err != nil) || (!known && !errors.Is(err, ErrUnsupported)) {
					t.Fatalf("existing shape: %v", err)
				}
			}
			for _, tc := range []struct {
				reason          string
				public, symlink bool
				ordinary        bool
			}{
				{"context_env_absent", true, true, false},
				{"context_env_value", true, true, false},
				{"context_env_ambiguous", true, true, false},
				{"binding_input_unreadable", false, true, false},
				{"binding_target_rejected", false, true, false},
				{"binding_limit_exceeded", false, true, false},
				{"input_read_failed", false, false, true},
				{"definition_unreadable", false, false, true},
				{"empty_inputs", false, false, true},
				{"owner_lost", false, false, true},
				{"process_incomplete", false, false, true},
				{"binding_empty_inputs", false, false, false},
				{"context_env_future", false, false, false},
				{"binding_target_rejected: private-canary", false, false, false},
				{"", false, false, false},
			} {
				t.Run(tc.reason, func(t *testing.T) {
					allowed := (policy == PublicContextPolicy && tc.public) || (policy == SymlinkFilesPolicy && tc.symlink)
					if got := ContextReasonAllowed(policy, tc.reason); got != allowed {
						t.Fatalf("reason predicate = %t, want %t", got, allowed)
					}
					for _, shape := range []struct {
						name    string
						record  func() Record
						allowed bool
					}{
						{"running", recordFixture, false},
						{"matched", terminalFixture, false},
						{"prerequisite", notRunFixture, false},
						{"not_run", symlinkDeniedRecord, allowed},
						{"unreadable", symlinkUnreadableRecord, allowed || (known && tc.ordinary)},
						{"changed", func() Record {
							r := terminalFixture()
							r.Inputs.After.Hash = "sha256:" + strings.Repeat("c", 64)
							r.Inputs.Validity = InputsChanged
							return r
						}, false},
					} {
						t.Run(shape.name, func(t *testing.T) {
							r := shape.record()
							r.Inputs.Policy, r.Inputs.Reason = policy, &tc.reason
							_, err := DecodeRecord(jsonRecord(t, r), r.Check)
							if !known {
								if !errors.Is(err, ErrUnsupported) {
									t.Fatalf("future policy: %v", err)
								}
							} else if shape.allowed {
								if err != nil {
									t.Fatal(err)
								}
							} else if !errors.Is(err, ErrInvalid) {
								t.Fatalf("invalid policy/reason/phase accepted: %v", err)
							}
						})
					}
				})
			}
		})
	}
	t.Run("denial_shape", func(t *testing.T) {
		for name, change := range map[string]func(*Record){
			"observed_before":  func(r *Record) { r.Inputs.Before = recordFixture().Inputs.Before },
			"partial_before":   func(r *Record) { r.Inputs.Before.FileSource = "walk" },
			"after":            func(r *Record) { d := recordFixture().Inputs.Before; r.Inputs.After = &d },
			"unavailable":      func(r *Record) { r.Execution.Unavailable = notRunFixture().Execution.Unavailable },
			"exit":             func(r *Record) { n := 0; r.Execution.ExitCode = &n },
			"duration":         func(r *Record) { n := int64(1); r.Execution.DurationMS = &n },
			"duration_null":    func(r *Record) { r.Execution.DurationMS = nil },
			"reason_null":      func(r *Record) { r.Inputs.Reason = nil },
			"running":          func(r *Record) { r.Phase = PhaseRunning },
			"finished_missing": func(r *Record) { r.FinishedAt = nil },
			"pending":          func(r *Record) { r.Inputs.Validity = InputsPending },
			"unreadable":       func(r *Record) { r.Inputs.Validity = InputsUnreadable },
		} {
			t.Run(name, func(t *testing.T) {
				r := symlinkDeniedRecord()
				change(&r)
				if _, err := DecodeRecord(jsonRecord(t, r), r.Check); !errors.Is(err, ErrInvalid) {
					t.Fatalf("invalid before-denial shape: %v", err)
				}
			})
		}
	})
	t.Run("after_shape", func(t *testing.T) {
		for name, change := range map[string]func(*Record){
			"after":         func(r *Record) { d := r.Inputs.Before; r.Inputs.After = &d },
			"before_zero":   func(r *Record) { r.Inputs.Before = InputDigest{} },
			"before_hash":   func(r *Record) { r.Inputs.Before.Hash = "invalid" },
			"before_empty":  func(r *Record) { r.Inputs.Before.FileCount = 0 },
			"before_source": func(r *Record) { r.Inputs.Before.FileSource = "unknown" },
			"unavailable":   func(r *Record) { r.Execution.Unavailable = notRunFixture().Execution.Unavailable },
			"reason_null":   func(r *Record) { r.Inputs.Reason = nil },
			"matched":       func(r *Record) { r.Inputs.Validity = InputsMatched },
		} {
			t.Run(name, func(t *testing.T) {
				r := symlinkUnreadableRecord()
				change(&r)
				if _, err := DecodeRecord(jsonRecord(t, r), r.Check); !errors.Is(err, ErrInvalid) {
					t.Fatalf("invalid after-denial shape: %v", err)
				}
			})
		}
		for _, result := range []string{ResultPass, ResultFail, ResultTimeout, ResultError, ResultCancelled, ResultInterrupted} {
			r := symlinkUnreadableRecord()
			r.Execution.Result = &result
			if result == ResultFail {
				code := 1
				r.Execution.ExitCode = &code
			}
			if _, err := DecodeRecord(jsonRecord(t, r), r.Check); err != nil {
				t.Fatalf("execution outcome %s: %v", result, err)
			}
		}
	})
	t.Run("required_fields", func(t *testing.T) {
		for _, record := range []Record{symlinkDeniedRecord(), symlinkUnreadableRecord()} {
			var obj map[string]any
			if err := json.Unmarshal(jsonRecord(t, record), &obj); err != nil {
				t.Fatal(err)
			}
			var checkFields func(map[string]any, string)
			checkFields = func(m map[string]any, path string) {
				for key, value := range m {
					for _, missing := range []bool{true, false} {
						if !missing && value == nil {
							continue // Explicit null is required for these nullable fields.
						}
						if missing {
							delete(m, key)
						} else {
							m[key] = nil
						}
						data, err := json.Marshal(obj)
						if err != nil {
							t.Fatal(err)
						}
						if _, err := DecodeRecord(data, record.Check); !errors.Is(err, ErrInvalid) {
							t.Errorf("accepted missing=%t field %s%s: %v", missing, path, key, err)
						}
						m[key] = value
					}
					if child, ok := value.(map[string]any); ok {
						checkFields(child, path+key+".")
					}
				}
			}
			checkFields(obj, "")
			data := string(jsonRecord(t, record))
			for _, bad := range []string{
				strings.Replace(data, `"schema":2`, `"schema":2,"schema":2`, 1),
				strings.Replace(data, `"policy":`, `"extra":true,"policy":`, 1),
				data + `{}`,
			} {
				if _, err := DecodeRecord([]byte(bad), record.Check); !errors.Is(err, ErrInvalid) {
					t.Fatalf("strict decoding changed: %v", err)
				}
			}
		}
	})
	t.Run("unsupported_has_no_legacy_fallback", func(t *testing.T) {
		root := t.TempDir()
		r := terminalFixture()
		legacy := Receipt{Schema: Schema, Check: r.Check, Command: r.Execution.Command, InputsHash: r.Inputs.Before.Hash, FileCount: 1, FileSource: "walk", Evidence: EvidenceLocal, StartedAt: r.StartedAt, FinishedAt: *r.FinishedAt, DurationMS: 1000, Result: ResultPass, ExitCode: 0, LogPath: r.Execution.LogPath, NaruVersion: "dev"}
		if err := NewStore(root).Put(legacy); err != nil {
			t.Fatal(err)
		}
		s := NewStateStore(root)
		if evidence, err := s.Read(r.Check); err != nil || evidence.Legacy == nil {
			t.Fatalf("legacy bait is not valid: %+v %v", evidence, err)
		}
		r.Inputs.Policy = SymlinkFilesPolicy
		if err := s.Put(r); err != nil {
			t.Fatal(err)
		}
		if evidence, err := s.Read(r.Check); err != nil || evidence.Record == nil || evidence.Legacy != nil {
			t.Fatalf("new policy not authoritative: %+v %v", evidence, err)
		}
		path, err := s.path(r.Check)
		if err != nil {
			t.Fatal(err)
		}
		for _, future := range []Record{func() Record { c := r; c.Inputs.Policy = "before-after-symlink-files-v2"; return c }(), func() Record { c := r; c.Schema = StateSchema + 100; return c }()} {
			if err := os.WriteFile(path, jsonRecord(t, future), 0o600); err != nil { // #nosec G703 -- Validated state path under a test-owned root.
				t.Fatal(err)
			}
			if evidence, err := s.Read(r.Check); !errors.Is(err, ErrUnsupported) || evidence.Record != nil || evidence.Legacy != nil {
				t.Fatalf("unsupported authority fell back: %+v %v", evidence, err)
			}
		}
	})
}

func symlinkDeniedRecord() Record {
	r := notRunFixture()
	r.Inputs.Policy = SymlinkFilesPolicy
	r.Execution.Unavailable = nil
	reason := "binding_target_rejected"
	r.Inputs.Reason = &reason
	return r
}

func symlinkUnreadableRecord() Record {
	r := terminalFixture()
	r.Inputs.Policy = SymlinkFilesPolicy
	r.Inputs.After = nil
	r.Inputs.Validity = InputsUnreadable
	reason := "binding_input_unreadable"
	r.Inputs.Reason = &reason
	return r
}
