package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
)

func readInputsReport(t *testing.T, r result) inputsReport {
	t.Helper()
	var report inputsReport
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil || report.Schema != 1 || r.stderr != "" {
		t.Fatalf("invalid JSON report: %v %+v", err, r)
	}
	return report
}

func TestInputsPreview(t *testing.T) {
	for _, useGit := range []bool{false, true} {
		t.Run(fmt.Sprint(useGit), func(t *testing.T) {
			root := newProject(t, useGit)
			write(t, root, ".naru/config.yaml", `version: 1
default_mode: code
modes:
  code: [test]
checks:
  test:
    run: touch should-not-run
    inputs: ["src/**", "go.mod", "package-lock.json", "build.gradle"]
exclude: ["src/generated/**"]
`)
			for _, path := range []string{"go.mod", "package-lock.json", "build.gradle", "src/generated/code.go", "notes.md"} {
				write(t, root, path, "original")
			}
			write(t, root, ".gitignore", "src/ignored.txt\n")
			write(t, root, "src/ignored.txt", "ignored by Git only")
			originals := map[string]string{
				"build.gradle": "original", "go.mod": "original", "package-lock.json": "original",
				"src/value.txt": "bad\n", "src/ignored.txt": "ignored by Git only",
			}
			cfg, err := config.Load(root)
			if err != nil {
				t.Fatal(err)
			}
			digest := func() fileset.Digest {
				t.Helper()
				d, err := fileset.Compute(root, cfg.Checks["test"].Inputs, cfg.Exclude, cfg.Fingerprint("test"))
				if err != nil {
					t.Fatal(err)
				}
				return d
			}
			r := run(t, filepath.Join(root, "src"), "", "inputs", "--json", "test")
			report := readInputsReport(t, r)
			want := []string{"build.gradle", "go.mod", "package-lock.json", "src/value.txt"}
			if !useGit {
				want = []string{"build.gradle", "go.mod", "package-lock.json", "src/ignored.txt", "src/value.txt"}
			}
			before := digest()
			if r.code != 0 || report.Error != nil || report.Selection == nil || !reflect.DeepEqual(report.Selection.Files, want) || len(want) != before.FileCount || report.Selection.Source != before.Source {
				t.Fatalf("selection differs from hashing: %+v %s", before, r.stdout)
			}
			if !reflect.DeepEqual(report.Selection.Excluded, []string{"src/generated/code.go"}) {
				t.Fatalf("excluded files: %s", r.stdout)
			}
			for _, path := range want {
				write(t, root, path, "changed")
				if digest().Hash == before.Hash {
					t.Fatalf("previewed input did not invalidate digest: %s", path)
				}
				write(t, root, path, originals[path])
			}
			write(t, root, "src/new.txt", "new")
			added := readInputsReport(t, run(t, root, "", "inputs", "--json", "test"))
			if len(added.Selection.Files) != len(want)+1 || digest().Hash == before.Hash {
				t.Fatal("new input was not selected and hashed")
			}
			if err := os.Remove(filepath.Join(root, "src/value.txt")); err != nil {
				t.Fatal(err)
			}
			removed := readInputsReport(t, run(t, root, "", "inputs", "--json", "test"))
			if len(removed.Selection.Files) != len(want) {
				t.Fatal("deleted input remains in preview")
			}
			for _, path := range []string{"should-not-run", ".naru/state", ".naru/receipts"} {
				if _, err := os.Lstat(filepath.Join(root, path)); !os.IsNotExist(err) {
					t.Fatalf("preview executed a check or wrote state at %s: %v", path, err)
				}
			}
		})
	}
}

func TestInputsPreviewBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		code         int
		args         []string
		setup        func(string)
	}{
		{"empty", "empty_inputs", 1, []string{"has-readme"}, nil},
		{"unknown", "unknown_check", 64, []string{"unknown"}, nil},
		{"missing-name", "usage", 64, nil, nil},
		{"extra-name", "usage", 64, []string{"has-ok", "extra"}, nil},
		{"invalid-config", "invalid_config", 64, []string{"has-ok"}, func(root string) { write(t, root, ".naru/config.yaml", "version: nope") }},
		{"missing-config", "missing_config", 64, []string{"has-ok"}, func(root string) {
			if err := os.Remove(filepath.Join(root, ".naru/config.yaml")); err != nil {
				t.Fatal(err)
			}
		}},
		{"listing-error", "listing_error", 70, []string{"has-ok"}, func(root string) { write(t, root, ".git", "broken git file") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newProject(t, false)
			if tc.setup != nil {
				tc.setup(root)
			}
			for _, jsonFlag := range []bool{false, true} {
				args := []string{"inputs"}
				if jsonFlag {
					args = append(args, "--json")
				}
				r := run(t, root, "", append(args, tc.args...)...)
				if r.code != tc.code {
					t.Fatalf("exit: %+v", r)
				}
				if jsonFlag {
					report := readInputsReport(t, r)
					if report.Error == nil || report.Error.Code != tc.reason {
						t.Fatalf("wrong diagnostic: %s", r.stdout)
					}
				} else if r.stderr == "" {
					t.Fatal("text failure needs an actionable message")
				}
			}
		})
	}
	root := newProject(t, false)
	for i := 0; i < 65; i++ {
		write(t, root, fmt.Sprintf("src/file%03d.txt", i), "data")
	}
	text := run(t, root, "", "inputs", "has-ok")
	full := readInputsReport(t, run(t, root, "", "inputs", "--json", "has-ok"))
	if text.code != 0 || strings.Count(text.stdout, "\n") > 30 || !strings.Contains(text.stdout, "46 more paths omitted") || len(full.Selection.Files) != 66 {
		t.Fatalf("unbounded or truncated output: %+v", text)
	}
	write(t, root, ".naru/state/secret.go", "private state")
	write(t, root, ".naru/config.yaml", strings.ReplaceAll(projectConfig, "src/**", "**"))
	report := readInputsReport(t, run(t, root, "", "inputs", "--json", "has-ok"))
	for _, path := range report.Selection.Files {
		if strings.HasPrefix(path, ".naru/") || filepath.IsAbs(path) {
			t.Fatalf("reserved or absolute path selected: %s", path)
		}
	}
	for _, args := range [][]string{{"inputs", "has-ok"}, {"inputs", "--json", "has-ok"}} {
		if code := Run(args, Env{Dir: root, Stdout: brokenOutput{}, Stderr: io.Discard}); code != exitInternal {
			t.Fatalf("output failure reported success: %v exit %d", args, code)
		}
	}
	for _, args := range [][]string{{"inputs", "has-readme"}, {"inputs", "missing"}, {"inputs"}} {
		if code := Run(args, Env{Dir: root, Stdout: brokenOutput{}, Stderr: brokenOutput{}}); code != exitInternal {
			t.Fatalf("diagnostic output failure: %v exit %d", args, code)
		}
	}
}
