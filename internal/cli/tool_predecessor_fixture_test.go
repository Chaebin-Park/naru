package cli

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const toolPredecessorSource = "a437cbfbdf2ef5ecab915400ddfc875e8f46babd"

// Every setup command shares the 900-second preparation deadline. The build
// additionally has its own 600-second ceiling; a missing local source or cache
// is a failure, never a skipped compatibility scenario or a network download.
func buildToolPredecessor(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Second)
	defer cancel()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	env := toolPredecessorEnv()
	run := func(dir string, limit time.Duration, argv ...string) string {
		t.Helper()
		step, stop := context.WithTimeout(ctx, limit)
		defer stop()
		cmd := exec.CommandContext(step, argv[0], argv[1:]...) // #nosec G204 G702 -- Fixed git/Go build commands; all paths are test-owned or the local repository.
		cmd.Dir, cmd.Env = dir, env
		cmd.WaitDelay = 5 * time.Second
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("required predecessor preparation %q failed: %v (deadline: %v)\n%s", argv, err, step.Err(), out)
		}
		return strings.TrimSpace(string(out))
	}
	if got := run(root, time.Minute, "git", "rev-parse", "--verify", toolPredecessorSource+"^{commit}"); got != toolPredecessorSource {
		t.Fatalf("local completed P072 source mismatch: %q", got)
	}
	tree := run(root, time.Minute, "git", "rev-parse", toolPredecessorSource+"^{tree}")
	if len(tree) != 40 {
		t.Fatalf("invalid predecessor tree %q", tree)
	}
	binary, source, wantHash := os.Getenv("NARU_TOOL_PREDECESSOR_BINARY"), os.Getenv("NARU_TOOL_PREDECESSOR_SOURCE"), os.Getenv("NARU_TOOL_PREDECESSOR_SHA256")
	metadata := map[string]any{"source": toolPredecessorSource, "tree": tree}
	if binary != "" || source != "" || wantHash != "" || os.Getenv("NARU_TOOL_PREDECESSOR_METADATA") != "" {
		if !filepath.IsAbs(binary) || source != toolPredecessorSource || len(wantHash) != 64 {
			t.Fatal("prebuilt predecessor requires absolute BINARY, completed P072 SOURCE and SHA256 together")
		}
		if decoded, err := hex.DecodeString(wantHash); err != nil || len(decoded) != sha256.Size || strings.ToLower(wantHash) != wantHash {
			t.Fatal("prebuilt predecessor SHA256 must be 64 lowercase hexadecimal characters")
		}
		metadata["supplied"] = true
	} else {
		scratch := t.TempDir()
		checkout := filepath.Join(scratch, "source")
		hooks := filepath.Join(scratch, "empty-hooks")
		if err := os.Mkdir(hooks, 0o700); err != nil {
			t.Fatal(err)
		}
		run(root, 2*time.Minute, "git", "-c", "core.hooksPath="+hooks, "clone", "--quiet", "--local", "--no-hardlinks", "--no-checkout", root, checkout)
		run(checkout, time.Minute, "git", "-c", "core.hooksPath="+hooks, "checkout", "--quiet", "--detach", toolPredecessorSource)
		checkSource := func() {
			t.Helper()
			if run(checkout, time.Minute, "git", "rev-parse", "HEAD") != toolPredecessorSource || run(checkout, time.Minute, "git", "rev-parse", "HEAD^{tree}") != tree || run(checkout, time.Minute, "git", "status", "--porcelain=v1", "--untracked-files=all") != "" {
				t.Fatal("predecessor checkout is not the clean pinned source and tree")
			}
		}
		checkSource()
		name := "naru-p072"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		binary = filepath.Join(scratch, name)
		version := run(checkout, time.Minute, "go", "version")
		argv := []string{"go", "build", "-trimpath", "-buildvcs=true", "-o", binary, "./cmd/naru"}
		if runtime.GOOS != "windows" {
			argv = append([]string{"nice", "-n10"}, argv...)
		}
		run(checkout, 600*time.Second, argv...)
		checkSource()
		metadata["clean_status"], metadata["build_command"], metadata["toolchain"] = "", argv, version
		metadata["build_environment"] = []string{"GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off"}
		wantHash = toolBinaryHash(t, binary)
	}
	if got := toolBinaryHash(t, binary); got != wantHash {
		t.Fatalf("predecessor SHA-256 mismatch: got %s, expected %s", got, wantHash)
	}
	info, err := buildinfo.ReadFile(binary) // #nosec G703 -- Explicit predecessor path has an independently verified SHA-256; build metadata is checked immediately below.
	if err != nil {
		t.Fatalf("predecessor has no readable real Go build information: %v", err)
	}
	settings := make(map[string]string)
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	if info.Path != "github.com/Chaebin-Park/naru/cmd/naru" || settings["vcs.revision"] != toolPredecessorSource || settings["vcs.modified"] != "false" || settings["vcs"] != "git" || settings["-trimpath"] != "true" || settings["GOOS"] != runtime.GOOS || settings["GOARCH"] != runtime.GOARCH || !strings.HasPrefix(info.GoVersion, "go1.") {
		t.Fatalf("predecessor build identity is not clean native completed P072: %s", info)
	}
	// The supplied binary may have been prepared before a native job switched Go
	// versions. Its original build information is authoritative, not runtime.Version.
	if version, ok := metadata["toolchain"].(string); ok && version != "go version "+info.GoVersion+" "+runtime.GOOS+"/"+runtime.GOARCH {
		t.Fatalf("build toolchain differs from embedded information: %q / %q", version, info.GoVersion)
	}
	if path := os.Getenv("NARU_TOOL_PREDECESSOR_METADATA"); path != "" {
		data, err := os.ReadFile(path) // #nosec G304 G703 -- Optional CI provenance document, independently checked against the real binary and pinned local source.
		if err != nil {
			t.Fatal(err)
		}
		var supplied map[string]any
		if err := json.Unmarshal(data, &supplied); err != nil {
			t.Fatal(err)
		}
		if supplied["source"] != toolPredecessorSource || supplied["tree"] != tree || supplied["sha256"] != wantHash || supplied["binary"] != binary || supplied["worktree_status"] != "" || supplied["host"] != runtime.GOOS || supplied["arch"] != runtime.GOARCH || supplied["go"] != "go version "+info.GoVersion+" "+runtime.GOOS+"/"+runtime.GOARCH {
			t.Fatalf("predecessor metadata does not identify clean pinned source/tree/native binary: %s", data)
		}
		command, ok := supplied["command"].([]any)
		expectedCommand := []string{"go", "build", "-trimpath", "-buildvcs=true", "-o", binary, "./cmd/naru"}
		if !ok || len(command) != len(expectedCommand) {
			t.Fatal("predecessor metadata lacks its pinned build command")
		}
		for i, arg := range expectedCommand {
			if command[i] != arg {
				t.Fatal("predecessor metadata build command differs from the preparer's pinned command")
			}
		}
		// Read with the currently selected toolchain, but compare the binary's
		// embedded original Go version; later dogfood switches do not rebuild it.
		buildText, ok := supplied["build_info"].(string)
		if !ok || strings.TrimSpace(buildText) != run(root, time.Minute, "go", "version", "-m", binary) {
			t.Fatal("predecessor metadata build information differs from the actual binary")
		}
		metadata["preparation_metadata"] = supplied
	}
	metadata["binary"], metadata["sha256"], metadata["go_version"], metadata["build_information"] = binary, wantHash, info.GoVersion, info.String()
	data, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("predecessor_identity=%s", data)
	t.Cleanup(func() {
		if got := toolBinaryHash(t, binary); got != wantHash {
			t.Errorf("predecessor changed during actual-binary tests: %s", got)
		}
	})
	return binary
}

func toolPredecessorEnv() []string {
	var env []string
	for _, value := range os.Environ() {
		key := strings.SplitN(value, "=", 2)[0]
		if strings.HasPrefix(key, "GIT_") || strings.HasPrefix(key, "NARU_") {
			continue
		}
		switch key {
		case "GOENV", "GOWORK", "GOTOOLCHAIN", "GOFLAGS", "GOPROXY", "GOSUMDB", "GOOS", "GOARCH", "GO111MODULE":
			continue
		}
		env = append(env, value)
	}
	return append(env, "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=", "GOPROXY=off", "GOSUMDB=off", "GO111MODULE=on", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH, "PYTHONDONTWRITEBYTECODE=1")
}

func toolBinaryHash(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 G703 -- Explicit test/predecessor path; reading its complete bytes verifies the supplied SHA-256 before execution.
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
