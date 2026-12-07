package fileset

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func symlinkFixture(t *testing.T, root, name, target string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.FromSlash(target), path); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("NARU_SYMLINK_ACCEPTANCE") != "1" {
			t.Skipf("file-link fixture unavailable outside mandatory acceptance: %v", err)
		}
		t.Fatalf("required symlink fixture: %v", err)
	}
}

func symlinkGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := gitCmd(root, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("required git fixture %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func symlinkDigest(t *testing.T, root string, include ...string) Digest {
	t.Helper()
	d, err := ComputeSymlinkFiles(root, include, nil, "fixture-salt")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func symlinkPair(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "target.txt", "alpha\n")
	symlinkFixture(t, root, "input.txt", "target.txt")
	return root
}

func symlinkRefused(t *testing.T, root string, include, exclude []string, reason string) {
	t.Helper()
	opens := 0
	d, err := computeSymlinkFiles(root, include, exclude, "fixture-salt", func(string) (symlinkContent, error) {
		opens++
		return nil, errors.New("CONTENT_OPEN_CANARY")
	})
	if BindingReason(err) != reason || d != (Digest{}) || opens != 0 {
		t.Fatalf("want %s before content open; digest=%+v error=%v opens=%d", reason, d, err, opens)
	}
	if err.Error() != reason || errors.Unwrap(err) != nil {
		t.Fatalf("unsafe bound diagnostic: %v", err)
	}
}

func TestSymlinkFileBinding(t *testing.T) {
	for _, source := range []Source{SourceGit, SourceWalk} {
		t.Run(string(source), func(t *testing.T) {
			root := symlinkPair(t)
			if source == SourceGit {
				symlinkGit(t, root, "init", "-q")
				symlinkGit(t, root, "add", "--", "target.txt", "input.txt")
			}
			d := symlinkDigest(t, root, "input.txt")
			if d.Source != source || d.FileCount != 1 {
				t.Fatalf("source/count: %+v", d)
			}
			write(t, root, "target.txt", "changed\n")
			if symlinkDigest(t, root, "input.txt").Hash == d.Hash {
				t.Fatal("target mutation did not change digest")
			}
		})
	}
	t.Run("outside_inputs", func(t *testing.T) {
		root := symlinkPair(t)
		selected, err := Select(root, []string{"input.txt"}, nil)
		if err != nil || len(selected.Unmatched) != 1 || selected.Unmatched[0] != "target.txt" {
			t.Fatalf("unselected target fixture: %+v, %v", selected, err)
		}
		before := symlinkDigest(t, root, "input.txt")
		write(t, root, "target.txt", "changed")
		if after := symlinkDigest(t, root, "input.txt"); before.Hash == after.Hash || after.FileCount != 1 {
			t.Fatalf("unselected target not bound: %+v -> %+v", before, after)
		}
	})
	t.Run("retarget", func(t *testing.T) {
		root := symlinkPair(t)
		write(t, root, "other.txt", "alpha\n")
		before := symlinkDigest(t, root, "input.txt")
		if err := os.Remove(filepath.Join(root, "input.txt")); err != nil {
			t.Fatal(err)
		}
		symlinkFixture(t, root, "input.txt", "other.txt")
		if symlinkDigest(t, root, "input.txt").Hash == before.Hash {
			t.Fatal("same-byte retarget must change identity")
		}
	})
	t.Run("content", func(t *testing.T) {
		root := symlinkPair(t)
		before := symlinkDigest(t, root, "input.txt")
		write(t, root, "target.txt", "beta\n")
		if symlinkDigest(t, root, "input.txt").Hash == before.Hash {
			t.Fatal("target bytes not bound")
		}
		write(t, root, "target.txt", "alpha\n")
		if symlinkDigest(t, root, "input.txt") != before {
			t.Fatal("restoring bytes did not restore digest")
		}
	})
	t.Run("same_bytes", func(t *testing.T) {
		root := symlinkPair(t)
		before := symlinkDigest(t, root, "input.txt")
		if err := os.Remove(filepath.Join(root, "target.txt")); err != nil {
			t.Fatal(err)
		}
		write(t, root, "target.txt", "alpha\n")
		if after := symlinkDigest(t, root, "input.txt"); after != before {
			t.Fatalf("inode identity entered digest: %+v -> %+v", before, after)
		}
	})
	t.Run("selected_target", func(t *testing.T) {
		root := symlinkPair(t)
		opens := 0
		d, err := computeSymlinkFiles(root, []string{"**"}, nil, "fixture-salt", func(path string) (symlinkContent, error) {
			opens++
			return openSymlinkContent(path)
		})
		if err != nil || d.FileCount != 2 || opens != 2 || d.Hash != "sha256:8d0a22e7a4e4fa343c234085dd93601ff871d89f157a3540084994d986256268" {
			t.Fatalf("selected target count/reads/digest: %+v, %v, opens=%d", d, err, opens)
		}
	})
	t.Run("relative_prefix", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "target.txt", "alpha\n")
		symlinkFixture(t, root, "sub/input.txt", "./.././target.txt")
		before := symlinkDigest(t, root, "sub/input.txt")
		if before.FileCount != 1 {
			t.Fatalf("prefix: %+v", before)
		}
		if err := os.Remove(filepath.Join(root, "sub/input.txt")); err != nil {
			t.Fatal(err)
		}
		symlinkFixture(t, root, "sub/input.txt", "../target.txt")
		if symlinkDigest(t, root, "sub/input.txt").Hash == before.Hash {
			t.Fatal("raw relative prefix must remain bound")
		}
	})
	t.Run("root_alias", func(t *testing.T) {
		parent := t.TempDir()
		root := filepath.Join(parent, "real")
		write(t, root, "target.txt", "alpha\n")
		symlinkFixture(t, root, "input.txt", "target.txt")
		symlinkFixture(t, parent, "alias", "real")
		if symlinkDigest(t, filepath.Join(parent, "alias"), "input.txt") != symlinkDigest(t, root, "input.txt") {
			t.Fatal("root alias changed identity")
		}
	})
	t.Run("space_unicode", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "space dir/한글 λ.txt", "content")
		symlinkFixture(t, root, "link name.txt", "space dir/한글 λ.txt")
		if d := symlinkDigest(t, root, "link name.txt"); d.FileCount != 1 {
			t.Fatalf("space/Unicode fixture: %+v", d)
		}
	})
	t.Run("ordinary", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "input.txt", "alpha\n")
		d := symlinkDigest(t, root, "input.txt")
		if d.Hash != "sha256:a47a88aba7f324dd4740eb47ad100681449e1ec2d9b748d787da5e790ed13971" || d.FileCount != 1 {
			t.Fatalf("ordinary vector: %+v", d)
		}
		legacy := mustCompute(t, root, []string{"input.txt"}, nil, "fixture-salt")
		if legacy.Hash == d.Hash {
			t.Fatal("bound domain must differ from legacy")
		}
		write(t, root, "input.txt", "beta\n")
		if symlinkDigest(t, root, "input.txt").Hash == d.Hash {
			t.Fatal("ordinary mutation not bound")
		}
	})
	t.Run("empty", func(t *testing.T) {
		root := symlinkPair(t)
		d := symlinkDigest(t, root, "absent.txt")
		if d.FileCount != 0 || d.Hash != "sha256:6cf117894b06320d305e6dfc633f06ee8a92092f9446dfc9e091008191dea491" {
			t.Fatalf("empty vector: %+v", d)
		}
	})
	t.Run("literal_vectors", func(t *testing.T) {
		// Independently generated with Python hashlib and decimal UTF-8 lengths.
		root := symlinkPair(t)
		if got := symlinkDigest(t, root, "input.txt").Hash; got != "sha256:2bb4bb7867197fa05fd05ddb473de981b336cc946abb6afdbbb354af6a29f14b" {
			t.Fatalf("link literal: %s", got)
		}
		write(t, root, "target.txt", "beta\n")
		if got := symlinkDigest(t, root, "input.txt").Hash; got != "sha256:512d1bcce670730aee7555ae8847d00790651f08e3a77cd47bdbf9d990af41ed" {
			t.Fatalf("changed literal: %s", got)
		}
		if runtime.GOOS != "windows" {
			write(t, root, "target.txt", "alpha\n")
			if err := os.Chmod(filepath.Join(root, "target.txt"), 0o700); err != nil { // #nosec G302 -- Owner-only executable metadata fixture; no group or other access.
				t.Fatal(err)
			}
			if got := symlinkDigest(t, root, "input.txt").Hash; got != "sha256:5f47e84074005509c9fa0cd0246358c1013905c6229112e14293ce4d2b69a7c5" {
				t.Fatalf("executable literal: %s", got)
			}
		}
	})
}

func TestSymlinkFileBindingRejections(t *testing.T) {
	t.Run("excluded", func(t *testing.T) {
		root := symlinkPair(t)
		for _, inputs := range [][]string{{"input.txt"}, {"**"}} {
			symlinkRefused(t, root, inputs, []string{"target.txt"}, string(bindingRejected))
		}
	})
	t.Run("reserved", func(t *testing.T) {
		for _, target := range []string{".naru/private.txt", ".git/private.txt", "sub/.git/private.txt"} {
			root := t.TempDir()
			write(t, root, target, "PRIVATE_CONTENT")
			if strings.HasPrefix(target, ".git/") {
				// A valid repository keeps List from failing before target validation.
				symlinkGit(t, root, "init", "-q")
			}
			symlinkFixture(t, root, "input.txt", target)
			symlinkRefused(t, root, []string{"input.txt"}, nil, string(bindingRejected))
		}
	})
	t.Run("ignored", func(t *testing.T) {
		root := symlinkPair(t)
		symlinkGit(t, root, "init", "-q")
		write(t, root, ".gitignore", "target.txt\n")
		symlinkRefused(t, root, []string{"input.txt"}, nil, string(bindingRejected))
		symlinkGit(t, root, "add", "-f", "--", "target.txt")
		if d := symlinkDigest(t, root, "input.txt"); d.FileCount != 1 {
			t.Fatalf("tracked target must remain eligible despite ignores: %+v", d)
		}
	})
	t.Run("nested_repository", func(t *testing.T) {
		for _, metadata := range []string{".git", ".GIT"} {
			root := t.TempDir()
			write(t, root, "nested/input.txt", "PRIVATE_CONTENT")
			write(t, root, "nested/"+metadata, "gitdir: elsewhere\n")
			symlinkRefused(t, root, []string{"nested/input.txt"}, nil, string(bindingRejected))
			symlinkFixture(t, root, "link.txt", "nested/input.txt")
			symlinkRefused(t, root, []string{"link.txt"}, nil, string(bindingRejected))
		}
		root := t.TempDir()
		write(t, root, "nested/input.txt", "content")
		symlinkGit(t, root, "init", "-q")
		symlinkGit(t, filepath.Join(root, "nested"), "init", "-q")
		symlinkRefused(t, root, []string{"nested/input.txt"}, nil, string(bindingRejected))
	})
	t.Run("selected_ancestor", func(t *testing.T) {
		root := symlinkRedirectedAncestor(t)
		symlinkRefused(t, root, []string{"alias/input.txt"}, nil, string(bindingRejected))
	})
	t.Run("target_ancestor", func(t *testing.T) {
		root := symlinkRedirectedAncestor(t)
		symlinkFixture(t, root, "link.txt", "alias/input.txt")
		symlinkRefused(t, root, []string{"link.txt"}, nil, string(bindingRejected))
	})
	for _, name := range []string{"chain", "cycle", "dangling", "directory", "escape", "absolute"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "target.txt", "content")
			target := "target.txt"
			switch name {
			case "chain":
				symlinkFixture(t, root, "chain.txt", target)
				target = "chain.txt"
			case "cycle":
				symlinkFixture(t, root, "chain.txt", "input.txt")
				target = "chain.txt"
			case "dangling":
				target = "absent.txt"
			case "directory":
				write(t, root, "dir/file.txt", "content")
				target = "dir"
			case "escape":
				write(t, filepath.Dir(root), "outside.txt", "PRIVATE_CONTENT")
				target = "../outside.txt"
			case "absolute":
				target = filepath.Join(root, "target.txt")
			}
			symlinkFixture(t, root, "input.txt", target)
			symlinkRefused(t, root, []string{"input.txt"}, nil, string(bindingRejected))
		})
	}
	t.Run("portable_names", testSymlinkPortableNames)
	t.Run("reserved_case", func(t *testing.T) {
		for _, target := range []string{".NARU/private.txt", "nested/.GIT/private.txt"} {
			root := t.TempDir()
			write(t, root, target, "PRIVATE_CONTENT")
			symlinkRefused(t, root, []string{target}, nil, string(bindingRejected))
			symlinkFixture(t, root, "input.txt", target)
			symlinkRefused(t, root, []string{"input.txt"}, nil, string(bindingRejected))
		}
	})
	t.Run("before_open", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "input.txt", "content")
		opens := 0
		d, err := computeSymlinkFiles(root, []string{"input.txt"}, nil, "", func(path string) (symlinkContent, error) {
			opens++
			return openSymlinkContent(path)
		})
		if err != nil || opens != 1 || d.FileCount != 1 {
			t.Fatalf("content seam positive control: %+v, %v, %d", d, err, opens)
		}
		for _, name := range []string{"INPUT.txt", "input.txt.", "input.txt ", "input.txt:stream"} {
			canonical, err := symlinkRoot(root)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := inspectSymlinkPath(canonical, name); BindingReason(err) != string(bindingRejected) {
				t.Fatalf("alias %q reached content eligibility: %v", name, err)
			}
		}
		// Removal after listing is an error, never a silently empty digest.
		d, err = computeSymlinkFiles(root, []string{"input.txt"}, nil, "", func(path string) (symlinkContent, error) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			return openSymlinkContent(path)
		})
		if d != (Digest{}) || BindingReason(err) != string(bindingUnreadable) {
			t.Fatalf("disappearing selected input: %+v, %v", d, err)
		}
	})
	t.Run("link_limit", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "target.txt", "")
		for i := 0; i < symlinkCountLimit; i++ {
			symlinkFixture(t, root, fmt.Sprintf("link-%03d", i), "target.txt")
		}
		if d := symlinkDigest(t, root, "link-*"); d.FileCount != symlinkCountLimit {
			t.Fatalf("boundary count: %+v", d)
		}
		symlinkFixture(t, root, "link-256", "target.txt")
		symlinkRefused(t, root, []string{"link-*"}, nil, string(bindingLimit))
	})
	t.Run("path_limit", func(t *testing.T) {
		for _, path := range []string{strings.Repeat("a", symlinkPathLimit+1), strings.Repeat("a/", symlinkDepthLimit) + "a"} {
			if _, err := symlinkPathParts(path); BindingReason(err) != string(bindingLimit) {
				t.Fatalf("selected path limit: %v", err)
			}
			if _, _, err := resolveSymlinkTarget("input.txt", path); BindingReason(err) != string(bindingLimit) {
				t.Fatalf("raw target limit: %v", err)
			}
		}
		parent := strings.Repeat("p/", 100) + "input.txt"
		if _, _, err := resolveSymlinkTarget(parent, strings.Repeat("p/", 28)+"target.txt"); BindingReason(err) != string(bindingLimit) {
			t.Fatalf("resolved path component limit: %v", err)
		}
		if _, err := symlinkPathParts(strings.Repeat("a/", 127) + "a"); err != nil {
			t.Fatalf("exact component boundary: %v", err)
		}
		root := t.TempDir()
		deep := strings.Repeat("a/", 128) + "input.txt"
		write(t, root, deep, "not read")
		symlinkRefused(t, root, []string{"**"}, nil, string(bindingLimit))
	})
	t.Run("sparse_limit", func(t *testing.T) {
		root := t.TempDir()
		symlinkSparse(t, root, "oversize.txt", symlinkFileLimit+1)
		symlinkRefused(t, root, []string{"oversize.txt"}, nil, string(bindingLimit))
		symlinkFixture(t, root, "input.txt", "oversize.txt")
		symlinkRefused(t, root, []string{"input.txt"}, nil, string(bindingLimit))
		root = t.TempDir()
		symlinkSparse(t, root, "a.txt", symlinkFileLimit)
		symlinkSparse(t, root, "b.txt", symlinkFileLimit)
		write(t, root, "c.txt", "x")
		symlinkRefused(t, root, []string{"**"}, nil, string(bindingLimit))
		// Repeated target acquisition consumes the same observation budget.
		root = t.TempDir()
		symlinkSparse(t, root, "target.txt", symlinkFileLimit)
		for _, name := range []string{"a", "b", "c"} {
			symlinkFixture(t, root, name, "target.txt")
		}
		symlinkRefused(t, root, []string{"a", "b", "c"}, nil, string(bindingLimit))
	})
	t.Run("stream_limits", testSymlinkStreamLimits)
	t.Run("read_close_errors", testSymlinkReadCloseErrors)
}

func symlinkRedirectedAncestor(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	symlinkGit(t, root, "init", "-q")
	write(t, root, "alias/input.txt", "PRIVATE_CONTENT")
	symlinkGit(t, root, "add", "--", "alias/input.txt")
	if err := os.Rename(filepath.Join(root, "alias"), filepath.Join(root, "real")); err != nil {
		t.Fatal(err)
	}
	symlinkFixture(t, root, "alias", "real")
	return root
}

func testSymlinkPortableNames(t *testing.T) {
	invalid := []string{"", ".", "..", "a//b", "/a", "a/./b", "a/../b", "a/", "a\\b", "a:b", "a<", "a>", "a\"", "a|", "a?", "a*", "a.", "a ", "a\x00", "a\n", "a\x7f", "a\u200d", "a\u2066", "a\xff", "CON", "con.txt", "PRN.ext", "AUX", "NUL.tar.gz", "CONIN$", "conout$.txt", "COM1", "com9.ext", "LPT1.txt", "lpt9", "COM¹.txt", "COM²", "LPT³"}
	root := t.TempDir()
	canonical, err := symlinkRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range invalid {
		if _, err := inspectSymlinkPath(canonical, name); BindingReason(err) != string(bindingRejected) {
			t.Errorf("selected name %q: %v", name, err)
		}
		// Prefix dots are allowed only before an ordinary target component.
		if name != "." && name != ".." && !strings.Contains(name, "\\") {
			if _, _, err := resolveSymlinkTarget("input.txt", name); BindingReason(err) != string(bindingRejected) {
				t.Errorf("target name %q: %v", name, err)
			}
		}
	}
	for _, name := range []string{"COM0", "COM10", "LPT0", "LPT10", "COMLPT1", "LPTCOM1", " space", "한글 λ.txt"} {
		if _, err := symlinkPathParts(name); err != nil {
			t.Errorf("valid portable name %q: %v", name, err)
		}
	}
	for _, raw := range []string{"C:relative", "C:/absolute", "//server/share/file", "dir/../target", "dir/./target", "./", "../target"} {
		if _, _, err := resolveSymlinkTarget("input.txt", raw); BindingReason(err) != string(bindingRejected) {
			t.Errorf("target syntax %q: %v", raw, err)
		}
	}
}

func symlinkSparse(t *testing.T, root, name string, size int64) {
	t.Helper()
	f, err := os.Create(filepath.Join(root, name)) // #nosec G304 -- Sparse test-owned fixture; no product content is read.
	if err != nil {
		t.Fatal(err)
	}
	if err := symlinkMakeSparse(f); err != nil {
		if closeErr := f.Close(); closeErr != nil {
			t.Errorf("close failed sparse fixture: %v", closeErr)
		}
		t.Fatalf("required sparse-file fixture: %v", err)
	}
	truncateErr := f.Truncate(size)
	if err := errors.Join(truncateErr, f.Close()); err != nil {
		t.Fatal(err)
	}
}

func testSymlinkStreamLimits(t *testing.T) {
	for _, tc := range []struct {
		content        string
		perFile, total int64
		want           string
	}{
		{"abcd", 4, 4, ""}, {"abcde", 4, 9, string(bindingLimit)},
		{"abcde", 9, 4, string(bindingLimit)}, {"", 0, 0, ""}, {"x", 4, 0, string(bindingLimit)},
	} {
		remaining := tc.total
		reader := strings.NewReader(tc.content)
		sum, err := symlinkStreamSum(reader, tc.perFile, &remaining)
		if BindingReason(err) != tc.want || (sum == "") != (tc.want != "") {
			t.Fatalf("bounded stream %+v: sum=%q err=%v", tc, sum, err)
		}
		consumed := int64(len(tc.content) - reader.Len())
		if consumed > min(tc.perFile, tc.total)+1 || tc.total-remaining != consumed {
			t.Fatalf("stream exceeded limit-plus-one or lost budget: %+v, %d", tc, consumed)
		}
	}
	remaining := int64(5)
	if _, err := symlinkStreamSum(strings.NewReader("abc"), 4, &remaining); err != nil {
		t.Fatal(err)
	}
	if sum, err := symlinkStreamSum(strings.NewReader("abc"), 4, &remaining); sum != "" || BindingReason(err) != string(bindingLimit) {
		t.Fatalf("total repeated-read budget: %q %v", sum, err)
	}
}

type symlinkFaultContent struct {
	info              fs.FileInfo
	reader            io.Reader
	statErr, closeErr error
	closed, reads     int
}

func (f *symlinkFaultContent) Stat() (fs.FileInfo, error) { return f.info, f.statErr }
func (f *symlinkFaultContent) Read(p []byte) (int, error) { f.reads++; return f.reader.Read(p) }
func (f *symlinkFaultContent) Close() error               { f.closed++; return f.closeErr }

type symlinkReadFailure struct{}

func (symlinkReadFailure) Read([]byte) (int, error) { return 0, errors.New("PRIVATE_READ_CANARY") }

func testSymlinkReadCloseErrors(t *testing.T) {
	root := t.TempDir()
	write(t, root, "input.txt", "content")
	info, err := os.Stat(filepath.Join(root, "input.txt"))
	if err != nil {
		t.Fatal(err)
	}
	dirInfo, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"open", "stat", "read", "close", "type", "nil_stat"} {
		f := &symlinkFaultContent{info: info, reader: strings.NewReader("content")}
		want := string(bindingUnreadable)
		switch kind {
		case "stat":
			f.statErr = errors.New("PRIVATE_STAT_CANARY")
		case "read":
			f.reader = symlinkReadFailure{}
		case "close":
			f.closeErr = errors.New("PRIVATE_CLOSE_CANARY")
		case "type":
			f.info = dirInfo
			want = string(bindingRejected)
		case "nil_stat":
			f.info = nil
		}
		d, err := computeSymlinkFiles(root, []string{"input.txt"}, nil, "", func(string) (symlinkContent, error) {
			if kind == "open" {
				return nil, errors.New("PRIVATE_OPEN_CANARY")
			}
			return f, nil
		})
		if d != (Digest{}) || BindingReason(err) != want || err.Error() != want {
			t.Fatalf("%s failure: %+v %v", kind, d, err)
		}
		if kind != "open" && f.closed != 1 {
			t.Fatalf("%s close calls: %d", kind, f.closed)
		}
		if (kind == "stat" || kind == "type" || kind == "nil_stat") && f.reads != 0 {
			t.Fatalf("%s read before stat acceptance", kind)
		}
	}
	if BindingReason(fmt.Errorf("safe wrapper: %w", bindingRejected)) != string(bindingRejected) || BindingReason(errors.New("binding_target_rejected")) != "" || BindingReason(bindingFailure("unknown")) != "" {
		t.Fatal("reason extraction accepts non-contract error or loses wrapped reason")
	}
	if d, err := ComputeSymlinkFiles(filepath.Join(root, "missing"), []string{"**"}, nil, ""); d != (Digest{}) || BindingReason(err) != string(bindingUnreadable) {
		t.Fatalf("real root failure: %+v %v", d, err)
	}
}
