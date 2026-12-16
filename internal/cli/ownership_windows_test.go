//go:build windows && amd64

package cli

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/receipt"
)

const ownershipPredecessor = "ce08ea08e0ca0225820ad89c5402821cc45a2762"

func TestWindowsOwnershipFreshCLI(t *testing.T) {
	binary := buildContextCLI(t)
	for _, name := range []string{"confirmed_cancel_retry", "confirmed_timeout_retry", "confirmed_incomplete_retry", "confirmed_error_retry", "uncertain_retry_blocked", "controller_death_retry_blocked", "history_preserved", "same_check_exclusion", "predecessor_reason_rejection", "new_reason_retry", "stop_decision", "prepush_decision"} {
		t.Run(name, func(t *testing.T) {
			switch name {
			case "predecessor_reason_rejection":
				ownershipPredecessorCase(t, binary)
			case "new_reason_retry", "stop_decision", "prepush_decision":
				ownershipReasonCase(t, binary, name)
			default:
				for _, kind := range []string{"check", "extractor"} {
					ownershipLifecycle(t, binary, kind, name)
				}
			}
		})
	}
}
func ownershipLifecycle(t *testing.T, binary, kind, name string) {
	t.Helper()
	root := ownershipRoot(t, binary, kind)
	first := ownershipRecord(t, root)
	oldBytes := ownershipRead(t, root, ".naru/state/checks/c.json")
	var approved []byte
	if kind == "extractor" {
		approved = ownershipRead(t, root, ".naru/baselines/api.json")
	}
	switch name {
	case "confirmed_cancel_retry":
		ownershipConsoleCase(t, binary, root, kind)
	case "confirmed_error_retry":
		// LookPath accepts an existing .exe; CreateProcess must reject its invalid
		// image. This exercises a real native creation error without any backdoor.
		bin := t.TempDir()
		write(t, bin, "sh.exe", "not a PE executable")
		ownershipStart(t, binary, root, []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, ownershipArgs(kind)...).wait(t, 1)
		if kind == "check" {
			r := ownershipRecord(t, root)
			if *r.Execution.Result != receipt.ResultError || *r.Execution.ExitCode != -1 {
				t.Fatalf("creation failure: %+v", r)
			}
		} else {
			s := ownershipCandidate(t, root)
			if s.Phase != "failed" || s.Reason != "extractor_failed" {
				t.Fatalf("creation failure candidate: %+v", s)
			}
		}
	case "uncertain_retry_blocked":
		// The runner family independently proves actual native uncertainty. Here
		// arrange its durable state from an actual success to isolate fresh-process
		// retry policy; do not infer process disposal from these planted fields.
		if kind == "check" {
			r := *first
			reason := "owner_lost"
			r.Inputs.Validity, r.Inputs.After, r.Inputs.Reason = receipt.InputsUnreadable, nil, &reason
			ownershipCheck(t, receipt.NewStateStore(root).Put(r))
		} else {
			ownershipCheck(t, (baseline.Store{Root: root}).Put(baseline.State{Schema: 1, SurfaceID: "api", Phase: "recovery", Reason: "owner_lost"}))
		}
		path := ".naru/state/checks/c.json"
		if kind == "extractor" {
			path = ".naru/state/surfaces/api.json"
		}
		before := ownershipRead(t, root, path)
		r := ownershipInvoke(t, binary, root, 1, ownershipArgs(kind)...)
		if !strings.Contains(r.stderr, "manual recovery") || !bytes.Equal(before, ownershipRead(t, root, path)) {
			t.Fatalf("uncertain retry altered authority: %+v", r)
		}
		// This fixture planted the recovery state after all processes exited.
		// Preserve the exact record outside current state before the fresh retry.
		const saved = "saved-recovery.json"
		ownershipCheck(t, os.Rename(filepath.Join(root, path), filepath.Join(root, saved)))
		ownershipRetry(t, binary, root, kind)
		if !bytes.Equal(before, ownershipRead(t, root, saved)) {
			t.Fatal("manual recovery changed the preserved record")
		}
		return
	case "history_preserved":
		ownershipConfig(t, root, kind, "exit 7", "30s")
		ownershipInvoke(t, binary, root, 1, ownershipArgs(kind)...)
	default:
		timeout := "30s"
		if name == "confirmed_timeout_retry" {
			timeout = "10s"
		}
		command := ownershipQuote(ownershipFixtureArgs("root", root, "", time.Now().Add(2*time.Minute)))
		ownershipConfig(t, root, kind, command, timeout)
		unrelated := ownershipUnrelated(t, root)
		p := ownershipStart(t, binary, root, nil, ownershipArgs(kind)...)
		witnesses := ownershipWitnesses(t, root)
		switch name {
		case "same_check_exclusion":
			path := ".naru/state/checks/c.json"
			if kind == "extractor" {
				path = ".naru/state/surfaces/api.json"
			}
			authority := ownershipRead(t, root, path)
			ownershipInvoke(t, binary, root, 1, ownershipArgs(kind)...)
			if !bytes.Equal(authority, ownershipRead(t, root, path)) {
				t.Fatal("second CLI changed first owner")
			}
			for _, h := range witnesses {
				ownershipCheck(t, ownershipAlive(h))
			}
			ownershipCheck(t, ownershipSignal(root, "exit-root"))
			ownershipCheck(t, ownershipSignal(root, "release-tree"))
			p.wait(t, 0)
		case "controller_death_retry_blocked":
			for _, h := range witnesses {
				ownershipCheck(t, ownershipAlive(h))
			}
			started := time.Now()
			ownershipCheck(t, p.cmd.Process.Kill())
			if result := p.wait(t, -1); result.code == 0 {
				t.Fatal("intentionally killed CLI reported successful exit")
			}
			// One protected deadline, no release files or fallback cleanup until proof.
			deadline := started.Add(ownershipObserve)
			for _, h := range witnesses {
				ownershipCheck(t, ownershipDead(h, deadline))
			}
			ownershipCheck(t, ownershipAlive(unrelated))
			if time.Since(started) > ownershipObserve {
				t.Fatal("controller-death proof exceeded protected window")
			}
			ownershipInvoke(t, binary, root, 1, ownershipArgs(kind)...)
			if kind == "check" {
				if ownershipRecord(t, root).Phase != receipt.PhaseRunning {
					t.Fatal("abandoned record was repaired")
				}
			} else {
				if ownershipCandidate(t, root).Phase != "running" {
					t.Fatal("abandoned candidate was repaired")
				}
			}
			return
		case "confirmed_incomplete_retry":
			ownershipCheck(t, ownershipSignal(root, "exit-root"))
			p.wait(t, 1)
		case "confirmed_timeout_retry":
			p.wait(t, 1)
		default:
			t.Fatalf("unknown lifecycle case %s", name)
		}
		ownershipAssertDead(t, witnesses)
		ownershipCheck(t, ownershipAlive(unrelated))
	}
	if kind == "check" {
		r := ownershipRecord(t, root)
		want := ""
		switch name {
		case "confirmed_cancel_retry":
			want = receipt.ResultCancelled
		case "confirmed_timeout_retry":
			want = receipt.ResultTimeout
		case "history_preserved":
			want = receipt.ResultFail
		}
		if want != "" && *r.Execution.Result != want {
			t.Fatalf("terminal result: %+v", r)
		}
		if name == "confirmed_incomplete_retry" && (r.Inputs.After != nil || r.Inputs.Reason == nil || *r.Inputs.Reason != "process_incomplete") {
			t.Fatalf("incomplete receipt: %+v", r)
		}
		if r.Phase != receipt.PhaseTerminal || (r.Inputs.Reason != nil && *r.Inputs.Reason == "owner_lost") {
			t.Fatal("confirmed cleanup left recovery authority")
		}
		archived := ownershipRead(t, root, ".naru/state/history/c/"+first.RunID+".json")
		if !bytes.Equal(archived, oldBytes) {
			t.Fatal("prior success history changed")
		}
	} else {
		s := ownershipCandidate(t, root)
		reason := ""
		switch name {
		case "confirmed_cancel_retry":
			reason = "cancelled"
		case "confirmed_timeout_retry":
			reason = "timeout"
		case "confirmed_incomplete_retry":
			reason = "process_incomplete"
		case "confirmed_error_retry", "history_preserved":
			reason = "extractor_failed"
		}
		if reason != "" && (s.Phase != "failed" || s.Reason != reason || s.Snapshot != nil) {
			t.Fatalf("terminal candidate: %+v", s)
		}
		if !bytes.Equal(approved, ownershipRead(t, root, ".naru/baselines/api.json")) {
			t.Fatal("failed extraction changed approved bytes")
		}
	}
	// Successful confirmed cleanup permits a fresh real execution without moving
	// or deleting current authority; the product archives it itself.
	ownershipRetry(t, binary, root, kind)
}

func ownershipRetry(t *testing.T, binary, root, kind string) {
	t.Helper()
	ownershipConfig(t, root, kind, "printf '{\"schema\":1,\"items\":[]}'", "30s")
	ownershipInvoke(t, binary, root, 0, ownershipArgs(kind)...)
	if kind == "check" {
		ownershipInvoke(t, binary, root, 0, "status", "--json")
	} else {
		if ownershipCandidate(t, root).Phase != "ready" {
			t.Fatal("fresh extractor did not become ready")
		}
	}
}

func ownershipPlantReason(t *testing.T, binary string) (string, *receipt.Record) {
	t.Helper()
	root := ownershipRoot(t, binary, "check")
	r := ownershipRecord(t, root)
	legacy := receipt.Receipt{Schema: 1, Check: r.Check, Command: r.Execution.Command, InputsHash: r.Inputs.Before.Hash, FileCount: r.Inputs.Before.FileCount, FileSource: r.Inputs.Before.FileSource, Result: receipt.ResultPass, Evidence: receipt.EvidenceLocal, StartedAt: r.StartedAt, FinishedAt: *r.FinishedAt, ExitCode: 0, DurationMS: *r.Execution.DurationMS, LogPath: r.Execution.LogPath, NaruVersion: "fixture-legacy"}
	ownershipCheck(t, receipt.NewStore(root).Put(legacy))
	if _, err := receipt.DecodeLegacy(ownershipRead(t, root, ".naru/receipts/c.json"), "c"); err != nil {
		t.Fatal(err)
	}
	return root, r
}
func ownershipSetIncomplete(t *testing.T, root string, r *receipt.Record) {
	t.Helper()
	reason := "process_incomplete"
	r.Inputs.Validity, r.Inputs.After, r.Inputs.Reason = receipt.InputsUnreadable, nil, &reason
	ownershipCheck(t, receipt.NewStateStore(root).Put(*r))
}
func ownershipReasonCase(t *testing.T, binary, name string) {
	t.Helper()
	root, r := ownershipPlantReason(t, binary)
	ownershipSetIncomplete(t, root, r)
	before := ownershipRead(t, root, ".naru/state/checks/c.json")
	ownershipNonpassing(t, binary, root, "process_incomplete")
	switch name {
	case "stop_decision":
		ownershipInvoke(t, binary, root, 2, "gate", "stop")
	case "prepush_decision":
		ownershipInvoke(t, binary, root, 1, "gate", "pre-push")
	}
	if !bytes.Equal(before, ownershipRead(t, root, ".naru/state/checks/c.json")) {
		t.Fatal("decision mutated authority")
	}
	if name == "new_reason_retry" {
		ownershipInvoke(t, binary, root, 0, "check")
		ownershipInvoke(t, binary, root, 0, "status", "--json")
	}
}
func ownershipPredecessorCase(t *testing.T, binary string) {
	t.Helper()
	old := os.Getenv("NARU_W2_PREDECESSOR_BINARY")
	if old == "" || !filepath.IsAbs(old) || os.Getenv("NARU_W2_PREDECESSOR_SOURCE") != ownershipPredecessor {
		t.Fatal("native acceptance requires the absolute immediate-pre-W2 binary and expected source")
	}
	info, err := buildinfo.ReadFile(old)
	ownershipCheck(t, err)
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	if settings["vcs.revision"] != ownershipPredecessor || settings["vcs.modified"] != "false" || settings["GOOS"] != "windows" || settings["GOARCH"] != "amd64" {
		t.Fatalf("unexpected predecessor build identity: %+v", settings)
	}
	for _, path := range []string{old, binary} {
		data, err := os.ReadFile(path) // #nosec G304 G703 -- Read the test-built binary and identity-checked pinned predecessor solely to record their digests.
		ownershipCheck(t, err)
		t.Logf("executable %s SHA256=%x", filepath.Base(path), sha256.Sum256(data))
	}
	t.Logf("predecessor source=%s", ownershipPredecessor)
	root, r := ownershipPlantReason(t, binary)
	ownershipInvoke(t, old, root, 0, "status", "--json")
	if r.Inputs.Policy != receipt.InputPolicy {
		t.Fatal("compatibility fixture is not unbound")
	}
	ownershipSetIncomplete(t, root, r)
	current := ownershipRead(t, root, ".naru/state/checks/c.json")
	oldResult := ownershipInvoke(t, old, root, 1, "status", "--json")
	var report struct {
		Satisfied bool                             `json:"satisfied"`
		Checks    []struct{ State, Reason string } `json:"checks"`
	}
	ownershipCheck(t, json.Unmarshal([]byte(oldResult.stdout), &report))
	if report.Satisfied || len(report.Checks) != 1 || report.Checks[0].State != "invalid" || report.Checks[0].Reason != "invalid_receipt" || strings.Contains(oldResult.stdout, "unsupported_contract") {
		t.Fatalf("reason rejection masked: %+v", oldResult)
	}
	ownershipNonpassing(t, binary, root, "process_incomplete")
	if !bytes.Equal(current, ownershipRead(t, root, ".naru/state/checks/c.json")) {
		t.Fatal("old/new read moved authority")
	}
	ownershipInvoke(t, binary, root, 0, "check")
	ownershipInvoke(t, binary, root, 0, "status", "--json")
}
