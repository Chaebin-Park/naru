package receipt

import (
	"errors"
	"strings"
	"testing"
)

func TestContextBindingRecordValidation(t *testing.T) {
	// Literal schema-2 bytes protect the unchanged unbound wire contract.
	const unbound = `{"schema":2,"check":"test","run_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","phase":"terminal","started_at":"2026-11-04T00:00:00Z","finished_at":"2026-11-04T00:00:01Z","provenance":{"kind":"local"},"execution":{"command":"true","workdir":".","timeout_ms":1000,"result":"pass","exit_code":0,"duration_ms":1000,"log_path":".naru/logs/test-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.log","naru_version":"dev"},"inputs":{"policy":"before-after-v1","before":{"hash":"sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","file_count":1,"file_source":"walk"},"after":{"hash":"sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","file_count":1,"file_source":"walk"},"validity":"matched","reason":null}}`
	if string(jsonRecord(t, terminalFixture())) != unbound {
		t.Fatal("unbound record bytes changed")
	}
	for _, r := range []Record{recordFixture(), terminalFixture(), notRunFixture()} {
		r.Inputs.Policy = PublicContextPolicy
		if _, err := DecodeRecord(jsonRecord(t, r), r.Check); err != nil {
			t.Fatal("new policy existing shape: ", err)
		}
	}
	for _, reason := range []string{"context_env_absent", "context_env_value", "context_env_ambiguous"} {
		t.Run(reason, func(t *testing.T) {
			denied := notRunFixture()
			denied.Inputs.Policy = PublicContextPolicy
			denied.Execution.Unavailable = nil
			denied.Inputs.Reason = &reason
			unreadable := terminalFixture()
			unreadable.Inputs.Policy = PublicContextPolicy
			unreadable.Inputs.After = nil
			unreadable.Inputs.Validity = InputsUnreadable
			unreadable.Inputs.Reason = &reason
			for _, record := range []Record{denied, unreadable} {
				data := jsonRecord(t, record)
				if _, err := DecodeRecord(data, "test"); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "unavailable") {
					t.Fatal("context denial contains prerequisite metadata")
				}
				old := record
				old.Inputs.Policy = InputPolicy
				if err := old.Validate("test"); !errors.Is(err, ErrInvalid) {
					t.Fatal("new reason accepted by old policy: ", err)
				}
			}
			for name, mutate := range map[string]func(*Record){
				"mixed":          func(r *Record) { r.Execution.Unavailable = notRunFixture().Execution.Unavailable },
				"missing_reason": func(r *Record) { r.Inputs.Reason = nil },
				"unknown_reason": func(r *Record) { s := "private-value"; r.Inputs.Reason = &s },
				"observed":       func(r *Record) { r.Inputs.Before = terminalFixture().Inputs.Before },
				"after":          func(r *Record) { d := terminalFixture().Inputs.Before; r.Inputs.After = &d },
				"exit":           func(r *Record) { n := 0; r.Execution.ExitCode = &n },
				"duration":       func(r *Record) { n := int64(1); r.Execution.DurationMS = &n },
				"running":        func(r *Record) { r.Phase = PhaseRunning },
			} {
				t.Run(name, func(t *testing.T) {
					r := denied
					mutate(&r)
					if _, err := DecodeRecord(jsonRecord(t, r), "test"); err == nil {
						t.Fatal("invalid denial accepted")
					}
				})
			}
			original := string(jsonRecord(t, denied))
			for _, data := range []string{
				strings.Replace(original, `"after":null,`, "", 1),
				strings.Replace(original, `"command":"true"`, `"command":null`, 1),
				strings.Replace(original, `"reason":"`+reason+`"`, `"reason":"`+reason+`","reason":"`+reason+`"`, 1),
				strings.Replace(original, `"policy":`, `"secret":"canary","policy":`, 1),
				strings.Replace(original, PublicContextPolicy, "unknown-policy", 1),
			} {
				if _, err := DecodeRecord([]byte(data), "test"); err == nil {
					t.Fatal("strict new contract decode accepted invalid JSON")
				}
			}
		})
	}
}
