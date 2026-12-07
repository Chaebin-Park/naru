package runner

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/receipt"
)

func TestCommandCompletionPolicy(t *testing.T) {
	fault := errors.New("native/transport fault")
	cases := []struct {
		name           string
		facts          commandResult
		parent         error
		limit, timeout bool
		result         string
		code           int
		input, surface string
		causes         []error
	}{
		{name: "zero_facts", result: receipt.ResultError, code: -1, input: "owner_lost", surface: "extractor_failed", causes: []error{ErrRecovery}},
		{name: "natural_zero", facts: commandResult{exitKnown: true, cleanup: cleanupConfirmed}, result: receipt.ResultPass},
		{name: "natural_nonzero", facts: commandResult{exitKnown: true, exitCode: 7, cleanup: cleanupConfirmed}, result: receipt.ResultFail, code: 7, surface: "extractor_failed"},
		{name: "launch_failure", facts: commandResult{err: fault, cleanup: cleanupNoProcess}, result: receipt.ResultError, code: -1, surface: "extractor_failed", causes: []error{fault}},
		{name: "exit_unknown", facts: commandResult{err: fault, cleanup: cleanupConfirmed}, result: receipt.ResultError, code: -1, surface: "extractor_failed", causes: []error{fault}},
		{name: "native_and_exit", facts: commandResult{err: fault, exitKnown: true, exitCode: 7, cleanup: cleanupConfirmed}, result: receipt.ResultError, code: 7, surface: "extractor_failed", causes: []error{fault}},
		{name: "wait_uncertain", facts: commandResult{err: fault, exitKnown: true, exitCode: 7, cleanup: cleanupUncertain}, result: receipt.ResultError, code: 7, input: "owner_lost", surface: "extractor_failed", causes: []error{fault, ErrRecovery}},
		{name: "incomplete_zero", facts: commandResult{exitKnown: true, cleanup: cleanupConfirmed, incomplete: true}, result: receipt.ResultPass, input: "process_incomplete", surface: "process_incomplete", causes: []error{errProcessIncomplete}},
		{name: "incomplete_nonzero", facts: commandResult{exitKnown: true, exitCode: 7, cleanup: cleanupConfirmed, incomplete: true}, result: receipt.ResultFail, code: 7, input: "process_incomplete", surface: "process_incomplete", causes: []error{errProcessIncomplete}},
		{name: "incomplete_and_transport", facts: commandResult{exitKnown: true, err: fault, cleanup: cleanupConfirmed, incomplete: true}, result: receipt.ResultError, input: "process_incomplete", surface: "process_incomplete", causes: []error{fault, errProcessIncomplete}},
		{name: "timeout", facts: commandResult{exitKnown: true, cleanup: cleanupConfirmed}, timeout: true, result: receipt.ResultTimeout, code: -1, surface: "timeout", causes: []error{context.DeadlineExceeded}},
		{name: "limit_before_timeout", facts: commandResult{exitKnown: true, cleanup: cleanupConfirmed}, limit: true, timeout: true, result: receipt.ResultFail, surface: "output_limit", causes: []error{ErrSurfaceOutput, context.DeadlineExceeded}},
		{name: "parent_limit_timeout_uncertain", facts: commandResult{exitKnown: true, err: fault, cleanup: cleanupUncertain}, parent: context.Canceled, limit: true, timeout: true, result: receipt.ResultCancelled, code: -1, input: "owner_lost", surface: "cancelled", causes: []error{ErrInterrupted, ErrSurfaceOutput, context.DeadlineExceeded, ErrRecovery, fault}},
		{name: "parent_deadline", facts: commandResult{exitKnown: true, cleanup: cleanupConfirmed}, parent: context.DeadlineExceeded, result: receipt.ResultCancelled, code: -1, surface: "cancelled", causes: []error{ErrInterrupted, context.DeadlineExceeded}},
		{name: "uncertain_limit", facts: commandResult{exitKnown: true, cleanup: cleanupUncertain}, limit: true, result: receipt.ResultFail, input: "owner_lost", surface: "output_limit", causes: []error{ErrRecovery, ErrSurfaceOutput}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := decideCompletion(tc.facts, tc.parent, tc.limit, tc.timeout)
			if d.result != tc.result || d.exitCode != tc.code || d.inputReason != tc.input || d.surfaceReason != tc.surface {
				t.Fatalf("decision: %+v", d)
			}
			if tc.name == "native_and_exit" && !strings.Contains(d.err.Error(), "command exited 7") {
				t.Fatal("nonzero shell exit erased by native failure")
			}
			for _, cause := range tc.causes {
				if !errors.Is(d.err, cause) {
					t.Errorf("missing cause %v: %v", cause, d.err)
				}
			}
		})
	}
	// The native adapter converts DWORD to int only on amd64; policy preserves it.
	if ^uint(0)>>63 != 0 {
		native := uint64(0xffffffff)
		high := int(native)
		d := decideCompletion(commandResult{exitKnown: true, exitCode: high, cleanup: cleanupConfirmed}, nil, false, false)
		if d.exitCode != high || d.result != receipt.ResultFail {
			t.Fatalf("truncated DWORD: %+v", d)
		}
	}
}
