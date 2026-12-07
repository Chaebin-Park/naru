package fileset

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func toolFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "input.txt", "input\n")
	write(t, root, "tools/checker", "tool\n")
	return root
}

// Required tool-binding fixtures never turn a setup failure into a pass/skip.
func toolLink(t *testing.T, root, name, target string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.FromSlash(target), path); err != nil {
		t.Fatalf("required tool-binding symlink fixture: %v", err)
	}
}

func toolDigest(t *testing.T, root string, include, paths []string, links bool) Digest {
	t.Helper()
	d, err := ComputeToolFiles(root, include, nil, "fixture-salt", paths, links)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func toolRefused(t *testing.T, root string, include, exclude, paths []string, links bool, reason string) {
	t.Helper()
	opens := 0
	d, err := computeToolFiles(root, include, exclude, "fixture-salt", paths, links, func(string) (symlinkContent, error) {
		opens++
		return nil, errors.New("PRIVATE_CONTENT_OPEN_CANARY")
	})
	if d != (Digest{}) || BindingReason(err) != reason || opens != 0 {
		t.Fatalf("want %s before content open: digest=%+v err=%v opens=%d", reason, d, err, opens)
	}
	if err.Error() != reason || errors.Unwrap(err) != nil {
		t.Fatalf("unsafe diagnostic: %v", err)
	}
}

func TestValidateToolPaths(t *testing.T) {
	valid := [][]string{
		{"checker"}, {" space dir/한글 λ+[μ]{x}"}, {strings.Repeat("a", 1024)},
		{strings.Repeat("λ", 512)}, {strings.Repeat("a/", 127) + "a"},
		{"caf\u00e9", "cafe\u0301"}, {"sub/.naru/checker"},
		{"COM0", "COM10", "LPT0", "LPT10", "COMLPT1", "LPTCOM1"},
	}
	maxTools := make([]string, 32)
	for i := range maxTools {
		maxTools[i] = fmt.Sprintf("tool-%02d", i)
	}
	valid = append(valid, maxTools)
	for _, paths := range valid {
		before := append([]string{}, paths...)
		if err := ValidateToolPaths(paths); err != nil || !reflect.DeepEqual(paths, before) {
			t.Fatalf("valid paths changed or rejected: %q %v", paths, err)
		}
	}
	invalid := []string{"", ".", "..", "/a", "a/", "a//b", "a/./b", "a/../b", "a\\b", "C:relative", "C:/absolute", "//server/share", `\\?\C:\x`, "a:b", "a<", "a>", "a\"", "a|", "a?", "a*", "a.", "a ", "a\x00", "a\n", "a\x7f", "a\u200d", "a\u2066", "a\xff", "CON", "con.txt", "PRN.ext", "AUX", "NUL.tar.gz", "CONIN$", "conout$.txt", "COM1", "com9.ext", "LPT1.txt", "lpt9", "COM¹.txt", "COM²", "LPT³", ".git", "sub/.GiT/a", ".NARU/a"}
	for _, path := range invalid {
		if err := ValidateToolPaths([]string{path}); BindingReason(err) != string(bindingRejected) || err.Error() != string(bindingRejected) {
			t.Errorf("invalid path %q: %v", path, err)
		}
	}
	for _, paths := range [][]string{{"a", "a"}, {"a", "A"}, {"k", "K"}, {"σ", "ς"}} {
		if err := ValidateToolPaths(paths); BindingReason(err) != string(bindingRejected) {
			t.Errorf("fold collision %q: %v", paths, err)
		}
	}
	for _, paths := range [][]string{nil, {}, append(maxTools, "extra"), {strings.Repeat("a", 1025)}, {strings.Repeat("λ", 513)}, {strings.Repeat("a/", 128) + "a"}} {
		if err := ValidateToolPaths(paths); BindingReason(err) != string(bindingLimit) {
			t.Errorf("bound %q: %v", paths, err)
		}
		// Invalid declarations are rejected before even inspecting a missing root.
		toolRefused(t, filepath.Join(t.TempDir(), "absent"), nil, nil, paths, false, string(bindingLimit))
	}
}

func TestToolArtifactBinding(t *testing.T) {
	for _, source := range []Source{SourceGit, SourceWalk} {
		t.Run(string(source), func(t *testing.T) {
			root := toolFixture(t)
			if source == SourceGit {
				symlinkGit(t, root, "init", "-q")
				symlinkGit(t, root, "add", "--", "input.txt", "tools/checker")
			}
			d := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
			if d.Source != source || d.FileCount != 1 {
				t.Fatalf("source/count: %+v", d)
			}
			write(t, root, "tools/checker", "changed\n")
			if toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false).Hash == d.Hash {
				t.Fatal("artifact mutation did not invalidate observation")
			}
		})
	}
	t.Run("outside_inputs", func(t *testing.T) {
		root := toolFixture(t)
		s, err := Select(root, []string{"input.txt"}, nil)
		if err != nil || !reflect.DeepEqual(s.Unmatched, []string{"tools/checker"}) {
			t.Fatalf("unselected artifact fixture: %+v %v", s, err)
		}
		before := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
		write(t, root, "tools/checker", "changed\n")
		after := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
		if before.Hash == after.Hash || before.FileCount != 1 || after.FileCount != 1 {
			t.Fatalf("outside-input freshness/count: %+v -> %+v", before, after)
		}
	})
	t.Run("tool_also_selected", func(t *testing.T) {
		root := toolFixture(t)
		var opens []string
		d, err := computeToolFiles(root, []string{"**"}, nil, "fixture-salt", []string{"tools/checker"}, false, func(path string) (symlinkContent, error) {
			opens = append(opens, filepath.Base(path))
			return openSymlinkContent(path)
		})
		if err != nil || d.FileCount != 2 || !reflect.DeepEqual(opens, []string{"input.txt", "checker", "checker"}) {
			t.Fatalf("overlap count/acquisitions: %+v %v %v", d, err, opens)
		}
	})
	t.Run("same_bytes", func(t *testing.T) {
		root := toolFixture(t)
		before := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
		if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
			t.Fatal(err)
		}
		write(t, root, "tools/checker", "tool\n")
		if after := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false); after != before {
			t.Fatalf("identity/mtime entered observation: %+v -> %+v", before, after)
		}
	})
	t.Run("content", func(t *testing.T) {
		root := toolFixture(t)
		before := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
		write(t, root, "tools/checker", "changed\n")
		if toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false) == before {
			t.Fatal("complete tool content not bound")
		}
		write(t, root, "tools/checker", "tool\n")
		if toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false) != before {
			t.Fatal("restoring bytes did not restore observation")
		}
	})
	t.Run("renamed", func(t *testing.T) {
		root := toolFixture(t)
		before := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false)
		if err := os.Rename(filepath.Join(root, "tools/checker"), filepath.Join(root, "tools/renamed")); err != nil {
			t.Fatal(err)
		}
		if toolDigest(t, root, []string{"input.txt"}, []string{"tools/renamed"}, false).Hash == before.Hash {
			t.Fatal("declaration path was not bound")
		}
	})
	t.Run("order", func(t *testing.T) {
		root := toolFixture(t)
		write(t, root, "tools/helper", "helper\n")
		paths := []string{"tools/helper", "tools/checker"}
		include, exclude := []string{"tools/helper", "input.txt"}, []string{"absent", "other"}
		beforePaths, beforeInc, beforeExc := append([]string{}, paths...), append([]string{}, include...), append([]string{}, exclude...)
		a, err := ComputeToolFiles(root, include, exclude, "fixture-salt", paths, false)
		if err != nil {
			t.Fatal(err)
		}
		b, err := ComputeToolFiles(root, []string{"input.txt", "tools/helper"}, exclude, "fixture-salt", []string{"tools/checker", "tools/helper"}, false)
		if err != nil || a != b || !reflect.DeepEqual(paths, beforePaths) || !reflect.DeepEqual(include, beforeInc) || !reflect.DeepEqual(exclude, beforeExc) {
			t.Fatalf("canonical order or mutation: %+v %+v %v", a, b, err)
		}
	})
	t.Run("space_unicode", func(t *testing.T) {
		root := toolFixture(t)
		write(t, root, "space dir/한글 λ.txt", "artifact")
		if d := toolDigest(t, root, []string{"input.txt"}, []string{"space dir/한글 λ.txt"}, false); d.FileCount != 1 {
			t.Fatalf("space/Unicode: %+v", d)
		}
	})
	t.Run("literal_names", func(t *testing.T) {
		root := toolFixture(t)
		write(t, root, "[checker]{one}", "literal")
		before := toolDigest(t, root, []string{"input.txt"}, []string{"[checker]{one}"}, false)
		write(t, root, "cone", "unrelated")
		if toolDigest(t, root, []string{"input.txt"}, []string{"[checker]{one}"}, false) != before {
			t.Fatal("literal tool path treated as a pattern")
		}
	})
	t.Run("root_alias", func(t *testing.T) {
		root := toolFixture(t)
		parent := t.TempDir()
		toolLink(t, parent, "alias", root)
		toolRootAlias(t, filepath.Join(parent, "alias"), root)
	})
	t.Run("empty", func(t *testing.T) {
		root := toolFixture(t)
		if d := toolDigest(t, root, []string{"absent"}, []string{"tools/checker"}, false); d.FileCount != 0 || d.Hash != "sha256:849e16e25c79b7c2f2150fa51759a301063d955a9451f1ef2e1c0112b37aeead" {
			t.Fatalf("tools rescued empty inputs: %+v", d)
		}
	})
	t.Run("hard_link", func(t *testing.T) {
		root := toolFixture(t)
		if err := os.Link(filepath.Join(root, "tools/checker"), filepath.Join(root, "tools/hard")); err != nil {
			t.Fatal(err)
		}
		before := toolDigest(t, root, []string{"input.txt"}, []string{"tools/hard"}, false)
		write(t, root, "tools/checker", "changed\n")
		if toolDigest(t, root, []string{"input.txt"}, []string{"tools/hard"}, false).Hash == before.Hash {
			t.Fatal("eligible hard-link artifact not bound")
		}
	})
	t.Run("literal_vectors", testToolLiteralVectors)
}

func toolRootAlias(t *testing.T, alias, target string) {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(alias)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(resolved)
	if err != nil {
		t.Fatal(err)
	}
	// symlinkPlain includes raw Windows attributes, independent of FileMode and
	// pathname normalization. Only an actual plain target may be accepted.
	if !symlinkPlain(info, os.ModeDir) {
		toolRefused(t, alias, []string{"input.txt"}, nil, []string{"tools/checker"}, false, string(bindingRejected))
		return
	}
	plain, err := os.Lstat(target)
	if err != nil || !os.SameFile(info, plain) {
		t.Fatalf("resolved root is not actual plain target: %v", err)
	}
	got := toolDigest(t, alias, []string{"input.txt"}, []string{"tools/checker"}, false)
	want := toolDigest(t, target, []string{"input.txt"}, []string{"tools/checker"}, false)
	if got != want || got.FileCount != 1 {
		t.Fatalf("resolved root observations differ: %+v %+v", got, want)
	}
}

func testToolLiteralVectors(t *testing.T) {
	// Frozen independently with Python hashlib, not production framing helpers.
	vectors := []struct{ name, hash string }{
		{"ordinary", "sha256:15a84d3e26b48f24eb48f2f877a47c83c255bec73202712af959c9311fb4df3c"},
		{"ordered_tools", "sha256:9b68e16f9367620fb82cbd29af147e88588f5eb213fb118b0dcc9ab255bf87b7"},
		{"empty_selection", "sha256:849e16e25c79b7c2f2150fa51759a301063d955a9451f1ef2e1c0112b37aeead"},
		{"tool_changed", "sha256:eb8688cd2545c8c91b50c56532fae9f7f4c75c639bcd5c7306855d5d97d4840e"},
		{"tool_renamed", "sha256:d651695362704a53de4954ee17a79d23bead64ec2bf8d724fb6ad243b7558e66"},
		{"tool_also_selected", "sha256:70eaa5e1445de2dd547ed17c07e526f2890ca4322b35b6ed10cc9a8239f68b15"},
		{"tools_only_link_text", "sha256:a616916a03d79dc280016d9d86b9c8d61b820b7c57e2300c65b00af509dc5a3c"},
		{"combined", "sha256:ef3c39e69887c49b812383c109a60afa3a5d40a909f6cedaef07d775afa322d6"},
		{"triple_role", "sha256:abdfaf493133ec2cc21825513ccc05e6d7d214acd8ed52f602c4ee67fa670e6b"},
	}
	if runtime.GOOS != "windows" {
		vectors = append(vectors, struct{ name, hash string }{"tool_executable", "sha256:ca6631277a596ad05626ce126a12e448db5ed374a1aa1c5ac11424bfecddee19"})
	}
	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			root := toolFixture(t)
			include, paths, links, count := []string{"input.txt"}, []string{"tools/checker"}, false, 1
			switch tc.name {
			case "ordered_tools":
				write(t, root, "tools/helper", "helper\n")
				paths = []string{"tools/helper", "tools/checker"}
			case "empty_selection":
				include, count = []string{"absent"}, 0
			case "tool_changed":
				write(t, root, "tools/checker", "changed\n")
			case "tool_renamed":
				write(t, root, "tools/renamed", "tool\n")
				paths = []string{"tools/renamed"}
			case "tool_executable":
				if err := os.Chmod(filepath.Join(root, "tools/checker"), 0o700); err != nil { // #nosec G302 -- Test-owned executable metadata fixture.
					t.Fatal(err)
				}
			case "tool_also_selected":
				include, count = []string{"**"}, 2
			case "tools_only_link_text", "combined", "triple_role":
				if err := os.Remove(filepath.Join(root, "input.txt")); err != nil {
					t.Fatal(err)
				}
				toolLink(t, root, "input.txt", "tools/checker")
				links = tc.name != "tools_only_link_text"
				if tc.name == "triple_role" {
					include, count = []string{"**"}, 2
				}
			}
			d := toolDigest(t, root, include, paths, links)
			if d.Hash != tc.hash || d.FileCount != count {
				t.Fatalf("frozen vector: %+v want %s count=%d", d, tc.hash, count)
			}
		})
	}
}
