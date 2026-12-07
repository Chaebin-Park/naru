package fileset

import "testing"

func TestSymlinkFileBindingUnicodeExclusions(t *testing.T) {
	// Unaccented Greek names keep the same spelling under macOS normalization.
	cases := []struct {
		name, target, exclude string
	}{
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
					root := t.TempDir()
					write(t, root, tc.target, "PRIVATE_CONTENT")
					symlinkFixture(t, root, "input.txt", tc.target)
					if source == SourceGit {
						symlinkGit(t, root, "init", "-q")
						symlinkGit(t, root, "add", "--", "input.txt", tc.target)
					}
					// Establish that the exact target is eligible without exclusions.
					if d := symlinkDigest(t, root, "input.txt"); d.Source != source || d.FileCount != 1 {
						t.Fatalf("source/count: %+v", d)
					}
					for _, selection := range []struct{ name, pattern string }{
						{"target_unselected", "input.txt"},
						{"target_selected", "**"},
					} {
						t.Run(selection.name, func(t *testing.T) {
							symlinkRefused(t, root, []string{selection.pattern}, []string{tc.exclude}, "binding_target_rejected")
						})
					}
				})
			}
		})
	}
}

func TestSymlinkFileBindingInvalidUTF8Patterns(t *testing.T) {
	root := symlinkPair(t)
	for _, tc := range []struct {
		name             string
		include, exclude []string
	}{
		{"include", []string{"input\xff.txt"}, nil},
		{"exclude", []string{"input.txt"}, []string{"target\xff.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symlinkRefused(t, root, tc.include, tc.exclude, "binding_input_unreadable")
		})
	}
}
