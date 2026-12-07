package fileset

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func trackedInspectionInputs(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitInit(t, root)
	write(t, root, "blocked/input.txt", "tracked input")
	write(t, root, "keep.txt", "selected control")
	cmd := exec.Command("git", "add", "--", "blocked/input.txt", "keep.txt")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}
	return root
}

func TestGitListRejectsInspectionErrors(t *testing.T) {
	root := trackedInspectionInputs(t)
	blocked := filepath.Join(root, "blocked")
	if err := os.Rename(blocked, filepath.Join(root, "saved")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("blocked", blocked); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(1314)) {
			// ERROR_PRIVILEGE_NOT_HELD is the documented Windows fixture gap.
			t.Skipf("symlink creation unavailable: %v", err)
		}
		t.Fatal(err)
	}
	_, failure := os.Lstat(filepath.Join(blocked, "input.txt"))
	var pathError *os.PathError
	if !errors.As(failure, &pathError) || errors.Is(failure, fs.ErrNotExist) {
		t.Fatalf("fixture must produce a non-absence inspection error: %v", failure)
	}
	if files, _, err := List(root); !errors.Is(err, pathError.Err) || len(files) != 0 {
		t.Errorf("listing silently omitted unreadable entry: %v, %v", files, err)
	}
	for _, tc := range []struct {
		name             string
		include, exclude []string
	}{
		{"selected", []string{"keep.txt", "blocked/input.txt"}, nil},
		{"excluded", []string{"**"}, []string{"blocked/**"}},
		{"unmatched", []string{"keep.txt"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if selected, err := Select(root, tc.include, tc.exclude); !errors.Is(err, pathError.Err) || len(selected.Files) != 0 {
				t.Errorf("selection hid listing error: %+v, %v", selected, err)
			}
			if digest, err := Compute(root, tc.include, tc.exclude, "definition"); !errors.Is(err, pathError.Err) || digest != (Digest{}) {
				t.Errorf("hashing produced usable evidence: %+v, %v", digest, err)
			}
		})
	}
}

func TestGitListPreservesDeletedEntries(t *testing.T) {
	for _, parent := range []bool{false, true} {
		name := "leaf"
		if parent {
			name = "parent"
		}
		t.Run(name, func(t *testing.T) {
			root := trackedInspectionInputs(t)
			inputs := []string{"keep.txt", "blocked/input.txt"}
			before := mustCompute(t, root, inputs, nil, "definition")
			if before.FileCount != 2 || before.Source != SourceGit {
				t.Fatalf("initial inputs: %+v", before)
			}
			if err := os.Remove(filepath.Join(root, "blocked/input.txt")); err != nil {
				t.Fatal(err)
			}
			if parent {
				if err := os.Remove(filepath.Join(root, "blocked")); err != nil {
					t.Fatal(err)
				}
			}
			selected, err := Select(root, inputs, nil)
			if err != nil || len(selected.Files) != 1 || selected.Files[0] != "keep.txt" {
				t.Fatalf("deleted entry is not an inspection failure: %+v, %v", selected, err)
			}
			after := mustCompute(t, root, inputs, nil, "definition")
			if after.FileCount != 1 || after.Source != SourceGit || after.Hash == before.Hash {
				t.Fatalf("deletion not reflected in inputs: before %+v, after %+v", before, after)
			}
		})
	}
}
