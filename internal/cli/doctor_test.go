package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/fileset"
)

func readDoctorReport(t *testing.T, r result) doctorReport {
	t.Helper()
	var report doctorReport
	if err := json.Unmarshal([]byte(r.stdout), &report); err != nil || report.Schema != 1 || report.Scope != "local-check-prerequisites" || r.stderr != "" {
		t.Fatalf("invalid doctor report: %v %+v", err, r)
	}
	return report
}

func TestDoctorReadOnly(t *testing.T) {
	root := newProject(t, false)
	probe := "bin/naru-doctor-probe"
	command := "#!/bin/sh\nprintf probed > \"$0.called\"\n"
	if runtime.GOOS == "windows" {
		probe += ".cmd"
		command = "@echo probed > \"%~f0.called\"\r\n"
	}
	write(t, root, probe, command)
	if err := os.Chmod(filepath.Join(root, filepath.FromSlash(probe)), 0o700); err != nil { // #nosec G302 -- Owner-only executable in t.TempDir proves LookPath availability without executing the probe.
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	write(t, root, ".naru/config.yaml", strings.Replace(projectConfig, "run: grep", "requires: {tools: [naru-doctor-probe]}\n    run: grep", 1))
	write(t, root, ".claude/settings.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"do-not-run-private-marker"}]}]}}`)
	write(t, root, ".codex/hooks.json", `{}`)
	before, err := fileset.Compute(root, []string{"**"}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	r := run(t, root, "", "doctor", "--json")
	report := readDoctorReport(t, r)
	if r.code != 0 || !report.Ready || report.Mode != "code" || report.ModeSource != "default" || len(report.Checks) != 1 || report.Checks[0].InputCount == nil || *report.Checks[0].InputCount != 1 {
		t.Fatalf("unexpected readiness: %+v", r)
	}
	if len(report.Hooks) != 2 || report.Hooks[0].State != "json_object" || strings.Contains(r.stdout, "do-not-run-private-marker") {
		t.Fatalf("hook content disclosed or misreported: %+v", report.Hooks)
	}
	text := run(t, root, "", "doctor")
	if text.code != r.code || !strings.Contains(text.stdout, "ready=true") || !strings.Contains(text.stdout, "were not verified") {
		t.Fatalf("text/JSON parity: %+v", text)
	}
	after, err := fileset.Compute(root, []string{"**"}, nil, "")
	if err != nil || after.Hash != before.Hash {
		t.Fatalf("doctor modified project files: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".naru"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "config.yaml" {
		t.Fatalf("doctor ran a check or wrote state: %v %v", entries, err)
	}
	// Mode precedence remains compatible, while an unreadable stored mode is diagnosed.
	write(t, root, "README.md", "docs")
	write(t, root, ".naru/state/mode", "docs")
	stored := readDoctorReport(t, run(t, root, "", "doctor", "--json"))
	flag := readDoctorReport(t, run(t, root, "", "doctor", "--mode", "code", "--json"))
	if stored.Mode != "docs" || stored.ModeSource != "stored" || flag.Mode != "code" || flag.ModeSource != "flag" {
		t.Fatalf("mode precedence: %+v %+v", stored, flag)
	}
	t.Setenv("NARU_MODE", "code")
	for _, args := range [][]string{{"doctor", "--json"}, {"doctor", "--json", "--mode", "docs"}} {
		var out, errors bytes.Buffer
		code := Run(args, Env{Dir: root, Stdout: &out, Stderr: &errors})
		r := readDoctorReport(t, result{code, out.String(), errors.String()})
		wantMode, wantSource := "code", "env"
		if len(args) > 2 {
			wantMode, wantSource = "docs", "flag"
		}
		if code != 0 || r.Mode != wantMode || r.ModeSource != wantSource {
			t.Fatalf("environment mode precedence: %+v", r)
		}
	}
}

func TestDoctorBoundaries(t *testing.T) {
	otherOS := "windows"
	if runtime.GOOS == "windows" {
		otherOS = "linux"
	}
	for _, tc := range []struct {
		name, reason string
		code         int
		args         []string
		setup        func(*testing.T, string)
	}{
		{"empty", "empty_inputs", 1, []string{"--mode", "docs"}, nil},
		{"unknown-mode", "unknown_mode", 64, []string{"--mode", "missing"}, nil},
		{"extra-argument", "usage", 64, []string{"extra"}, nil},
		{"missing-tool", "missing_tool", 1, nil, func(t *testing.T, root string) {
			write(t, root, ".naru/config.yaml", strings.Replace(projectConfig, "run: grep", "requires: {tools: [naru-doctor-unavailable-94387]}\n    run: grep", 1))
		}},
		{"unsupported-os", "unsupported_platform", 1, nil, func(t *testing.T, root string) {
			write(t, root, ".naru/config.yaml", strings.Replace(projectConfig, "run: grep", "requires: {os: ["+otherOS+"]}\n    run: grep", 1))
		}},
		{"missing-workdir", "workdir_unavailable", 1, nil, func(t *testing.T, root string) {
			write(t, root, ".naru/config.yaml", strings.Replace(projectConfig, "run: grep", "workdir: missing\n    run: grep", 1))
		}},
		{"invalid-config", "invalid_config", 64, nil, func(t *testing.T, root string) { write(t, root, ".naru/config.yaml", "version: invalid") }},
		{"missing-config", "missing_config", 64, nil, func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, ".naru/config.yaml")); err != nil {
				t.Fatal(err)
			}
		}},
		{"unreadable-mode", "mode_read_error", 70, nil, func(t *testing.T, root string) {
			if err := os.MkdirAll(filepath.Join(root, ".naru/state/mode"), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"listing-error", "listing_error", 70, nil, func(t *testing.T, root string) { write(t, root, ".git", "broken git file") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newProject(t, false)
			if tc.setup != nil {
				tc.setup(t, root)
			}
			args := append([]string{"doctor", "--json"}, tc.args...)
			r := run(t, root, "", args...)
			report := readDoctorReport(t, r)
			if r.code != tc.code || report.Ready {
				t.Fatalf("false readiness or wrong exit: %+v", r)
			}
			reason := ""
			if report.Error != nil {
				reason = report.Error.Code
			} else if len(report.Checks) > 0 && len(report.Checks[0].Issues) > 0 {
				reason = report.Checks[0].Issues[0].Code
			}
			if reason != tc.reason {
				t.Fatalf("want %s: %s", tc.reason, r.stdout)
			}
			text := run(t, root, "", append([]string{"doctor"}, tc.args...)...)
			if text.code != r.code || text.stdout+text.stderr == "" {
				t.Fatalf("text/JSON exit mismatch: %+v %+v", text, r)
			}
		})
	}
	root := newProject(t, false)
	for _, content := range []string{"{", "null", "[]", strings.Repeat(" ", (1<<20)+1)} {
		write(t, root, ".claude/settings.json", content)
		r := run(t, root, "", "doctor", "--json")
		report := readDoctorReport(t, r)
		if r.code != 0 || !report.Ready || report.Hooks[0].State == "json_object" || len(report.Warnings) == 0 {
			t.Fatalf("optional invalid hook must be advisory: %s", r.stdout)
		}
	}
	for _, args := range [][]string{{"doctor"}, {"doctor", "--json"}, {"doctor", "--mode", "docs"}, {"doctor", "--mode", "missing"}} {
		if code := Run(args, Env{Dir: root, Stdout: brokenOutput{}, Stderr: brokenOutput{}}); code != exitInternal {
			t.Fatalf("output failure: %v exit %d", args, code)
		}
	}
	if code := Run([]string{"doctor", "--json"}, Env{Dir: root, Stdout: brokenOutput{}, Stderr: io.Discard}); code != exitInternal {
		t.Fatalf("JSON output failure exit %d", code)
	}
}

func TestDoctorShare(t *testing.T) {
	root := newProject(t, false)
	const secret = "privateMarker987"
	write(t, root, ".claude/settings.json", secret)
	write(t, root, ".naru/config.yaml", strings.ReplaceAll(projectConfig, "has-ok", secret))
	check := func(code, checks, issues int) {
		t.Helper()
		r := run(t, root, "", "doctor", "--share")
		var m map[string]any
		if r.code != code || r.stderr != "" || strings.Contains(r.stdout, secret) || json.Unmarshal([]byte(r.stdout), &m) != nil || len(m) != 7 || m["schema"] != float64(1) || m["scope"] != "prerequisite-summary" || m["ready"] != (code == 0) || m["exit_code"] != float64(code) || m["checks"] != float64(checks) || m["issues"] != float64(issues) {
			t.Fatalf("summary: %+v", r)
		}
		if _, ok := m["warnings"].(float64); !ok {
			t.Fatal("missing warning count")
		}
	}
	check(0, 1, 0)
	if err := os.Remove(filepath.Join(root, "src/value.txt")); err != nil {
		t.Fatal(err)
	}
	check(1, 1, 1)
	write(t, root, ".naru/config.yaml", secret+": [")
	check(64, 0, 0)
	if r := run(t, root, "", "doctor", "--share", "--"+secret); r.code != 64 || strings.Contains(r.stderr+r.stdout, secret) {
		t.Fatal(r)
	}
}
