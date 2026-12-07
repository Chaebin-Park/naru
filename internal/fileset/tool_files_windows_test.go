package fileset

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestToolArtifactBindingWindows(t *testing.T) {
	// Existing fixture helpers must fail, not skip, mandatory native cases.
	t.Setenv("NARU_SYMLINK_ACCEPTANCE", "1")
	t.Run("file_symlink", toolWindowsFileSymlink)
	t.Run("selected_link_modes", toolWindowsSelectedLinkModes)
	t.Run("junction_ancestor", toolWindowsJunctionAncestor)
	t.Run("root_alias", toolWindowsRootAlias)
	t.Run("case_alias", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "Secret.txt", "PRIVATE_CONTENT")
		actual, err := os.Stat(filepath.Join(root, "Secret.txt"))
		if err != nil {
			t.Fatal(err)
		}
		alias, err := os.Stat(filepath.Join(root, "secret.txt"))
		if err != nil || !os.SameFile(actual, alias) {
			t.Fatalf("required actual Windows case alias unavailable: %v", err)
		}
		toolAliasRefused(t, root, "Secret.txt", "secret.txt")
	})
	t.Run("sharing_denied", func(t *testing.T) {
		for _, path := range []string{"input.txt", "tools/checker"} {
			root := toolFixture(t)
			name, err := syscall.UTF16PtrFromString(filepath.Join(root, filepath.FromSlash(path)))
			if err != nil {
				t.Fatal(err)
			}
			handle, err := syscall.CreateFile(name, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
			if err != nil {
				t.Fatalf("required sharing-denial fixture: %v", err)
			}
			t.Cleanup(func() {
				if err := syscall.CloseHandle(handle); err != nil {
					t.Error(err)
				}
			})
			d, err := ComputeToolFiles(root, []string{"input.txt"}, nil, "", []string{"tools/checker"}, false)
			if d != (Digest{}) || BindingReason(err) != string(bindingUnreadable) || err.Error() != string(bindingUnreadable) {
				t.Fatalf("actual sharing denial: %+v %v", d, err)
			}
		}
	})
	t.Run("space_unicode", func(t *testing.T) {
		root := toolFixture(t)
		write(t, root, "space dir/한글 λ.txt", "artifact")
		toolLink(t, root, "input link", "space dir/한글 λ.txt")
		for _, links := range []bool{false, true} {
			if d := toolDigest(t, root, []string{"input link"}, []string{"space dir/한글 λ.txt"}, links); d.FileCount != 1 {
				t.Fatalf("actual space/Unicode paths: %+v", d)
			}
		}
	})
	for _, tc := range []struct{ name, mode string }{{"default_mode", ""}, {"winsymlink_0", "0"}} {
		t.Run(tc.name, func(t *testing.T) {
			binary, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, binary, "-test.run=^TestToolArtifactBindingWindowsModeHelper$", "-test.timeout=45s", "-test.v") // #nosec G204 -- Reexecutes this test binary with a fixed helper selector.
			for _, value := range os.Environ() {
				if !strings.HasPrefix(value, "GODEBUG=") && !strings.HasPrefix(value, "NARU_TOOL_FILES_MODE_CHILD=") {
					cmd.Env = append(cmd.Env, value)
				}
			}
			var debug []string
			for _, setting := range strings.Split(os.Getenv("GODEBUG"), ",") {
				if setting != "" && !strings.HasPrefix(setting, "winsymlink=") {
					debug = append(debug, setting)
				}
			}
			if tc.mode != "" {
				debug = append(debug, "winsymlink="+tc.mode)
			}
			cmd.Env = append(cmd.Env, "GODEBUG="+strings.Join(debug, ","), "NARU_TOOL_FILES_MODE_CHILD=1")
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), "TOOL_FILES_MODE_FIXTURES_PASSED") || strings.Contains(string(out), "--- SKIP:") {
				t.Fatalf("actual %s native fixtures: %v\n%s", tc.name, err, out)
			}
			t.Logf("%s: real file links, selected-link modes, junction ancestors and root identity passed", tc.name)
		})
	}
	t.Run("raw_attribute_model", func(t *testing.T) {
		// Model evidence only; this does not claim actual DEDUP/unknown tags.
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
				t.Fatalf("raw-attribute model: %+v => %v", tc, got)
			}
		}
		root := toolFixture(t)
		info, err := os.Stat(filepath.Join(root, "tools/checker"))
		if err != nil {
			t.Fatal(err)
		}
		f := &symlinkFaultContent{
			info:   symlinkWindowsInfo{FileInfo: info, mode: 0, sys: &syscall.Win32FileAttributeData{FileAttributes: syscall.FILE_ATTRIBUTE_REPARSE_POINT}},
			reader: strings.NewReader("PRIVATE_CONTENT"),
		}
		d, err := computeToolFiles(root, []string{"absent"}, nil, "", []string{"tools/checker"}, false, func(string) (symlinkContent, error) { return f, nil })
		if d != (Digest{}) || BindingReason(err) != string(bindingRejected) || f.reads != 0 || f.closed != 1 {
			t.Fatalf("raw reparse opened handle: %+v %v reads=%d close=%d", d, err, f.reads, f.closed)
		}
	})
}

func toolWindowsFileSymlink(t *testing.T) {
	t.Helper()
	root := toolFixture(t)
	toolLink(t, root, "linked-tool", "tools/checker")
	info, err := os.Lstat(filepath.Join(root, "linked-tool"))
	if err != nil {
		t.Fatal(err)
	}
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || attributes == nil || attributes.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		t.Fatalf("file symlink lacks actual reparse attributes: %v", info)
	}
	for _, links := range []bool{false, true} {
		toolRefused(t, root, []string{"input.txt"}, nil, []string{"linked-tool"}, links, string(bindingRejected))
	}
}

func toolWindowsSelectedLinkModes(t *testing.T) {
	t.Helper()
	root := toolFixture(t)
	write(t, root, "target", "before")
	toolLink(t, root, "link", "target")
	textBefore := toolDigest(t, root, []string{"link"}, []string{"tools/checker"}, false)
	boundBefore := toolDigest(t, root, []string{"link"}, []string{"tools/checker"}, true)
	write(t, root, "target", "after")
	if textBefore != toolDigest(t, root, []string{"link"}, []string{"tools/checker"}, false) || boundBefore.Hash == toolDigest(t, root, []string{"link"}, []string{"tools/checker"}, true).Hash {
		t.Fatal("actual Windows selected-link modes lost independent meaning")
	}
}

func toolWindowsJunctionAncestor(t *testing.T) {
	t.Helper()
	root := toolFixture(t)
	write(t, root, "alias/input.txt", "PRIVATE_CONTENT")
	symlinkGit(t, root, "init", "-q")
	symlinkGit(t, root, "add", "--", "alias/input.txt")
	if err := os.Rename(filepath.Join(root, "alias"), filepath.Join(root, "real")); err != nil {
		t.Fatal(err)
	}
	symlinkJunction(t, root, "alias", filepath.Join(root, "real"))
	for _, links := range []bool{false, true} {
		toolRefused(t, root, []string{"alias/input.txt"}, nil, []string{"tools/checker"}, links, string(bindingRejected))
		toolRefused(t, root, []string{"input.txt"}, nil, []string{"alias/input.txt"}, links, string(bindingRejected))
	}
}

func toolWindowsRootAlias(t *testing.T) {
	t.Helper()
	root := toolFixture(t)
	parent := t.TempDir()
	symlinkJunction(t, parent, "junction", root)
	toolRootAlias(t, filepath.Join(parent, "junction"), root)
}

func TestToolArtifactBindingWindowsModeHelper(t *testing.T) {
	if os.Getenv("NARU_TOOL_FILES_MODE_CHILD") != "1" {
		return
	}
	t.Setenv("NARU_SYMLINK_ACCEPTANCE", "1")
	toolWindowsFileSymlink(t)
	toolWindowsSelectedLinkModes(t)
	toolWindowsJunctionAncestor(t)
	toolWindowsRootAlias(t)
	t.Log("TOOL_FILES_MODE_FIXTURES_PASSED")
}

func TestToolArtifactBindingWindowsShortNameCapability(t *testing.T) {
	root := t.TempDir()
	longName := "Long private filename.txt"
	write(t, root, longName, "PRIVATE_CONTENT")
	longPath, err := syscall.UTF16PtrFromString(filepath.Join(root, longName))
	if err != nil {
		t.Fatal(err)
	}
	const capacity = 32768
	const errorNotSupported syscall.Errno = 50 // Windows ERROR_NOT_SUPPORTED.
	buffer := make([]uint16, capacity)
	n, err := syscall.GetShortPathName(longPath, &buffer[0], capacity)
	if errors.Is(err, errorNotSupported) {
		t.Skip("8.3 short-name capability unavailable")
	}
	if err != nil || n == 0 || n >= capacity {
		t.Fatalf("short-name probe failed: n=%d err=%v", n, err)
	}
	shortPath := syscall.UTF16ToString(buffer[:n])
	alias := filepath.Base(shortPath)
	if alias == longName {
		t.Skip("8.3 short-name capability unavailable")
	}
	actual, err := os.Stat(filepath.Join(root, longName))
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.Stat(shortPath)
	if err != nil || !os.SameFile(actual, other) {
		t.Fatalf("actual 8.3 alias not established: %v", err)
	}
	toolAliasRefused(t, root, longName, alias)
	t.Log("observed actual 8.3 alias; selected and declared aliases rejected before content open")
}
