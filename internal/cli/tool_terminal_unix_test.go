//go:build darwin || linux

package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/policy"
)

// This is the existing private two-binary protocol's bounded synthetic PTY.
// The Go callback runs only after the actual CLI has emitted its review prompt.
// No desktop application or real project approval is involved.
func toolTerminal(t *testing.T, binary, root string, want int, answers string, mutate func() error, args ...string) string {
	t.Helper()
	const script = `import errno, json, os, pty, select, subprocess, sys, time
master, slave = pty.openpty()
process = subprocess.Popen([sys.argv[1], *sys.argv[3:]], cwd=sys.argv[2], stdin=slave, stdout=slave, stderr=slave, start_new_session=True)
os.close(slave)
transcript = bytearray()
prompted = False
try:
    deadline = time.monotonic() + 30
    while True:
        if time.monotonic() >= deadline:
            raise TimeoutError('synthetic review terminal exceeded 30 seconds')
        ready, _, _ = select.select([master], [], [], .1)
        if ready:
            try:
                chunk = os.read(master, 65536)
            except OSError as error:
                if error.errno != errno.EIO:
                    raise
                break
            if not chunk:
                break
            transcript.extend(chunk)
            if not prompted and b'Reviewer (self-reported): ' in transcript:
                prompted = True
                print(json.dumps({'event': 'prompt'}), flush=True)
                answer = json.loads(sys.stdin.readline())
                os.write(master, answer.encode())
        elif process.poll() is not None:
            break
    code = process.wait(timeout=5)
    print(json.dumps({'event': 'result', 'code': code, 'transcript': transcript.decode(errors='replace'), 'prompted': prompted}), flush=True)
finally:
    if process.poll() is None:
        process.kill()
        process.wait(timeout=5)
    os.close(master)
`
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	argv := append([]string{"-B", "-c", script, binary, root}, args...)
	cmd := exec.CommandContext(ctx, "python3", argv...) // #nosec G204 G702 -- Fixed PTY fixture script and test-built/source-verified binaries; no shell interpolation.
	cmd.Env = append(os.Environ(), "BUILD_MODE=dev", "NARU_MODE=", "NARU_GATE=", "NARU_EVIDENCE=local", "CLAUDE_PROJECT_DIR=", "PYTHONDONTWRITEBYTECODE=1")
	cmd.WaitDelay = 5 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if err := in.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Errorf("close terminal input: %v", err)
		}
		if !waited {
			cancel()
			// Cancellation is expected on a failed fixture assertion; reap it.
			_ = cmd.Wait()
		}
	}()
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var transcript string
	prompted, completed := false, false
	for scanner.Scan() {
		var event struct {
			Event      string `json:"event"`
			Code       int    `json:"code"`
			Transcript string `json:"transcript"`
			Prompted   bool   `json:"prompted"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		switch event.Event {
		case "prompt":
			if prompted {
				t.Fatal("duplicate review prompt boundary")
			}
			prompted = true
			if mutate != nil {
				if err := mutate(); err != nil {
					t.Fatal(err)
				}
			}
			if answers == "" {
				answers = "\n\n\n"
			}
			if err := json.NewEncoder(in).Encode(answers); err != nil {
				t.Fatal(err)
			}
		case "result":
			completed, transcript = true, event.Transcript
			if event.Code != want || event.Prompted != prompted {
				t.Fatalf("synthetic terminal %v: want %d, got %d\n%s", args, want, event.Code, transcript)
			}
		default:
			t.Fatalf("unexpected PTY event %q", event.Event)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	waitErr := cmd.Wait()
	waited = true
	if err := waitErr; err != nil {
		t.Fatalf("synthetic terminal failed: %v %s", err, stderr.String())
	}
	if !completed || ((answers != "" || mutate != nil) && !prompted) {
		t.Fatalf("required CLI review boundary not reached: completed=%t prompted=%t\n%s", completed, prompted, transcript)
	}
	return transcript
}

func toolNativeApprovalReinspection(t *testing.T, binary string) {
	t.Helper()
	cliToolModes(t, func(t *testing.T, mode string) {
		for _, consumer := range []string{"baseline", "policy"} {
			t.Run(consumer, func(t *testing.T) {
				toolBinaryApprovalMutation(t, binary, mode, consumer)
			})
		}
	})
}

// The terminal callback proves a real CLI preview happened before mutation;
// API-level reinspection above remains independently runnable on Windows.
func toolBinaryApprovalMutation(t *testing.T, binary, mode, consumer string) {
	t.Helper()
	var root, authority, answers string
	var args []string
	if consumer == "baseline" {
		root = cliToolProject(t, mode)
		write(t, root, ".naru/config.yaml", cliToolConfig(mode)+cliToolSurface(mode))
		write(t, root, "output.json", `{"schema":1,"items":[]}`)
		invokeContextCLI(t, binary, root, "", 0, "baseline", "extract", "api")
		preview, err := baseline.Diff(root, "api")
		if err != nil {
			t.Fatal(err)
		}
		answers = "reviewer\nsynthetic fixture\napprove empty " + preview.NewDigest + "\n"
		args = []string{"baseline", "approve", "api"}
		toolTerminal(t, binary, root, 0, answers, nil, args...)
		authority = ".naru/baselines/api.json"
	} else {
		root = cliToolPolicyProject(t, mode)
		invokeContextCLI(t, binary, root, "", 1, "policy", "check")
		preview, err := policy.Preview(root, "bootstrap")
		if err != nil {
			t.Fatal(err)
		}
		toolTerminal(t, binary, root, 0, "reviewer\nsynthetic fixture\nbootstrap "+preview.Report.CandidateDigest+"\n", nil, "policy", "bootstrap")
		write(t, root, "findings.json", policyFixtureOutput(t, false))
		invokeContextCLI(t, binary, root, "", 0, "policy", "check")
		preview, err = policy.Preview(root, "reduction")
		if err != nil {
			t.Fatal(err)
		}
		answers = "reviewer\nsynthetic fixture\nreduction empty " + preview.Report.CandidateDigest + "\n"
		args, authority = []string{"policy", "approve"}, ".naru/policy-baseline.json"
	}
	unchanged := toolAuthority(t, root, authority)
	mutated := false
	transcript := toolTerminal(t, binary, root, 1, answers, func() error {
		mutated = true
		return os.WriteFile(filepath.Join(root, "data/target.txt"), []byte("changed after actual CLI preview"), 0o600) // #nosec G703 -- Test-owned artifact mutated only after the actual binary emits its review prompt.
	}, args...)
	expected := baseline.ErrStale.Error()
	if consumer == "policy" {
		expected = policy.ErrStale.Error()
	}
	if !mutated || !strings.Contains(transcript, expected) || strings.Contains(transcript, "requires terminal") {
		t.Fatalf("actual CLI did not reinspect source after preview: mutated=%t\n%s", mutated, transcript)
	}
	unchanged()
}
