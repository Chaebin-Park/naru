package fileset

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func symlinkMakeSparse(f *os.File) error {
	// FSCTL_SET_SPARSE changes this test-owned file only. Extending it then
	// exercises the production size limit without allocating its content.
	const fsctlSetSparse = 0x900c4
	var returned uint32
	return syscall.DeviceIoControl(syscall.Handle(f.Fd()), fsctlSetSparse, nil, 0, nil, 0, &returned, nil)
}

func symlinkJunction(t *testing.T, root, name, target string) {
	t.Helper()
	link := filepath.Join(root, name)
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, target) // #nosec G204 -- Fixed native fixture command with test-owned paths.
	if out, err := cmd.CombinedOutput(); err != nil {
		if os.Getenv("NARU_SYMLINK_ACCEPTANCE") != "1" {
			t.Skipf("junction fixture unavailable: %v: %s", err, out)
		}
		t.Fatalf("required junction fixture: %v: %s", err, out)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || attributes.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		t.Fatalf("fixture is not a real reparse point: %v", info)
	}
}

func TestSymlinkBindingWindows(t *testing.T) {
	t.Run("junction_root", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "real/input.txt", "PRIVATE_CONTENT")
		symlinkJunction(t, root, "junction", filepath.Join(root, "real"))
		symlinkRefused(t, filepath.Join(root, "junction"), []string{"input.txt"}, nil, string(bindingRejected))
	})
	t.Run("junction_ancestor", func(t *testing.T) { symlinkWindowsJunctionAncestor(t) })
	t.Run("case_alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "Secret.txt", "PRIVATE_CONTENT")
		actual, err := os.Stat(filepath.Join(root, "Secret.txt"))
		if err != nil {
			t.Fatal(err)
		}
		alias, err := os.Stat(filepath.Join(root, "secret.txt"))
		if err != nil || !os.SameFile(actual, alias) {
			if os.Getenv("NARU_SYMLINK_ACCEPTANCE") != "1" {
				t.Skip("native case alias unavailable")
			}
			t.Fatalf("required actual case alias not established: %v", err)
		}
		symlinkIndexedAlias(t, root, "Secret.txt", "secret.txt")
		symlinkRefused(t, root, []string{"secret.txt"}, []string{"Secret.txt"}, string(bindingRejected))
		symlinkFixture(t, root, "input.txt", "secret.txt")
		symlinkRefused(t, root, []string{"input.txt"}, []string{"Secret.txt"}, string(bindingRejected))
	})
	t.Run("sharing_denied", func(t *testing.T) {
		root := symlinkPair(t)
		name, err := syscall.UTF16PtrFromString(filepath.Join(root, "target.txt"))
		if err != nil {
			t.Fatal(err)
		}
		handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			t.Fatalf("required sharing-denial fixture: %v", err)
		}
		defer func() {
			if err := syscall.CloseHandle(handle); err != nil {
				t.Error(err)
			}
		}()
		for _, input := range []string{"input.txt", "target.txt"} {
			d, err := ComputeSymlinkFiles(root, []string{input}, nil, "")
			if d != (Digest{}) || BindingReason(err) != string(bindingUnreadable) || err.Error() != string(bindingUnreadable) {
				t.Fatalf("actual sharing denial for %s: %+v %v", input, d, err)
			}
		}
	})
	t.Run("raw_reparse_model", func(t *testing.T) {
		// Model only: no assertion that DEDUP or unknown-tag fixtures exist here.
		for _, tc := range []struct {
			mode fs.FileMode
			sys  any
			kind fs.FileMode
			want bool
		}{
			{0, &syscall.Win32FileAttributeData{}, 0, true},
			{fs.ModeDir, &syscall.Win32FileAttributeData{FileAttributes: syscall.FILE_ATTRIBUTE_DIRECTORY}, fs.ModeDir, true},
			{0, &syscall.Win32FileAttributeData{FileAttributes: syscall.FILE_ATTRIBUTE_REPARSE_POINT}, 0, false},
			{fs.ModeDir, &syscall.Win32FileAttributeData{FileAttributes: syscall.FILE_ATTRIBUTE_REPARSE_POINT | syscall.FILE_ATTRIBUTE_DIRECTORY}, fs.ModeDir, false},
			{0, nil, 0, false}, {0, (*syscall.Win32FileAttributeData)(nil), 0, false}, {0, "unexpected", 0, false},
			{fs.ModeIrregular, &syscall.Win32FileAttributeData{}, 0, false},
		} {
			if got := symlinkPlain(symlinkWindowsInfo{mode: tc.mode, sys: tc.sys}, tc.kind); got != tc.want {
				t.Fatalf("raw-attribute model %+v: %v", tc, got)
			}
		}
	})
	for _, tc := range []struct{ name, mode string }{{"default_mode", "1"}, {"legacy_mode", "0"}} {
		t.Run(tc.name, func(t *testing.T) {
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(binary, "-test.run=^TestSymlinkBindingWindowsModeHelper$", "-test.v") // #nosec G204 -- Reexecutes this test binary with a fixed helper selector.
			for _, value := range os.Environ() {
				if !strings.HasPrefix(value, "GODEBUG=") && !strings.HasPrefix(value, "NARU_SYMLINK_MODE_CHILD=") {
					cmd.Env = append(cmd.Env, value)
				}
			}
			debug := os.Getenv("GODEBUG")
			if debug != "" {
				debug += ","
			}
			cmd.Env = append(cmd.Env, "GODEBUG="+debug+"winsymlink="+tc.mode, "NARU_SYMLINK_MODE_CHILD=1")
			out, err := cmd.CombinedOutput()
			if err == nil && !strings.Contains(string(out), "SYMLINK_MODE_FIXTURES_PASSED") && strings.Contains(string(out), "--- SKIP:") && os.Getenv("NARU_SYMLINK_ACCEPTANCE") != "1" {
				t.Skipf("winsymlink=%s native fixture unavailable outside mandatory acceptance: %s", tc.mode, out)
			}
			if err != nil || !strings.Contains(string(out), "SYMLINK_MODE_FIXTURES_PASSED") {
				t.Fatalf("winsymlink=%s: %v\n%s", tc.mode, err, out)
			}
			t.Logf("actual file-link and junction-ancestor fixtures under winsymlink=%s passed", tc.mode)
		})
	}
}

type symlinkWindowsInfo struct {
	fs.FileInfo
	mode fs.FileMode
	sys  any
}

func (f symlinkWindowsInfo) Mode() fs.FileMode { return f.mode }
func (f symlinkWindowsInfo) Sys() any          { return f.sys }

func symlinkWindowsJunctionAncestor(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	write(t, root, "alias/input.txt", "PRIVATE_CONTENT")
	symlinkGit(t, root, "init", "-q")
	symlinkGit(t, root, "add", "--", "alias/input.txt")
	if err := os.Rename(filepath.Join(root, "alias"), filepath.Join(root, "real")); err != nil {
		t.Fatal(err)
	}
	symlinkJunction(t, root, "alias", filepath.Join(root, "real"))
	symlinkRefused(t, root, []string{"alias/input.txt"}, nil, string(bindingRejected))
	symlinkFixture(t, root, "input.txt", "alias/input.txt")
	symlinkRefused(t, root, []string{"input.txt"}, nil, string(bindingRejected))
}

func TestSymlinkBindingWindowsModeHelper(t *testing.T) {
	if os.Getenv("NARU_SYMLINK_MODE_CHILD") != "1" {
		return
	}
	root := symlinkPair(t)
	if d := symlinkDigest(t, root, "input.txt"); d.FileCount != 1 {
		t.Fatalf("real file link: %+v", d)
	}
	symlinkWindowsJunctionAncestor(t)
	// EvalSymlinks also normalizes Windows pathname spelling. A changed string
	// alone does not prove that the root junction resolved to a plain directory.
	aliasRoot := t.TempDir()
	write(t, aliasRoot, "real/input.txt", "root alias input")
	symlinkJunction(t, aliasRoot, "junction", filepath.Join(aliasRoot, "real"))
	junction := filepath.Join(aliasRoot, "junction")
	resolved, err := filepath.EvalSymlinks(junction)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(resolved)
	if err != nil {
		t.Fatal(err)
	}
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || attributes == nil {
		t.Fatalf("resolved root lacks native attributes: %T", info.Sys())
	}
	if attributes.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		symlinkRefused(t, junction, []string{"input.txt"}, nil, string(bindingRejected))
		t.Log("resolved root retains a reparse attribute; rejected before content open")
	} else {
		plain, err := os.Lstat(filepath.Join(aliasRoot, "real"))
		if err != nil || info.Mode().Type() != fs.ModeDir || !os.SameFile(info, plain) {
			t.Fatalf("resolved root is not the actual plain target: %v, %v", info, err)
		}
		got, err := ComputeSymlinkFiles(junction, []string{"input.txt"}, nil, "root-alias")
		want, wantErr := ComputeSymlinkFiles(filepath.Join(aliasRoot, "real"), []string{"input.txt"}, nil, "root-alias")
		if err != nil || wantErr != nil || got != want || got.FileCount != 1 {
			t.Fatalf("resolved plain root alias: %+v %+v %v %v", got, want, err, wantErr)
		}
		t.Log("resolved root is the actual plain target; matching observation accepted")
	}
	t.Log("SYMLINK_MODE_FIXTURES_PASSED")
}

func TestSymlinkBindingWindowsShortNameCapability(t *testing.T) {
	root := t.TempDir()
	longName := "Long private filename.txt"
	write(t, root, longName, "PRIVATE_CONTENT")
	longPath, err := syscall.UTF16PtrFromString(filepath.Join(root, longName))
	if err != nil {
		t.Fatal(err)
	}
	const pathCapacity = 32768
	buffer := make([]uint16, pathCapacity)
	n, err := syscall.GetShortPathName(longPath, &buffer[0], pathCapacity)
	if err != nil {
		t.Skipf("8.3 alias capability unavailable: %v", err)
	}
	if n == 0 || n >= pathCapacity {
		t.Fatalf("unexpected short-name buffer result: %d", n)
	}
	shortPath := syscall.UTF16ToString(buffer[:n])
	alias := filepath.Base(shortPath)
	if alias == longName {
		t.Skip("filesystem did not generate an 8.3 alias")
	}
	actual, err := os.Stat(filepath.Join(root, longName))
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.Stat(shortPath)
	if err != nil || !os.SameFile(actual, other) {
		t.Fatalf("short-name alias not established: %v", err)
	}
	symlinkIndexedAlias(t, root, longName, alias)
	symlinkRefused(t, root, []string{alias}, []string{longName}, string(bindingRejected))
	symlinkFixture(t, root, "input.txt", alias)
	symlinkRefused(t, root, []string{"input.txt"}, []string{longName}, string(bindingRejected))
	t.Log("observed actual 8.3 alias; selected and target aliases rejected before content open")
}
