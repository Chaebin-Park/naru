//go:build !windows

package fileset

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestToolArtifactBindingUnixSpecialAndIO(t *testing.T) {
	t.Run("execute_bit", func(t *testing.T) {
		root := toolFixture(t)
		before := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
		if err := os.Chmod(filepath.Join(root, "tools/checker"), 0o700); err != nil { // #nosec G302 -- Test-owned executable metadata fixture.
			t.Fatal(err)
		}
		after := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
		if after.Hash == before.Hash || after.Hash != "sha256:ca6631277a596ad05626ce126a12e448db5ed374a1aa1c5ac11424bfecddee19" {
			t.Fatalf("execute metadata not bound: %+v %+v", before, after)
		}
		write(t, root, "tools/checker", "#!/bin/sh\ntouch ARTIFACT_EXECUTED\n")
		toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
		if _, err := os.Stat(filepath.Join(root, "ARTIFACT_EXECUTED")); !os.IsNotExist(err) {
			t.Fatalf("artifact must not execute: %v", err)
		}
	})
	t.Run("fifo", func(t *testing.T) {
		root := toolFixture(t)
		if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, links := range []bool{false, true} {
			toolRefused(t, root, []string{"input.txt"}, nil, []string{"pipe"}, links, string(bindingRejected))
		}
		toolLink(t, root, "link", "pipe")
		toolRefused(t, root, []string{"link"}, nil, []string{"tools/checker"}, true, string(bindingRejected))
		if toolDigest(t, root, []string{"link"}, []string{"tools/checker"}, false).FileCount != 1 {
			t.Fatal("tools-only link text attempted FIFO acquisition")
		}
	})
	t.Run("permission_denied", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Fatal("mandatory permission-denied fixture requires an unprivileged native test process; root bypass is not acceptance")
		}
		for _, path := range []string{"input.txt", "tools/checker", "tools"} {
			root := toolFixture(t)
			blocked := filepath.Join(root, path)
			info, err := os.Stat(blocked)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(blocked, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(blocked, info.Mode().Perm()); err != nil {
					t.Error(err)
				}
			})
			d, err := ComputeToolFiles(root, []string{"input.txt"}, nil, "", []string{"tools/checker"}, false)
			if d != (Digest{}) || BindingReason(err) != string(bindingUnreadable) || err.Error() != string(bindingUnreadable) {
				t.Fatalf("actual permission denial for %s: %+v %v", path, d, err)
			}
		}
	})
}
