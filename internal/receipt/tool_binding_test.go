package receipt

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
)

func TestToolArtifactBindingRecordValidation(t *testing.T) {
	t.Run("policy_precedence", func(t *testing.T) {
		if StateSchema != 2 || ToolFilesPolicy != "before-after-tool-files-v1" {
			t.Fatal("tool policy wire contract changed")
		}
		for _, tc := range []struct {
			name string
			bind *config.Binding
			want string
		}{
			{"default", nil, InputPolicy},
			{"public", &config.Binding{Version: 1, Platform: []string{"os"}}, PublicContextPolicy},
			{"symlinks", &config.Binding{Version: 1, Symlinks: "in-root-files", Platform: []string{"os"}}, SymlinkFilesPolicy},
			{"tools", &config.Binding{Version: 1, Tools: []config.ToolArtifact{{Path: "checker"}}}, ToolFilesPolicy},
			{"combined", &config.Binding{Version: 1, Tools: []config.ToolArtifact{{Path: "checker"}}, Symlinks: "in-root-files", Platform: []string{"os"}, Env: []config.PublicEnv{{Name: "MODE", Mode: "public-value", Values: []string{"dev"}}}}, ToolFilesPolicy},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if got := PolicyFor(config.Check{Bind: tc.bind}); got != tc.want {
					t.Fatalf("policy %s; want %s", got, tc.want)
				}
			})
		}
	})
	t.Run("finite_reasons", func(t *testing.T) {
		for _, policy := range []string{InputPolicy, PublicContextPolicy, SymlinkFilesPolicy, ToolFilesPolicy, "before-after-tool-files-v2"} {
			t.Run(policy, func(t *testing.T) {
				known := policy != "before-after-tool-files-v2"
				for _, r := range []Record{recordFixture(), terminalFixture(), notRunFixture()} {
					r.Inputs.Policy = policy
					_, err := DecodeRecord(jsonRecord(t, r), r.Check)
					if known && err != nil || !known && !errors.Is(err, ErrUnsupported) {
						t.Fatalf("existing shape: %v", err)
					}
				}
				for _, tc := range []struct {
					reason                     string
					context, binding, ordinary bool
				}{
					{"context_env_absent", true, false, false}, {"context_env_value", true, false, false}, {"context_env_ambiguous", true, false, false},
					{"binding_target_rejected", false, true, false}, {"binding_input_unreadable", false, true, false}, {"binding_limit_exceeded", false, true, false},
					{"input_read_failed", false, false, true}, {"definition_unreadable", false, false, true}, {"empty_inputs", false, false, true}, {"owner_lost", false, false, true}, {"process_incomplete", false, false, true},
					{"binding_empty_inputs", false, false, false}, {"tool_missing", false, false, false}, {"context_env_future", false, false, false}, {"binding_target_rejected: private-canary", false, false, false}, {"", false, false, false},
				} {
					allowed := known && (tc.context && policy != InputPolicy || tc.binding && (policy == SymlinkFilesPolicy || policy == ToolFilesPolicy))
					if ContextReasonAllowed(policy, tc.reason) != allowed {
						t.Fatalf("finite allowlist %s/%s", policy, tc.reason)
					}
					for _, shape := range []struct {
						name    string
						fixture func() Record
						allowed bool
					}{
						{"running", recordFixture, false}, {"matched", terminalFixture, false}, {"prerequisite", notRunFixture, false},
						{"before", symlinkDeniedRecord, allowed}, {"after", symlinkUnreadableRecord, allowed || known && tc.ordinary},
					} {
						r := shape.fixture()
						r.Inputs.Policy, r.Inputs.Reason = policy, &tc.reason
						_, err := DecodeRecord(jsonRecord(t, r), r.Check)
						if !known {
							if !errors.Is(err, ErrUnsupported) {
								t.Fatalf("future policy: %v", err)
							}
						} else if shape.allowed && err != nil || !shape.allowed && !errors.Is(err, ErrInvalid) {
							t.Fatalf("%s/%s: allowed=%t: %v", shape.name, tc.reason, shape.allowed, err)
						}
					}
				}
			})
		}
	})
	t.Run("phase_digest_null_constraints", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			fixture func() Record
			mutate  func(*Record)
		}{
			{"denial_before", symlinkDeniedRecord, func(r *Record) { r.Inputs.Before = terminalFixture().Inputs.Before }},
			{"denial_after", symlinkDeniedRecord, func(r *Record) { d := terminalFixture().Inputs.Before; r.Inputs.After = &d }},
			{"denial_exit", symlinkDeniedRecord, func(r *Record) { v := 0; r.Execution.ExitCode = &v }},
			{"denial_duration", symlinkDeniedRecord, func(r *Record) { v := int64(1); r.Execution.DurationMS = &v }},
			{"denial_duration_null", symlinkDeniedRecord, func(r *Record) { r.Execution.DurationMS = nil }},
			{"denial_reason_null", symlinkDeniedRecord, func(r *Record) { r.Inputs.Reason = nil }},
			{"denial_unavailable", symlinkDeniedRecord, func(r *Record) { r.Execution.Unavailable = notRunFixture().Execution.Unavailable }},
			{"denial_running", symlinkDeniedRecord, func(r *Record) { r.Phase = PhaseRunning }},
			{"denial_finished", symlinkDeniedRecord, func(r *Record) { r.FinishedAt = nil }},
			{"denial_validity", symlinkDeniedRecord, func(r *Record) { r.Inputs.Validity = InputsUnreadable }},
			{"after_digest", symlinkUnreadableRecord, func(r *Record) { d := r.Inputs.Before; r.Inputs.After = &d }},
			{"after_before_empty", symlinkUnreadableRecord, func(r *Record) { r.Inputs.Before.FileCount = 0 }},
			{"after_before_hash", symlinkUnreadableRecord, func(r *Record) { r.Inputs.Before.Hash = "invalid" }},
			{"after_source", symlinkUnreadableRecord, func(r *Record) { r.Inputs.Before.FileSource = "unknown" }},
			{"after_reason_null", symlinkUnreadableRecord, func(r *Record) { r.Inputs.Reason = nil }},
			{"matched_reason", terminalFixture, func(r *Record) { v := "binding_target_rejected"; r.Inputs.Reason = &v }},
			{"matched_hash", terminalFixture, func(r *Record) { r.Inputs.After.Hash = "sha256:" + strings.Repeat("c", 64) }},
			{"running_after", recordFixture, func(r *Record) { d := r.Inputs.Before; r.Inputs.After = &d }},
			{"unknown_result", terminalFixture, func(r *Record) { v := "tool-failed"; r.Execution.Result = &v }},
			{"bad_provenance", terminalFixture, func(r *Record) { r.Provenance.Kind = "unknown" }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				r := tc.fixture()
				r.Inputs.Policy = ToolFilesPolicy
				tc.mutate(&r)
				if _, err := DecodeRecord(jsonRecord(t, r), r.Check); !errors.Is(err, ErrInvalid) {
					t.Fatalf("invalid tool receipt accepted: %v", err)
				}
			})
		}
		for _, fixture := range []func() Record{recordFixture, terminalFixture, symlinkDeniedRecord, symlinkUnreadableRecord} {
			r := fixture()
			r.Inputs.Policy = ToolFilesPolicy
			original := string(jsonRecord(t, r))
			for _, bad := range []string{strings.Replace(original, `"schema":2`, `"schema":2,"schema":2`, 1), strings.Replace(original, `"policy":`, `"extra":true,"policy":`, 1), strings.Replace(original, `"after":null,`, "", 1), strings.Replace(original, `"exit_code":null,`, "", 1), original + `{}`} {
				if bad == original {
					continue
				}
				if _, err := DecodeRecord([]byte(bad), r.Check); !errors.Is(err, ErrInvalid) {
					t.Fatalf("strict tool receipt decode: %v", err)
				}
			}
		}
		for _, result := range []string{ResultPass, ResultFail, ResultTimeout, ResultError, ResultCancelled, ResultInterrupted} {
			r := symlinkUnreadableRecord()
			r.Inputs.Policy = ToolFilesPolicy
			r.Execution.Result = &result
			if result == ResultFail {
				code := 1
				r.Execution.ExitCode = &code
			}
			if _, err := DecodeRecord(jsonRecord(t, r), r.Check); err != nil {
				t.Fatalf("actual command result %s lost: %v", result, err)
			}
		}
		for _, reason := range []string{"inputs_changed", "definition_changed", "binding_target_rejected"} {
			r := terminalFixture()
			r.Inputs.Policy = ToolFilesPolicy
			r.Inputs.Validity = InputsChanged
			r.Inputs.After.Hash = "sha256:" + strings.Repeat("c", 64)
			r.Inputs.Reason = &reason
			_, err := DecodeRecord(jsonRecord(t, r), r.Check)
			if (err == nil) != (reason != "binding_target_rejected") {
				t.Fatalf("changed reason %s: %v", reason, err)
			}
		}
	})
	t.Run("unsupported_no_legacy_fallback", func(t *testing.T) {
		root := t.TempDir()
		r := terminalFixture()
		r.Inputs.Policy = ToolFilesPolicy
		legacy := Receipt{Schema: Schema, Check: r.Check, Command: r.Execution.Command, InputsHash: r.Inputs.Before.Hash, FileCount: 1, FileSource: "walk", Evidence: EvidenceLocal, StartedAt: r.StartedAt, FinishedAt: *r.FinishedAt, DurationMS: 1000, Result: ResultPass, ExitCode: 0, LogPath: r.Execution.LogPath, NaruVersion: "dev"}
		if err := NewStore(root).Put(legacy); err != nil {
			t.Fatal(err)
		}
		store := NewStateStore(root)
		if e, err := store.Read(r.Check); err != nil || e.Legacy == nil {
			t.Fatalf("legacy bait not readable: %+v %v", e, err)
		}
		if err := store.Put(r); err != nil {
			t.Fatal(err)
		}
		if e, err := store.Read(r.Check); err != nil || e.Record == nil || e.Legacy != nil {
			t.Fatalf("tool evidence not authoritative: %+v %v", e, err)
		}
		path, err := store.path(r.Check)
		if err != nil {
			t.Fatal(err)
		}
		r.Inputs.Policy = "before-after-tool-files-v2"
		if err := os.WriteFile(path, jsonRecord(t, r), 0o600); err != nil {
			t.Fatal(err)
		} // #nosec G703 -- Validated state path under a test-owned root.
		if e, err := store.Read(r.Check); !errors.Is(err, ErrUnsupported) || e.Record != nil || e.Legacy != nil {
			t.Fatalf("unknown policy fell back: %+v %v", e, err)
		}
	})
}
