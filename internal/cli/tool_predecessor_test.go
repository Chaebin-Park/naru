package cli

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/policy"
	"github.com/Chaebin-Park/naru/internal/receipt"
	"github.com/Chaebin-Park/naru/internal/status"
)

func toolStatusReport(t *testing.T, binary, root string, code int) status.Report {
	t.Helper()
	r := invokeContextCLI(t, binary, root, "dev", code, "status", "--json")
	var report status.Report
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil || len(report.Checks) != 1 || report.Satisfied != (code == 0) {
		t.Fatalf("actual binary status: %+v / %v / %+v", report, err, r)
	}
	return report
}

func toolIncompatible(t *testing.T, binary, root, reason string) status.CheckStatus {
	t.Helper()
	report := toolStatusReport(t, binary, root, 1)
	row := report.Checks[0]
	if row.State != status.Incompatible || row.Reason != reason || row.Receipt != nil {
		t.Fatalf("expected %s without legacy fallback: %+v", reason, row)
	}
	return row
}

func toolAuthority(t *testing.T, root string, paths ...string) func() {
	t.Helper()
	before := make([][]byte, len(paths))
	for i, path := range paths {
		before[i] = cliSymlinkRead(t, root, path)
	}
	return func() {
		t.Helper()
		for i, path := range paths {
			if !bytes.Equal(before[i], cliSymlinkRead(t, root, path)) {
				t.Fatalf("refusal changed authority %s", path)
			}
		}
	}
}

func toolCurrentRecord(t *testing.T, root string) receipt.Record {
	t.Helper()
	r, err := receipt.NewStateStore(root).Current("c")
	if err != nil || r == nil {
		t.Fatalf("valid current execution record required: %+v %v", r, err)
	}
	return *r
}

func toolOldReadable(t *testing.T, root, mode string) {
	t.Helper()
	without := ""
	if mode == "combined" {
		without = "    bind: " + cliSymlinkBinding + "\n"
	}
	write(t, root, ".naru/config.yaml", strings.Replace(cliToolConfig(mode), "    bind: "+cliToolBinding(mode)+"\n", without, 1))
}

func TestToolArtifactBindingPredecessor(t *testing.T) {
	old := buildToolPredecessor(t)
	current := buildContextCLI(t)
	info, err := buildinfo.ReadFile(current)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("current_binary_sha256=%s build_information=%s", toolBinaryHash(t, current), info)
	t.Run("parser_rejection", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			r := invokeContextCLI(t, old, root, "", 64, "check")
			if !strings.Contains(r.stderr, "bind") || !strings.Contains(r.stderr, "unknown") {
				t.Fatalf("old parser rejected for an unrelated reason: %+v", r)
			}
			for _, path := range []string{"invoked", ".naru/state/checks/c.json"} {
				if _, err := os.Lstat(filepath.Join(root, path)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("parser refusal created %s: %v", path, err)
				}
			}
			invokeContextCLI(t, current, root, "", 0, "check")
			cliToolStatus(t, current, root, status.Pass)
		})
	})
	t.Run("unknown_policy_old_readable_config", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			invokeContextCLI(t, current, root, "", 0, "check")
			if r := toolCurrentRecord(t, root); r.Inputs.Policy != receipt.ToolFilesPolicy {
				t.Fatal("fixture is not an actual successful tool-policy execution")
			}
			toolOldReadable(t, root, mode)
			// This is independent parser acceptance, before testing record rejection.
			invokeContextCLI(t, old, root, "", 0, "inputs", "--json", "c")
			unchanged := toolAuthority(t, root, ".naru/state/checks/c.json", "invoked")
			toolIncompatible(t, old, root, "unsupported_contract")
			invokeContextCLI(t, old, root, "", 70, "check")
			unchanged()
		})
	})
	t.Run("legacy_bait_no_fallback", func(t *testing.T) {
		root := cliToolProject(t, "tools_only")
		toolOldReadable(t, root, "tools_only")
		invokeContextCLI(t, old, root, "", 0, "check")
		r := toolCurrentRecord(t, root)
		legacy := receipt.Receipt{Schema: receipt.Schema, Check: r.Check, Command: r.Execution.Command,
			InputsHash: r.Inputs.Before.Hash, FileCount: r.Inputs.Before.FileCount, FileSource: r.Inputs.Before.FileSource,
			Result: *r.Execution.Result, ExitCode: *r.Execution.ExitCode, Evidence: r.Provenance.Kind,
			StartedAt: r.StartedAt, FinishedAt: *r.FinishedAt, DurationMS: *r.Execution.DurationMS,
			LogPath: r.Execution.LogPath, NaruVersion: r.Execution.NaruVersion}
		if err := receipt.NewStore(root).Put(legacy); err != nil {
			t.Fatal(err)
		}
		legacyBytes := cliSymlinkRead(t, root, ".naru/receipts/c.json")
		if decoded, err := receipt.DecodeLegacy(legacyBytes, "c"); err != nil || decoded.InputsHash != r.Inputs.Before.Hash {
			t.Fatalf("invalid legacy bait: %+v %v", decoded, err)
		}
		if err := os.Remove(filepath.Join(root, ".naru/state/checks/c.json")); err != nil {
			t.Fatal(err)
		}
		read := toolStatusReport(t, old, root, 1).Checks[0]
		// Schema 1 remains readable but cannot satisfy before/after policy. Its
		// independent readability, not a false legacy pass, establishes valid bait.
		if read.Reason != "policy_mismatch" || read.State != status.Incompatible || read.Receipt == nil || read.Receipt.Result != "pass" || read.Receipt.InputsHash != legacy.InputsHash || read.Record != nil {
			t.Fatalf("actual predecessor did not read valid legacy bait: %+v", read)
		}
		if err := receipt.NewStateStore(root).Put(r); err != nil {
			t.Fatal(err)
		}
		write(t, root, ".naru/config.yaml", cliToolConfig("tools_only"))
		invokeContextCLI(t, current, root, "", 0, "check")
		if toolCurrentRecord(t, root).Inputs.Policy != receipt.ToolFilesPolicy {
			t.Fatal("missing actual new-policy record")
		}
		toolOldReadable(t, root, "tools_only")
		unchanged := toolAuthority(t, root, ".naru/state/checks/c.json", ".naru/receipts/c.json", "invoked")
		toolIncompatible(t, old, root, "unsupported_contract")
		invokeContextCLI(t, old, root, "", 70, "check")
		unchanged()
	})
	t.Run("known_wrong_policy_matching_hash", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			invokeContextCLI(t, current, root, "", 0, "check")
			original := toolCurrentRecord(t, root)
			for _, wrong := range []string{receipt.InputPolicy, receipt.PublicContextPolicy, receipt.SymlinkFilesPolicy} {
				r := original
				r.Inputs.Policy = wrong
				if err := receipt.NewStateStore(root).Put(r); err != nil {
					t.Fatal(err)
				}
				unchanged := toolAuthority(t, root, ".naru/state/checks/c.json", "invoked")
				row := toolIncompatible(t, current, root, "policy_mismatch")
				if row.Record == nil || row.Record.Inputs.Before != original.Inputs.Before || row.Record.Inputs.After == nil || *row.Record.Inputs.After != *original.Inputs.After {
					t.Fatal("fixture did not preserve matching before/after hashes")
				}
				invokeContextCLI(t, current, root, "", 2, "gate", "stop")
				invokeContextCLI(t, current, root, "", 1, "gate", "pre-push")
				unchanged()
			}
		})
	})
	t.Run("remove_tools_policy_mismatch", func(t *testing.T) {
		cliToolModes(t, func(t *testing.T, mode string) {
			root := cliToolProject(t, mode)
			invokeContextCLI(t, current, root, "", 0, "check")
			toolOldReadable(t, root, mode)
			unchanged := toolAuthority(t, root, ".naru/state/checks/c.json", "invoked")
			toolIncompatible(t, current, root, "policy_mismatch")
			unchanged()
		})
	})
	for _, control := range []struct{ name, binding, policy string }{
		{"default_control", "", receipt.InputPolicy},
		{"public_context_control", cliBinding, receipt.PublicContextPolicy},
		{"symlink_control", cliSymlinkBinding, receipt.SymlinkFilesPolicy},
	} {
		t.Run(control.name, func(t *testing.T) {
			root := cliToolProject(t, "tools_only")
			binding := ""
			if control.binding != "" {
				binding = "    bind: " + control.binding + "\n"
			}
			write(t, root, ".naru/config.yaml", strings.Replace(cliToolConfig("tools_only"), "    bind: "+cliToolBinding("tools_only")+"\n", binding, 1))
			invokeContextCLI(t, old, root, "dev", 0, "check")
			before := toolStatusReport(t, current, root, 0).Checks[0]
			invokeContextCLI(t, current, root, "dev", 0, "check")
			after := toolStatusReport(t, old, root, 0).Checks[0]
			if before.Record == nil || after.Record == nil || before.Record.Inputs.Policy != control.policy || after.Record.Inputs.Policy != control.policy || before.Record.Inputs.Before != after.Record.Inputs.Before || *before.Record.Inputs.After != *after.Record.Inputs.After {
				t.Fatalf("old/new compatibility changed: before=%+v after=%+v", before, after)
			}
		})
	}
	t.Run("baseline_downgrade", func(t *testing.T) {
		root := cliToolProject(t, "tools_only")
		definition := cliToolConfig("tools_only") + cliToolSurface("tools_only")
		write(t, root, ".naru/config.yaml", definition)
		write(t, root, "output.json", `{"schema":1,"items":[]}`)
		invokeContextCLI(t, current, root, "", 0, "baseline", "extract", "api")
		preview, err := baseline.Diff(root, "api")
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			if _, err := baseline.Approve(context.Background(), root, "api", *preview, "reviewer", "synthetic fixture"); err != nil {
				t.Fatal(err)
			}
		} else {
			toolTerminal(t, current, root, 0, "reviewer\nsynthetic fixture\napprove empty "+preview.NewDigest+"\n", nil, "baseline", "approve", "api")
		}
		invokeContextCLI(t, current, root, "", 0, "baseline", "diff", "--json", "api")
		unchanged := toolAuthority(t, root, ".naru/baselines/api.json", ".naru/state/surfaces/api.json", "extracted")
		write(t, root, ".naru/config.yaml", strings.ReplaceAll(definition, "    bind: "+cliToolBinding("tools_only")+"\n", ""))
		r := invokeContextCLI(t, old, root, "", 1, "baseline", "diff", "--json", "api")
		if !strings.Contains(r.stderr, baseline.ErrStale.Error()) {
			t.Fatalf("old baseline inspection did not reach source validation: %+v", r)
		}
		toolDowngradeApproval(t, old, root, "baseline", "approve", "api")
		unchanged()
	})
	t.Run("policy_downgrade", func(t *testing.T) {
		root := cliToolPolicyProject(t, "tools_only")
		invokeContextCLI(t, current, root, "", 1, "policy", "check")
		preview, err := policy.Preview(root, "bootstrap")
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			if _, err := policy.Approve(root, *preview, "reviewer", "synthetic fixture", context.Background()); err != nil {
				t.Fatal(err)
			}
		} else {
			toolTerminal(t, current, root, 0, "reviewer\nsynthetic fixture\nbootstrap "+preview.Report.CandidateDigest+"\n", nil, "policy", "bootstrap")
		}
		write(t, root, "findings.json", policyFixtureOutput(t, false))
		invokeContextCLI(t, current, root, "", 0, "policy", "check")
		invokeContextCLI(t, current, root, "", 0, "check")
		toolStatusReport(t, current, root, 0)
		unchanged := toolAuthority(t, root, ".naru/policy-baseline.json", ".naru/state/policy/candidate.json", ".naru/state/surfaces/findings.json")
		definition := string(cliSymlinkRead(t, root, ".naru/config.yaml"))
		write(t, root, ".naru/config.yaml", strings.ReplaceAll(definition, "    bind: "+cliToolBinding("tools_only")+"\n", ""))
		report := toolStatusReport(t, old, root, 1)
		if report.Policy == nil || report.Policy.State != "stale" {
			t.Fatalf("old policy inspection did not reject source: %+v", report)
		}
		toolDowngradeApproval(t, old, root, "policy", "approve")
		unchanged()
	})
	t.Run("consumer_parity", func(t *testing.T) {
		root := cliToolProject(t, "tools_only")
		invokeContextCLI(t, current, root, "", 0, "check")
		toolOldReadable(t, root, "tools_only")
		unchanged := toolAuthority(t, root, ".naru/state/checks/c.json", "invoked")
		for _, binary := range []string{old, current} {
			reason := "unsupported_contract"
			if binary == current {
				reason = "policy_mismatch"
			}
			toolIncompatible(t, binary, root, reason)
			for _, args := range [][]string{{"status"}, {"status", "--markdown"}} {
				r := invokeContextCLI(t, binary, root, "", 1, args...)
				if !strings.Contains(strings.ToLower(r.stdout), "incompatible") {
					t.Fatalf("consumer disagreement: %+v", r)
				}
			}
			invokeContextCLI(t, binary, root, "", 2, "gate", "stop")
			invokeContextCLI(t, binary, root, "", 1, "gate", "pre-push")
		}
		unchanged()
	})
}

func cliToolPolicyProject(t *testing.T, mode string) string {
	t.Helper()
	root := cliToolProject(t, mode)
	definition := strings.Replace(policyFixtureConfig, "inputs: [findings.json]\n    extractor_version", "inputs: [findings.json, input.txt]\n    bind: "+cliToolBinding(mode)+"\n    extractor_version", 1)
	definition += "mode_policy: {m: true}\n"
	write(t, root, ".naru/config.yaml", definition)
	write(t, root, ".naru/policy.yml", policyIndexFixture)
	for rel, text := range map[string]string{"adapter.sh": "cat findings.json\n", "rules.json": "{}", "rationale.md": "fixture", "fixtures/pass/input.txt": "pass", "fixtures/fail/input.txt": "fail"} {
		write(t, root, rel, text)
	}
	write(t, root, "findings.json", policyFixtureOutput(t, true))
	return root
}

func toolDowngradeApproval(t *testing.T, binary, root string, args ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		r := invokeContextCLI(t, binary, root, "", 64, args...)
		if !strings.Contains(r.stderr, "requires terminal") {
			t.Fatalf("Windows terminal guard changed: %+v", r)
		}
		t.Log("Windows CLI terminal refusal is separate from the executed source inspection and API reinspection tests")
		return
	}
	r := toolTerminal(t, binary, root, 1, "", nil, args...)
	expected := baseline.ErrStale.Error()
	if args[0] == "policy" {
		expected = policy.ErrStale.Error()
	}
	if strings.Contains(r, "requires terminal") || !strings.Contains(r, expected) || strings.Contains(r, "Reviewer (self-reported):") {
		t.Fatalf("downgrade refusal did not reach source validation before prompting: %s", r)
	}
}
