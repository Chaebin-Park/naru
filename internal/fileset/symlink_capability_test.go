package fileset

import (
	"os"
	"path/filepath"
	"testing"
)

// These probes are separate from the mandatory native leaf manifest. A probe
// reports unsupported filesystem behavior explicitly; it is not native proof.
func TestSymlinkBindingCapabilities(t *testing.T) {
	t.Run("case_alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "Secret.txt", "PRIVATE_CONTENT")
		actual, err := os.Stat(filepath.Join(root, "Secret.txt"))
		if err != nil {
			t.Fatal(err)
		}
		alias, err := os.Stat(filepath.Join(root, "secret.txt"))
		if os.IsNotExist(err) {
			t.Skip("case-insensitive alias unavailable on this filesystem")
		}
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(actual, alias) {
			t.Fatal("alias fixture resolved a different file")
		}
		symlinkIndexedAlias(t, root, "Secret.txt", "secret.txt")
		symlinkRefused(t, root, []string{"secret.txt"}, []string{"Secret.txt"}, string(bindingRejected))
		symlinkFixture(t, root, "input.txt", "secret.txt")
		symlinkRefused(t, root, []string{"input.txt"}, []string{"Secret.txt"}, string(bindingRejected))
		t.Log("observed real case-insensitive alias; both selected and target paths rejected before content open")
	})
	t.Run("normalization_alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "caf\u00e9.txt", "PRIVATE_CONTENT")
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 1 {
			t.Fatalf("fixture listing: %v %v", entries, err)
		}
		actual := entries[0].Name()
		alias := "cafe\u0301.txt"
		if actual == alias {
			alias = "caf\u00e9.txt"
		}
		info, err := os.Stat(filepath.Join(root, actual))
		if err != nil {
			t.Fatal(err)
		}
		other, err := os.Stat(filepath.Join(root, alias))
		if os.IsNotExist(err) {
			t.Skip("normalization alias unavailable on this filesystem")
		}
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(info, other) {
			t.Fatal("normalization alias resolved a different file")
		}
		symlinkIndexedAlias(t, root, actual, alias)
		// ASCII globs preserve the existing matcher semantics; the inventory
		// still contains the exact, non-ASCII index spelling being tested.
		symlinkRefused(t, root, []string{"**"}, nil, string(bindingRejected))
		symlinkFixture(t, root, "input.txt", alias)
		symlinkRefused(t, root, []string{"input.txt"}, nil, string(bindingRejected))
		t.Log("observed real normalization alias; byte-distinct selected and target paths rejected before content open")
	})
	t.Run("case_sensitive", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "file.txt", "lower")
		path := filepath.Join(root, "FILE.txt")
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- Test-owned capability fixture.
		if os.IsExist(err) {
			t.Skip("case-sensitive distinct-name capability unavailable")
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if d := symlinkDigest(t, root, "file.txt", "FILE.txt"); d.FileCount != 2 {
			t.Fatalf("distinct exact spellings: %+v", d)
		}
		t.Log("observed distinct case-sensitive directory entries")
	})
}

func symlinkIndexedAlias(t *testing.T, root, actual, alias string) {
	t.Helper()
	symlinkGit(t, root, "init", "-q")
	symlinkGit(t, root, "config", "core.precomposeunicode", "false")
	hash := symlinkGit(t, root, "hash-object", "-w", "--", actual)
	symlinkGit(t, root, "update-index", "--add", "--cacheinfo", "100644,"+hash+","+alias)
}
