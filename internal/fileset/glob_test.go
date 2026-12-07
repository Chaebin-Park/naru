package fileset

import "testing"

func TestMatcher(t *testing.T) {
	cases := []struct {
		pattern string
		path    string
		want    bool
	}{
		{"*.go", "main.go", true},
		{"*.go", "cmd/main.go", false}, // anchored at root
		{"**/*.go", "main.go", true},   // "**/" matches zero directories
		{"**/*.go", "a/b/c.go", true},
		{"**/*.go", "a/b/c.gox", false},
		{"src/**", "src/a/b.txt", true},
		{"src/**", "srcx/a.txt", false},
		{"go.mod", "go.mod", true},
		{"go.mod", "sub/go.mod", false},
		{"a?.txt", "ab.txt", true},
		{"a?.txt", "a/.txt", false},
		{"./docs/*.md", "docs/x.md", true},
		{"**", "anything/at/all", true},
		{"file.name+[x]", "file.name+[x]", true}, // regexp metacharacters are literal
	}
	for _, c := range cases {
		m, err := NewMatcher([]string{c.pattern})
		if err != nil {
			t.Fatalf("NewMatcher(%q): %v", c.pattern, err)
		}
		if got := m.Match(c.path); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func TestMatcherUnicode(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		path    string
		want    bool
	}{
		{"literal", "private/λ.txt", "private/λ.txt", true},
		{"different_literal", "private/λ.txt", "private/μ.txt", false},
		{"no_byte_reencoding", "private/λ.txt", "private/Î».txt", false},
		{"korean_literal", "한글/입력.txt", "한글/입력.txt", true},
		{"relative_prefix", "./한글/*.txt", "한글/입력.txt", true},
		{"star_empty", "private/λ*.txt", "private/λ.txt", true},
		{"star_unicode", "private/λ*.txt", "private/λ한글.txt", true},
		{"star_no_slash", "private/λ*.txt", "private/λ/한글.txt", false},
		{"question_unicode", "private/λ?.txt", "private/λ한.txt", true},
		{"question_one_rune", "private/λ?.txt", "private/λ한글.txt", false},
		{"question_no_slash", "private/λ?.txt", "private/λ/.txt", false},
		{"ascii_question_unicode", "?.txt", "λ.txt", true},
		{"ascii_question_one_rune", "?.txt", "한글.txt", false},
		{"globstar_zero_directories", "λ/**/*.txt", "λ/한글.txt", true},
		{"globstar_directories", "λ/**/*.txt", "λ/μ/한글.txt", true},
		{"globstar_unicode_literal", "**/λ.txt", "한글/λ.txt", true},
		{"globstar_root_literal", "**/λ.txt", "λ.txt", true},
		{"globstar_suffix", "λ/**", "λ/μ/한글.txt", true},
		{"anchored", "λ.txt", "private/λ.txt", false},
		{"no_normalization", "한.txt", "한.txt", false},
		{"replacement_character", "�.txt", "�.txt", true},
		{"regexp_punctuation", `λ.+()|[μ]{}^$\`, `λ.+()|[μ]{}^$\`, true},
		{"regexp_punctuation_wildcard", `λ.+()|[μ]{}^$\*.txt`, `λ.+()|[μ]{}^$\한글.txt`, true},
		{"regexp_dot_literal", "λ.txt", "λxtxt", false},
		{"regexp_brackets_literal", "λ[μ].txt", "λμ.txt", false},
		{"regexp_plus_literal", "λ+.txt", "λλ.txt", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := NewMatcher([]string{tc.pattern})
			if err != nil {
				t.Fatalf("NewMatcher(%q): %v", tc.pattern, err)
			}
			if got := m.Match(tc.path); got != tc.want {
				t.Errorf("Match(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
			}
		})
	}
}

func TestMatcherRejectsInvalidUTF8(t *testing.T) {
	for _, pattern := range []string{"private/\xff.txt", "private/\xc0\xaf.txt", "private/\xe2\x82*.txt", "private/λ\xff?.txt"} {
		m, err := NewMatcher([]string{"**", pattern})
		if err == nil || m != nil {
			t.Errorf("NewMatcher(%q) = %v, %v; want no matcher and an error", pattern, m, err)
		}
	}
}

func TestEmptyMatcherMatchesNothing(t *testing.T) {
	m, _ := NewMatcher(nil)
	if m.Match("a.go") {
		t.Fatal("empty matcher matched")
	}
}
