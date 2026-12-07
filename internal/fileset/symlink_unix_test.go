//go:build !windows

package fileset

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func symlinkMakeSparse(*os.File) error { return nil }

func TestSymlinkBindingUnixSpecialAndIO(t *testing.T) {
	t.Run("special_target", func(t *testing.T) {
		root := t.TempDir()
		if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600); err != nil {
			t.Fatal(err)
		}
		symlinkFixture(t, root, "input.txt", "pipe")
		symlinkRefused(t, root, []string{"input.txt"}, nil, string(bindingRejected))
	})
	t.Run("selected_namespace", func(t *testing.T) {
		for _, name := range []string{"a:b", "NUL.txt", "COM¹.txt", "trailing.", "trailing ", "format\u200d.txt", "back\\slash", "invalid\xff"} {
			root := t.TempDir()
			path := filepath.Join(root, name)
			if err := os.WriteFile(path, []byte("PRIVATE_CONTENT"), 0o600); err != nil {
				// Some Unix filesystems forbid invalid UTF-8 at creation time.
				if name == "invalid\xff" && errors.Is(err, syscall.EILSEQ) {
					t.Logf("invalid UTF-8 filesystem fixture unavailable: %v; portable parser covered separately", err)
					continue
				}
				t.Fatal(err)
			}
			symlinkRefused(t, root, []string{"**"}, nil, string(bindingRejected))
		}
	})
	t.Run("unreadable_content", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root bypasses permission denial; stream failure models run separately")
		}
		root := t.TempDir()
		write(t, root, "input.txt", "PRIVATE_CONTENT")
		path := filepath.Join(root, "input.txt")
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(path, 0o600); err != nil {
				t.Error(err)
			}
		})
		if d, err := ComputeSymlinkFiles(root, []string{"input.txt"}, nil, ""); d != (Digest{}) || BindingReason(err) != string(bindingUnreadable) {
			t.Fatalf("real content-open denial: %+v, %v", d, err)
		}
	})
	t.Run("unreadable_directory", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root bypasses directory permission denial")
		}
		root := t.TempDir()
		write(t, root, "blocked/input.txt", "PRIVATE_CONTENT")
		symlinkGit(t, root, "init", "-q")
		symlinkGit(t, root, "add", "--", "blocked/input.txt")
		dir := filepath.Join(root, "blocked")
		original, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(dir, original.Mode().Perm()); err != nil {
				t.Error(err)
			}
		})
		symlinkRefused(t, root, []string{"blocked/input.txt"}, nil, string(bindingUnreadable))
		if err := symlinkExactEntry(dir, "input.txt", true); BindingReason(err) != string(bindingUnreadable) {
			t.Fatalf("directory enumeration failure: %v", err)
		}
	})
	t.Run("inspection_errors", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "file.txt", "content")
		if err := symlinkExactEntry(filepath.Join(root, "file.txt"), "x", true); BindingReason(err) != string(bindingUnreadable) {
			t.Fatalf("Readdirnames failure was not safe: %v", err)
		}
		if err := symlinkExactEntry(filepath.Join(root, "missing"), "x", true); BindingReason(err) != string(bindingUnreadable) {
			t.Fatalf("directory open failure was not safe: %v", err)
		}
		root = symlinkRedirectedAncestor(t)
		if err := os.Remove(filepath.Join(root, "alias")); err != nil {
			t.Fatal(err)
		}
		symlinkFixture(t, root, "alias", "alias")
		symlinkRefused(t, root, []string{"alias/input.txt"}, nil, string(bindingUnreadable))
	})
}
