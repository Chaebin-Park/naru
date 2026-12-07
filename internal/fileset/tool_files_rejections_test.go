package fileset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolArtifactBindingRejections(t *testing.T) {
	t.Run("excluded", func(t *testing.T) {
		root := toolFixture(t)
		for _, include := range [][]string{{"input.txt"}, {"**"}} {
			for _, links := range []bool{false, true} {
				toolRefused(t, root, include, []string{"tools/**"}, []string{"tools/checker"}, links, string(bindingRejected))
			}
		}
	})
	t.Run("reserved", func(t *testing.T) {
		for _, name := range []string{".naru/private", ".git/private", "sub/.git/private"} {
			root := toolFixture(t)
			if strings.HasPrefix(name, ".git/") {
				symlinkGit(t, root, "init", "-q")
			}
			write(t, root, name, "PRIVATE_CONTENT")
			toolRefused(t, root, []string{"input.txt"}, nil, []string{name}, false, string(bindingRejected))
		}
	})
	for _, tracked := range []bool{false, true} {
		name := "ignored_untracked"
		if tracked {
			name = "tracked_ignored"
		}
		t.Run(name, func(t *testing.T) {
			root := toolFixture(t)
			symlinkGit(t, root, "init", "-q")
			write(t, root, ".gitignore", "tools/**\n")
			if !tracked {
				toolRefused(t, root, []string{"input.txt"}, nil, []string{"tools/checker"}, false, string(bindingRejected))
				return
			}
			symlinkGit(t, root, "add", "-f", "--", "tools/checker")
			if d := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false); d.FileCount != 1 || d.Source != SourceGit {
				t.Fatalf("tracked ignore semantics: %+v", d)
			}
		})
	}
	t.Run("walk_ignore_file", func(t *testing.T) {
		root := toolFixture(t)
		write(t, root, ".gitignore", "tools/**\n")
		if d := toolDigest(t, root, []string{"input.txt"}, []string{"tools/checker"}, false); d.Source != SourceWalk {
			t.Fatalf("walk invented ignore behavior: %+v", d)
		}
	})
	t.Run("nested_repository", func(t *testing.T) {
		for _, metadata := range []string{".git", ".GIT", "directory"} {
			root := toolFixture(t)
			write(t, root, "nested/tool", "PRIVATE_CONTENT")
			if metadata == "directory" {
				symlinkGit(t, root, "init", "-q")
				symlinkGit(t, filepath.Join(root, "nested"), "init", "-q")
			} else {
				write(t, root, "nested/"+metadata, "gitdir: elsewhere\n")
			}
			toolRefused(t, root, []string{"input.txt"}, nil, []string{"nested/tool"}, false, string(bindingRejected))
			toolRefused(t, root, []string{"nested/tool"}, nil, []string{"tools/checker"}, false, string(bindingRejected))
		}
	})
	t.Run("selected_ancestor", func(t *testing.T) {
		root := toolRedirectedAncestor(t)
		toolRefused(t, root, []string{"alias/input.txt"}, nil, []string{"tools/checker"}, false, string(bindingRejected))
	})
	t.Run("tool_ancestor", func(t *testing.T) {
		root := toolRedirectedAncestor(t)
		toolRefused(t, root, []string{"input.txt"}, nil, []string{"alias/input.txt"}, false, string(bindingRejected))
	})
	t.Run("tool_symlink", func(t *testing.T) {
		root := toolFixture(t)
		toolLink(t, root, "linked-tool", "tools/checker")
		for _, links := range []bool{false, true} {
			toolRefused(t, root, []string{"input.txt"}, nil, []string{"linked-tool"}, links, string(bindingRejected))
		}
	})
	t.Run("directory", func(t *testing.T) {
		root := toolFixture(t)
		toolRefused(t, root, []string{"input.txt"}, nil, []string{"tools"}, false, string(bindingRejected))
	})
	t.Run("portable_names", func(t *testing.T) {
		root := toolFixture(t)
		for _, name := range []string{"checker*", "checker?", "a/../tools/checker", "tools\\checker", "tools/checker.", "tools/checker ", "tools/checker:stream", "NUL", "CONIN$", "COM¹", "bad\xff", "format\u200d"} {
			toolRefused(t, root, []string{"input.txt"}, nil, []string{name}, false, string(bindingRejected))
		}
	})
	t.Run("reserved_case", func(t *testing.T) {
		for _, name := range []string{".NARU/private", "nested/.GIT/private"} {
			root := toolFixture(t)
			write(t, root, name, "PRIVATE_CONTENT")
			toolRefused(t, root, []string{name}, nil, []string{"tools/checker"}, false, string(bindingRejected))
			toolRefused(t, root, []string{"input.txt"}, nil, []string{name}, false, string(bindingRejected))
		}
	})
	t.Run("before_open", func(t *testing.T) {
		root := toolFixture(t)
		opens := 0
		d, err := computeToolFiles(root, []string{"input.txt"}, nil, "", []string{"tools/checker"}, false, func(path string) (symlinkContent, error) {
			opens++
			return openSymlinkContent(path)
		})
		if err != nil || opens != 2 || d.FileCount != 1 {
			t.Fatalf("positive seam: %+v %v %d", d, err, opens)
		}
		// Even a last tool refusal must precede the first selected content open.
		toolRefused(t, root, []string{"input.txt"}, nil, []string{"tools/checker", "z-missing"}, false, string(bindingRejected))
		toolRefused(t, root, []string{"input.txt"}, nil, []string{"tools/CHECKER"}, false, string(bindingRejected))
		// Disappearance after successful preflight is unreadable, never omitted.
		for _, missing := range []string{"input.txt", "tools/checker"} {
			root := toolFixture(t)
			d, err := computeToolFiles(root, []string{"input.txt"}, nil, "", []string{"tools/checker"}, false, func(path string) (symlinkContent, error) {
				if filepath.Base(path) == filepath.Base(missing) {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
				return openSymlinkContent(path)
			})
			if d != (Digest{}) || BindingReason(err) != string(bindingUnreadable) || err.Error() != string(bindingUnreadable) {
				t.Fatalf("removed %s: %+v %v", missing, d, err)
			}
		}
	})
	t.Run("invalid_patterns", func(t *testing.T) {
		root := toolFixture(t)
		toolRefused(t, root, []string{"bad\xff"}, nil, []string{"tools/checker"}, false, string(bindingUnreadable))
		toolRefused(t, root, []string{"input.txt"}, []string{"bad\xff"}, []string{"tools/checker"}, false, string(bindingUnreadable))
	})
}

func toolRedirectedAncestor(t *testing.T) string {
	t.Helper()
	root := toolFixture(t)
	write(t, root, "alias/input.txt", "PRIVATE_CONTENT")
	symlinkGit(t, root, "init", "-q")
	symlinkGit(t, root, "add", "--", "alias/input.txt")
	if err := os.Rename(filepath.Join(root, "alias"), filepath.Join(root, "real")); err != nil {
		t.Fatal(err)
	}
	toolLink(t, root, "alias", "real")
	return root
}

func TestToolArtifactBindingUnicodeExclusions(t *testing.T) {
	cases := []struct{ name, path, exclude string }{
		{"literal", "private/λ.txt", "private/λ.txt"},
		{"star", "private/λ-data.txt", "private/λ*.txt"},
		{"question", "private/λμ.txt", "private/λ?.txt"},
		{"globstar_zero_directories", "private/λ/data.txt", "private/λ/**/*.txt"},
		{"globstar_directories", "private/λ/nested/data.txt", "private/λ/**/*.txt"},
		{"regexp_punctuation", "private/λ+[μ].txt", "private/λ+[μ].txt"},
	}
	for _, source := range []Source{SourceGit, SourceWalk} {
		t.Run(string(source), func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					root := toolFixture(t)
					write(t, root, tc.path, "PRIVATE_CONTENT")
					if source == SourceGit {
						symlinkGit(t, root, "init", "-q")
						symlinkGit(t, root, "add", "--", tc.path, "input.txt")
					}
					if d := toolDigest(t, root, []string{"input.txt"}, []string{tc.path}, false); d.Source != source || d.FileCount != 1 {
						t.Fatalf("Unicode eligible control: %+v", d)
					}
					for _, selection := range []struct{ name, pattern string }{{"tool_unselected", "input.txt"}, {"tool_selected", "**"}} {
						t.Run(selection.name, func(t *testing.T) {
							for _, links := range []bool{false, true} {
								toolRefused(t, root, []string{selection.pattern}, []string{tc.exclude}, []string{tc.path}, links, string(bindingRejected))
							}
						})
					}
				})
			}
		})
	}
}

func TestToolArtifactBindingSymlinkModes(t *testing.T) {
	for _, tc := range []struct{ name, target string }{
		{"dangling", "missing"}, {"absolute", "absolute"}, {"escaping", "../outside"},
		{"excluded", "target"}, {"directory_target", "dir"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := toolFixture(t)
			write(t, root, "target", "PRIVATE_CONTENT")
			write(t, root, "dir/file", "PRIVATE_CONTENT")
			target := tc.target
			if tc.name == "absolute" {
				target = filepath.Join(root, "target")
			}
			if tc.name == "escaping" {
				write(t, filepath.Dir(root), "outside", "PRIVATE_CONTENT")
			}
			toolLink(t, root, "link", target)
			opens := 0
			d, err := computeToolFiles(root, []string{"link"}, []string{"target", "dir/**"}, "fixture-salt", []string{"tools/checker"}, false, func(path string) (symlinkContent, error) {
				opens++
				if filepath.Base(path) != "checker" {
					t.Fatalf("tools-only followed target: %s", path)
				}
				return openSymlinkContent(path)
			})
			if err != nil || d.FileCount != 1 || opens != 1 {
				t.Fatalf("legacy link text refused: %+v %v opens=%d", d, err, opens)
			}
			toolRefused(t, root, []string{"link"}, []string{"target", "dir/**"}, []string{"tools/checker"}, true, string(bindingRejected))
		})
	}
	for _, links := range []bool{false, true} {
		name := "text_target_mutation"
		if links {
			name = "combined_target_mutation"
		}
		t.Run(name, func(t *testing.T) {
			root := toolFixture(t)
			write(t, root, "target", "before")
			toolLink(t, root, "link", "target")
			before := toolDigest(t, root, []string{"link"}, []string{"tools/checker"}, links)
			write(t, root, "target", "after")
			after := toolDigest(t, root, []string{"link"}, []string{"tools/checker"}, links)
			if (before.Hash != after.Hash) != links || after.FileCount != 1 {
				t.Fatalf("independent symlink mode=%v: %+v -> %+v", links, before, after)
			}
		})
	}
	t.Run("combined_reject", func(t *testing.T) {
		root := toolFixture(t)
		toolLink(t, root, "hop", "tools/checker")
		toolLink(t, root, "link", "hop")
		toolRefused(t, root, []string{"link"}, nil, []string{"tools/checker"}, true, string(bindingRejected))
		if toolDigest(t, root, []string{"link"}, []string{"tools/checker"}, false).FileCount != 1 {
			t.Fatal("tools-only chain text refused")
		}
	})
	t.Run("tool_symlink", func(t *testing.T) {
		root := toolFixture(t)
		toolLink(t, root, "link", "tools/checker")
		for _, links := range []bool{false, true} {
			toolRefused(t, root, []string{"input.txt"}, nil, []string{"link"}, links, string(bindingRejected))
		}
	})
}
