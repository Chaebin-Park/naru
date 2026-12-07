package receipt

import (
	"errors"
	"testing"
)

func TestProcessCompletionRecordValidation(t *testing.T) {
	for _, name := range []string{"unbound", "public_context", "reason_requires_null_after", "reason_requires_unreadable", "unknown_reason_invalid", "known_exit_preserved", "unknown_exit_not_zero"} {
		t.Run(name, func(t *testing.T) {
			policies := []string{InputPolicy, PublicContextPolicy}
			if name == "unbound" {
				policies = []string{InputPolicy}
			}
			if name == "public_context" {
				policies = []string{PublicContextPolicy}
			}
			for _, policy := range policies {
				r := terminalFixture()
				reason := "process_incomplete"
				r.Inputs.Policy, r.Inputs.Validity, r.Inputs.After, r.Inputs.Reason = policy, InputsUnreadable, nil, &reason
				invalid := false
				switch name {
				case "reason_requires_null_after":
					after := r.Inputs.Before
					r.Inputs.After = &after
					invalid = true
				case "reason_requires_unreadable":
					r.Inputs.Validity = InputsMatched
					after := r.Inputs.Before
					r.Inputs.After = &after
					invalid = true
				case "unknown_reason_invalid":
					reason = "future_reason"
					invalid = true
				case "known_exit_preserved":
					code := 7
					result := ResultFail
					r.Execution.ExitCode = &code
					r.Execution.Result = &result
				case "unknown_exit_not_zero":
					code := -1
					result := ResultError
					r.Execution.ExitCode = &code
					r.Execution.Result = &result
				}
				got, err := DecodeRecord(jsonRecord(t, r), "test")
				if invalid {
					if !errors.Is(err, ErrInvalid) || errors.Is(err, ErrUnsupported) {
						t.Fatalf("%s: invalid reason accepted: %v", policy, err)
					}
					continue
				}
				if err != nil || got == nil || *got.Execution.ExitCode != *r.Execution.ExitCode || *got.Inputs.Reason != reason {
					t.Fatalf("%s: roundtrip %+v %v", policy, got, err)
				}
				if name == "known_exit_preserved" {
					codes := []int{259}
					if ^uint(0)>>63 != 0 {
						dword := uint64(0xffffffff)
						codes = append(codes, int(dword))
					}
					for _, code := range codes {
						r.Execution.ExitCode = &code
						got, err := DecodeRecord(jsonRecord(t, r), "test")
						if err != nil || got == nil || *got.Execution.ExitCode != code || *got.Execution.Result != ResultFail {
							t.Fatalf("%s: DWORD %d did not roundtrip: %+v %v", policy, code, got, err)
						}
					}
				}
				if name == "unknown_exit_not_zero" {
					result := ResultPass
					r.Execution.Result = &result
					if r.Validate("test") == nil {
						t.Fatal("unknown exit manufactured pass")
					}
				}
			}
		})
	}
}
