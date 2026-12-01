package cli

import (
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
)

func TestDogfoodTracksTestHelpers(t *testing.T) {
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	var helpers []string
	err = filepath.WalkDir(filepath.Join(repo, "scripts"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || (filepath.Ext(path) != ".py" && filepath.Ext(path) != ".sh") {
			return nil
		}
		rel, err := filepath.Rel(repo, path)
		if err != nil {
			return err
		}
		helpers = append(helpers, filepath.ToSlash(rel))
		write(t, root, rel, "original helper")
		return nil
	})
	if err != nil || len(helpers) == 0 {
		t.Fatalf("discover test helpers: %v (%d found)", err, len(helpers))
	}
	digest := func() fileset.Digest {
		t.Helper()
		d, err := fileset.Compute(root, cfg.Checks["test"].Inputs, cfg.Exclude, cfg.Fingerprint("test"))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	before := digest()
	for _, path := range helpers {
		t.Run(path, func(t *testing.T) {
			write(t, root, path, "changed helper")
			if after := digest(); after.Hash == before.Hash {
				t.Errorf("test receipt does not track %s", path)
			}
			write(t, root, path, "original helper")
		})
	}
	if before.FileCount != len(helpers) {
		t.Errorf("receipt tracks %d of %d helpers", before.FileCount, len(helpers))
	}
	for _, path := range []string{".naru/state/test.go", ".naru/receipts/test.go", ".naru/logs/test.go", "notes.md"} {
		write(t, root, path, "runtime or unrelated change")
	}
	if after := digest(); after.Hash != before.Hash {
		t.Fatal("runtime state or unrelated files changed the test digest")
	}
}
