package fileset

import (
	"os"
	"path/filepath"
	"testing"
)

// These probes run in the separate capability batch. An unavailable capability
// is an explicit skip diagnostic, never mandatory native acceptance evidence.
func TestToolArtifactBindingCapabilities(t *testing.T) {
	t.Run("case_alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "Secret.txt", "PRIVATE_CONTENT")
		actual, err := os.Stat(filepath.Join(root, "Secret.txt"))
		if err != nil {
			t.Fatal(err)
		}
		alias, err := os.Stat(filepath.Join(root, "secret.txt"))
		if os.IsNotExist(err) {
			t.Skip("case-insensitive capability unavailable")
		}
		if err != nil || !os.SameFile(actual, alias) {
			t.Fatalf("real case alias not established: %v", err)
		}
		toolAliasRefused(t, root, "Secret.txt", "secret.txt")
		t.Log("observed real case alias; selected and declared aliases rejected before content open")
	})
	t.Run("normalization_alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "caf\u00e9.txt", "PRIVATE_CONTENT")
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 1 {
			t.Fatalf("normalization fixture listing: %v %v", entries, err)
		}
		actual, alias := entries[0].Name(), "cafe\u0301.txt"
		if actual == alias {
			alias = "caf\u00e9.txt"
		}
		info, err := os.Stat(filepath.Join(root, actual))
		if err != nil {
			t.Fatal(err)
		}
		other, err := os.Stat(filepath.Join(root, alias))
		if os.IsNotExist(err) {
			t.Skip("normalization-alias capability unavailable")
		}
		if err != nil || !os.SameFile(info, other) {
			t.Fatalf("real normalization alias not established: %v", err)
		}
		toolAliasRefused(t, root, actual, alias)
		t.Log("observed real normalization alias; byte-distinct selected and declared aliases rejected before content open")
	})
	t.Run("case_sensitive", func(t *testing.T) {
		root := toolFixture(t)
		write(t, root, "file.txt", "lower")
		f, err := os.OpenFile(filepath.Join(root, "FILE.txt"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- Test-owned capability fixture.
		if os.IsExist(err) {
			t.Skip("case-sensitive distinct-name capability unavailable")
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		d := toolDigest(t, root, []string{"file.txt", "FILE.txt"}, []string{"file.txt"}, false)
		if d.FileCount != 2 {
			t.Fatalf("distinct native selected names: %+v", d)
		}
		toolRefused(t, root, []string{"input.txt"}, nil, []string{"file.txt", "FILE.txt"}, false, string(bindingRejected))
		write(t, root, "FILE.txt", "upper")
		if toolDigest(t, root, []string{"file.txt", "FILE.txt"}, []string{"file.txt"}, false).Hash == d.Hash {
			t.Fatal("distinct selected case-sensitive file not bound")
		}
		t.Log("observed distinct case-sensitive names; exact names accepted, EqualFold tool declarations rejected")
	})
}

func toolAliasRefused(t *testing.T, root, actual, alias string) {
	t.Helper()
	write(t, root, "input.txt", "input")
	write(t, root, "tools/checker", "tool")
	symlinkIndexedAlias(t, root, actual, alias)
	for _, links := range []bool{false, true} {
		toolRefused(t, root, []string{alias}, []string{actual}, []string{"tools/checker"}, links, string(bindingRejected))
		toolRefused(t, root, []string{"input.txt"}, []string{actual}, []string{alias}, links, string(bindingRejected))
	}
}
