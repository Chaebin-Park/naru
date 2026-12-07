//go:build windows && amd64

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/receipt"
)

func TestWindowsCleanupBeforeObservation(t *testing.T) {
	for _, kind := range []string{"check", "extractor"} {
		for _, name := range []string{"cleanup_precedes_after", "incomplete_skips_after", "uncertain_skips_after", "descendant_mutates_declared_input", "cancel_during_after_success", "cancel_during_after_failure", "cancel_after_publication"} {
			t.Run(kind+"/"+name, func(t *testing.T) { productObservation(t, kind, name) })
		}
	}
}
func productObservation(t *testing.T, kind, name string) {
	t.Helper()
	h := productNew(t, kind)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	release, unblock := productBarrier(t)
	observed := false
	failure := errors.New("injected after-observation failure")
	var witnesses []syscall.Handle
	hook := func(observe func() error) error {
		observed = true
		if h.raw.Cleanup != windowsCleanupConfirmed || h.raw.ProcessIncomplete {
			t.Error("after observation preceded cleanup proof")
		}
		for _, handle := range witnesses {
			if err := jobWait(handle, time.Now()); err != nil {
				t.Error("retained descendant alive at observation", err)
			}
		}
		close(entered)
		if strings.HasPrefix(name, "cancel_during_after") {
			if err := productPause(release); err != nil {
				return err
			}
		}
		err := observe()
		if name == "cancel_during_after_failure" {
			err = errors.Join(err, failure)
		}
		return err
	}
	h.opt.observeAfter = hook
	h.extract.observeAfter = hook
	tree := !strings.HasPrefix(name, "cancel_")
	var shell <-chan struct{}
	arm := make(chan struct{})
	if tree {
		mode := "closed_output"
		if name == "descendant_mutates_declared_input" {
			mode += "/mutate"
		}
		h.command(productCommand(h.root, "tree-root", mode), "30s", "")
		h.native = func(l *windowsLauncher) {
			shell = launcherShellSignal(l)
			if name == "uncertain_skips_after" {
				active := l.calls.active
				injected := false
				l.calls.active = func(handle syscall.Handle) (uint32, error) {
					n, err := active(handle)
					select {
					case <-arm:
						if !injected {
							injected = true
							return n, errors.Join(err, errLauncherInjected)
						}
					default:
					}
					return n, err
				}
			}
		}
	}
	// Synchronize witness publication before the observation callback reads them.
	treeReleased, releaseTreeBarrier := productBarrier(t)
	if tree {
		original := hook
		hook = func(observe func() error) error {
			if err := productPause(treeReleased); err != nil {
				return err
			}
			return original(observe)
		}
		h.opt.observeAfter = hook
		h.extract.observeAfter = hook
	}
	h.start(ctx)
	if tree {
		witnesses = h.tree(name)
		releaseTreeBarrier()
		if name == "uncertain_skips_after" {
			close(arm)
		} else {
			jobRequire(t, jobWrite(h.root, "exit-root", true))
			productWaitSignal(t, shell)
			if name != "incomplete_skips_after" {
				jobRequire(t, jobWrite(h.root, "release-tree", true))
			}
		}
	} else if strings.HasPrefix(name, "cancel_during_after") {
		productWaitSignal(t, entered)
		cancel()
		unblock()
	}
	got := h.await()
	if tree {
		launcherObserveDead(t, witnesses, time.Now().Add(time.Second))
	}
	skipped := name == "incomplete_skips_after" || name == "uncertain_skips_after"
	if observed == skipped {
		t.Fatalf("observation eligibility: observed=%t case=%s", observed, name)
	}
	if name == "cancel_after_publication" {
		var before []byte
		path := ".naru/state/checks/c.json"
		if kind == "extractor" {
			path = ".naru/state/surfaces/api.json"
		}
		before = observationRead(t, h.root, path)
		cancel()
		after := observationRead(t, h.root, path)
		if string(before) != string(after) || got.err != nil {
			t.Fatal("post-publication cancellation rewrote evidence")
		}
	}
	if strings.HasPrefix(name, "cancel_during_after") {
		if !errors.Is(got.err, ErrInterrupted) {
			t.Fatalf("cancellation lost: %v", got.err)
		}
		if strings.HasSuffix(name, "failure") && !errors.Is(got.err, failure) {
			t.Fatal("after error lost")
		}
	}
	if kind == "check" {
		r := h.record()
		if strings.HasPrefix(name, "cancel_during_after") && *r.Execution.Result != receipt.ResultCancelled {
			t.Fatalf("cancelled after observation published pass: %+v", r)
		}
		switch name {
		case "incomplete_skips_after":
			if r.Inputs.After != nil || *r.Inputs.Reason != "process_incomplete" {
				t.Fatal("incomplete observed inputs")
			}
		case "uncertain_skips_after":
			if r.Inputs.After != nil || *r.Inputs.Reason != "owner_lost" {
				t.Fatal("uncertain observed inputs")
			}
		case "descendant_mutates_declared_input":
			if r.Inputs.Validity != receipt.InputsChanged || string(observationRead(t, h.root, "in.txt")) != "changed by retained grandchild" {
				t.Fatalf("descendant mutation not observed: %+v", r)
			}
		case "cleanup_precedes_after", "cancel_after_publication":
			if r.Inputs.Validity != receipt.InputsMatched || *r.Execution.Result != receipt.ResultPass {
				t.Fatal("natural completion not eligible")
			}
		}
	} else {
		s := h.candidate()
		want := ""
		phase := "failed"
		switch name {
		case "incomplete_skips_after":
			want = "process_incomplete"
		case "uncertain_skips_after":
			want = "owner_lost"
			phase = "recovery"
		case "descendant_mutates_declared_input":
			want = "input_changed"
		case "cancel_during_after_success", "cancel_during_after_failure":
			want = "cancelled"
		}
		if want == "" {
			if s.Phase != "ready" || got.err != nil || got.snapshot == nil {
				t.Fatalf("ready: %+v %v", s, got.err)
			}
		} else if s.Phase != phase || s.Reason != want || s.Snapshot != nil || got.snapshot != nil || got.err == nil {
			t.Fatalf("nonready: %+v %v", s, got.err)
		}
	}
}
func productCandidateBytes(t *testing.T, root string) []byte {
	t.Helper()
	s, err := (baseline.Store{Root: root}).Current("api")
	jobRequire(t, err)
	b, err := json.Marshal(s)
	jobRequire(t, err)
	return b
}

func TestWindowsOwnershipLaunchSnapshot(t *testing.T) {
	for _, kind := range []string{"check", "extractor"} {
		for _, name := range []string{"captured_child_fresh_after", "allowed_context_change", "rejected_context_change", "policy_transition/add", "policy_transition/remove", "policy_transition/change", "policy_transition/invalid"} {
			t.Run(kind+"/"+name, func(t *testing.T) { productSnapshot(t, kind, name) })
		}
	}
}
func productSnapshot(t *testing.T, kind, name string) {
	t.Helper()
	t.Setenv("BUILD_MODE", "dev")
	t.Setenv("NARU_BINDING_LAUNCH_CHILD", "1")
	h := productNew(t, kind)
	before, after := contextBinding, contextBinding
	value := "dev"
	switch name {
	case "allowed_context_change":
		value = "prod"
	case "rejected_context_change":
		value = "rejected-private-canary"
	case "policy_transition/add":
		before = ""
	case "policy_transition/remove":
		after = ""
	case "policy_transition/change":
		after = strings.Replace(contextBinding, "[dev, prod]", "[dev, prod, next]", 1)
	case "policy_transition/invalid":
		after = "null"
	}
	command := contextChildCommand()
	h.command(command, "30s", before)
	var starting fileset.Digest
	var err error
	if kind == "check" {
		starting, err = observation.Check(h.root, h.cfg, "c", observation.Local, nil)
	} else {
		starting, err = observation.Surface(h.root, h.cfg, "api", nil)
	}
	jobRequire(t, err)
	h.native = func(l *windowsLauncher) {
		// Capture and shell lookup already happened. Mutate ambient context before
		// native creation, while retaining the explicit captured launch environment.
		t.Setenv("BUILD_MODE", value)
		if after != before {
			data := string(observationRead(t, h.root, ".naru/config.yaml"))
			if before != "" {
				data = strings.Replace(data, "    bind: "+before+"\n", "", 1)
			}
			if after != "" {
				data += "    bind: " + after + "\n"
			}
			stateWrite(t, h.root, ".naru/config.yaml", data)
		}
	}
	h.start(context.Background())
	got := h.await()
	launcherNatural(t, h.raw, 0)
	var child map[string]struct {
		Value   string
		Present bool
	}
	jobRequire(t, json.Unmarshal(observationRead(t, h.root, "child-context.json"), &child))
	if child["BUILD_MODE"].Value != "dev" || !child["BUILD_MODE"].Present {
		t.Fatalf("child did not use capture: %+v", child)
	}
	same := name == "captured_child_fresh_after"
	if kind == "check" {
		r := h.record()
		policy := receipt.PublicContextPolicy
		if before == "" {
			policy = receipt.InputPolicy
		}
		validity := receipt.InputsChanged
		reason := "definition_changed"
		if same {
			validity = receipt.InputsMatched
			reason = ""
		}
		if name == "allowed_context_change" {
			reason = "inputs_changed"
		}
		if name == "rejected_context_change" {
			validity = receipt.InputsUnreadable
			reason = "context_env_value"
		}
		if name == "policy_transition/invalid" {
			validity = receipt.InputsUnreadable
			reason = "definition_unreadable"
		}
		if got.err != nil || *r.Execution.Result != receipt.ResultPass || r.Inputs.Policy != policy || r.Inputs.Validity != validity || r.Inputs.Before.Hash != starting.Hash {
			t.Fatalf("snapshot record: %+v %v", r, got.err)
		}
		if reason != "" && (r.Inputs.Reason == nil || *r.Inputs.Reason != reason) {
			t.Fatalf("fresh after reason: %+v", r.Inputs)
		}
	} else {
		s := h.candidate()
		if same {
			if got.err != nil || got.snapshot == nil || s.Phase != "ready" || got.snapshot.InputDigest != strings.TrimPrefix(starting.Hash, "sha256:") {
				t.Fatalf("same context: %+v %v", s, got.err)
			}
		} else if got.err == nil || got.snapshot != nil || s.Phase != "failed" || s.Snapshot != nil {
			t.Fatalf("changed context accepted: %+v %v", s, got.err)
		} else {
			reason := "input_changed"
			if name == "rejected_context_change" {
				reason = "input_error"
			}
			if name == "policy_transition/invalid" {
				reason = "definition_unreadable"
			}
			if s.Reason != reason {
				t.Fatalf("fresh after reason: %+v", s)
			}
		}
	}
	// Current context is freshly validated, including denied/invalid transitions.
	cfg, err := config.Load(h.root)
	if name == "policy_transition/invalid" {
		if err == nil {
			t.Fatal("invalid current definition accepted")
		}
	} else {
		jobRequire(t, err)
		if cfg == nil {
			t.Fatal("current config missing")
		}
		var current fileset.Digest
		if kind == "check" {
			current, err = observation.Check(h.root, cfg, "c", observation.Local, nil)
		} else {
			current, err = observation.Surface(h.root, cfg, "api", nil)
		}
		if name == "rejected_context_change" {
			if observation.ContextReason(err) != "context_env_value" {
				t.Fatalf("fresh current context was not rejected: %v", err)
			}
		} else {
			jobRequire(t, err)
			if kind == "check" {
				r := h.record()
				if r.Inputs.After == nil || r.Inputs.After.Hash != current.Hash {
					t.Fatal("after/current context disagreement")
				}
			} else if same {
				if got.snapshot.InputDigest != strings.TrimPrefix(current.Hash, "sha256:") {
					t.Fatal("snapshot/current context disagreement")
				}
			} else if current.Hash == starting.Hash {
				t.Fatal("current extraction context did not change")
			}
		}
	}
	if strings.Contains(string(productStateBytes(t, h)), "rejected-private-canary") {
		t.Fatal("private value persisted")
	}
}
func productStateBytes(t *testing.T, h *productHarness) []byte {
	t.Helper()
	if h.kind == "check" {
		return observationRead(t, h.root, ".naru/state/checks/c.json")
	}
	return productCandidateBytes(t, h.root)
}
