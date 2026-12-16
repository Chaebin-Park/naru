//go:build darwin || linux

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func suite(t *testing.T, seconds int, script string, args ...string) {
	t.Helper()
	if (runtime.GOOS != "darwin" && runtime.GOOS != "linux") || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("release fixture requires a supported POSIX build host")
	}
	compiler := filepath.Join(runtime.GOROOT(), "bin", "go")
	env := append(os.Environ(), "GOROOT=", "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=", "GOENV=off", "NARU_RELEASE_GO="+compiler, "NARU_TEST_GO_VERSION="+runtime.Version(), "PATH="+filepath.Dir(compiler)+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "python3", append([]string{"-B", "../../scripts/" + script}, args...)...) // #nosec G204 -- Fixed test scripts and test-owned directories.
	c.Env = env
	c.WaitDelay = 3 * time.Second
	// Only these POSIX suites create a fresh process group for fixture builds.
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	start := time.Now()
	output, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", script, err, output)
	}
	t.Logf("%s %s %s %s", runtime.Version(), script, time.Since(start), strings.TrimSpace(string(output)))
}
func TestPrepareCandidateInventory(t *testing.T) { suite(t, 180, "test_prepare_candidate.py") }
func TestPackageReleaseInventory(t *testing.T)   { suite(t, 120, "test_package_release.py") }

var once sync.Once
var root string

func fixtures(t *testing.T) string {
	t.Helper()
	once.Do(func() {
		var err error
		root, err = os.MkdirTemp("", "inventory-")
		if err != nil {
			t.Fatal(err)
		}
		suite(t, 150, "test_prepare_candidate.py", "--fixtures", root)
	})
	return root
}
func TestMain(m *testing.M) {
	code := m.Run()
	if root != "" {
		if err := os.RemoveAll(root); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}
