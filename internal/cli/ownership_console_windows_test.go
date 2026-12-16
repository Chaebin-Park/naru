//go:build windows && amd64

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/Chaebin-Park/naru/internal/receipt"
)

type ownershipConsoleSpec struct{ Binary, Kind string }

func TestWindowsGeneratedConsoleCancellation(t *testing.T) {
	binary := buildContextCLI(t)
	for _, kind := range []string{"check", "extractor"} {
		t.Run(kind, func(t *testing.T) {
			root := ownershipRoot(t, binary, kind)
			ownershipConsoleCase(t, binary, root, kind)
			ownershipRetry(t, binary, root, kind)
		})
	}
}
func ownershipConsoleCase(t *testing.T, binary, root, kind string) {
	t.Helper()
	// Never send a console event in a developer desktop session. Required native
	// acceptance runs remotely in CI; missing isolation is a failure, not a skip.
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_OS") != "Windows" {
		t.Fatal("generated console acceptance requires the remote headless Windows CI runner")
	}
	encoded, err := json.Marshal(ownershipConsoleSpec{binary, kind})
	ownershipCheck(t, err)
	deadline := time.Now().Add(2 * time.Minute)
	args := ownershipFixtureArgs("console-controller", root, string(encoded), deadline)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...) // #nosec G204 -- This test executable with a finite controller specification in a new remote CI test console.
	cmd.Dir = root
	// This test-only controller owns a fresh console. HideWindow controls its
	// startup visibility without touching any existing desktop/window/console.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x10, HideWindow: true} // CREATE_NEW_CONSOLE
	cmd.WaitDelay = 5 * time.Second
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("isolated generated-console controller: %v\n%s", err, output)
	}
	report := ownershipRead(t, root, "console-proof.json")
	var proof struct{ Delivered, DescendantsSignaled, UnrelatedAlive bool }
	ownershipCheck(t, json.Unmarshal(report, &proof))
	if !proof.Delivered || !proof.DescendantsSignaled || !proof.UnrelatedAlive {
		t.Fatalf("console proof incomplete: %s", report)
	}
	t.Logf("generated API delivery in disposable remote headless console: %s; actual keyboard evidence not claimed", report)
}
func ownershipConsoleController(t *testing.T, root, mode string, deadline time.Time, signals <-chan os.Signal) {
	t.Helper()
	var spec ownershipConsoleSpec
	ownershipCheck(t, json.Unmarshal([]byte(mode), &spec))
	var pids [64]uint32
	list := ownershipKernel.NewProc("GetConsoleProcessList")
	// Live bounded DWORD buffer for a synchronous console query.
	n, _, err := list.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids))) // #nosec G103 -- Live bounded DWORD array for synchronous GetConsoleProcessList; KeepAlive preserves its lifetime.
	runtime.KeepAlive(pids)
	if n != 1 || int64(pids[0]) != int64(os.Getpid()) {
		t.Fatalf("new console is not isolated: n=%d pids=%v error=%v", n, pids, err)
	}
	// Clear only this controller's inheritable ignore flag before launching the
	// actual CLI. The event handler installed by Go remains registered.
	normal, _, normalErr := ownershipKernel.NewProc("SetConsoleCtrlHandler").Call(0, 0)
	if normal == 0 {
		t.Fatalf("enable own console control delivery: %v", normalErr)
	}
	unrelated := ownershipUnrelated(t, root)
	command := ownershipQuote(ownershipFixtureArgs("root", root, "console", deadline))
	ownershipConfig(t, root, spec.Kind, command, "30s")
	p := ownershipStart(t, spec.Binary, root, nil, ownershipArgs(spec.Kind)...)
	witnesses := ownershipWitnesses(t, root)
	for _, h := range witnesses {
		ownershipCheck(t, ownershipAlive(h))
	}
	generate := ownershipKernel.NewProc("GenerateConsoleCtrlEvent")
	// CTRL_C_EVENT must use group zero. Only this disposable console receives it.
	ok, _, err := generate.Call(0, 0)
	if ok == 0 {
		t.Fatalf("GenerateConsoleCtrlEvent: %v", err)
	}
	select {
	case <-signals:
	case <-time.After(ownershipObserve):
		t.Fatal("controller did not observe generated console delivery")
	}
	p.wait(t, exitInterrupted)
	ownershipAssertDead(t, witnesses)
	ownershipCheck(t, ownershipAlive(unrelated))
	until := time.Now().Add(ownershipObserve)
	for {
		delivered, err := ownershipHas(root, "unrelated-signal")
		ownershipCheck(t, err)
		if delivered {
			break
		}
		if time.Now().After(until) {
			t.Fatal("unrelated fixture did not acknowledge real console event")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if spec.Kind == "check" {
		r := ownershipRecord(t, root)
		if r.Phase != receipt.PhaseTerminal || *r.Execution.Result != receipt.ResultCancelled || r.Inputs.Reason != nil {
			t.Fatalf("console check cancellation: %+v", r)
		}
	} else {
		s := ownershipCandidate(t, root)
		if s.Phase != "failed" || s.Reason != "cancelled" || s.Snapshot != nil {
			t.Fatalf("console extractor cancellation: %+v", s)
		}
	}
	// Record proof before any cooperative release or test-owned fallback cleanup.
	write(t, root, "console-proof.json", `{"Delivered":true,"DescendantsSignaled":true,"UnrelatedAlive":true}`)
	ownershipCheck(t, ownershipSignal(root, "release-unrelated"))
	ownershipCheck(t, ownershipDead(unrelated, time.Now().Add(ownershipObserve)))
	_, err = fmt.Fprintln(os.Stdout, "generated CTRL_C_EVENT observed; retained descendants signaled; unrelated process survived")
	ownershipCheck(t, err)
}
