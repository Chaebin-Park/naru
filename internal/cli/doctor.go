package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/environment"
	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/mode"
)

type doctorCheck struct {
	Check      string            `json:"check"`
	Workdir    string            `json:"workdir"`
	InputCount *int              `json:"input_count"`
	Source     fileset.Source    `json:"source"`
	Issues     []diagnosticError `json:"issues"`
}

type doctorHook struct {
	Path  string `json:"path"`
	State string `json:"state"`
}

type doctorReport struct {
	Schema     int               `json:"schema"`
	Scope      string            `json:"scope"`
	Ready      bool              `json:"ready"`
	Mode       string            `json:"mode"`
	ModeSource string            `json:"mode_source"`
	Checks     []doctorCheck     `json:"checks"`
	Hooks      []doctorHook      `json:"hooks"`
	Warnings   []diagnosticError `json:"warnings"`
	Error      *diagnosticError  `json:"error"`
}

func cmdDoctor(args []string, env Env) int {
	share := slices.Contains(args, "--share")
	if share {
		if len(args) != 1 {
			_, _ = fmt.Fprintln(env.Stderr, "Usage: naru doctor --share")
			return exitUsage
		}
		args = nil
	}
	fs := newFlags("doctor", env)
	asJSON := fs.Bool("json", false, "emit a versioned diagnostic report")
	modeFlag := fs.String("mode", "", "mode whose local prerequisites to inspect")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(env.Stderr, "Usage: naru doctor [--mode M] [--json] | naru doctor --share\nInspects local prerequisites without running checks, version probes, installation or repair.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	r := doctorReport{Schema: 1, Scope: "local-check-prerequisites", Checks: []doctorCheck{}, Hooks: []doctorHook{}, Warnings: []diagnosticError{}}
	emit := func(code int) int {
		if !share {
			return writeDoctorReport(env, r, *asJSON, code)
		}
		// Only literals and aggregate counts cross the sharing boundary.
		issues := 0
		for _, c := range r.Checks {
			issues += len(c.Issues)
		}
		if err := json.NewEncoder(env.Stdout).Encode(map[string]any{
			"schema": 1, "scope": "prerequisite-summary", "ready": r.Ready, "exit_code": code,
			"checks": len(r.Checks), "issues": issues, "warnings": len(r.Warnings),
		}); err != nil {
			return exitInternal
		}
		return code
	}
	fail := func(code int, reason, message string) int {
		r.Error = &diagnosticError{Code: reason, Message: message}
		return emit(code)
	}
	if fs.NArg() != 0 {
		return fail(exitUsage, "usage", "use naru doctor [--mode M] [--json]")
	}
	root, err := config.FindRoot(env.Dir)
	if errors.Is(err, config.ErrNotFound) {
		return fail(exitUsage, "missing_config", "no .naru/config.yaml found; run naru init")
	}
	if err != nil {
		return fail(exitInternal, "project_error", err.Error())
	}
	cfg, err := config.Load(root)
	if err != nil {
		return fail(exitUsage, "invalid_config", err.Error())
	}
	if *modeFlag == "" && os.Getenv(mode.EnvVar) == "" {
		if _, err := mode.Stored(root); err != nil {
			return fail(exitInternal, "mode_read_error", "cannot read stored mode; inspect .naru/state/mode before choosing a mode")
		}
	}
	r.Mode, r.ModeSource = mode.Resolve(root, cfg, *modeFlag)
	names, err := cfg.ModeChecks(r.Mode)
	if err != nil {
		return fail(exitUsage, "unknown_mode", err.Error())
	}
	code := exitOK
	for _, name := range names {
		check, checkCode := inspectDoctorCheck(root, name, cfg.Checks[name], cfg.Exclude)
		r.Checks = append(r.Checks, check)
		if checkCode > code {
			code = checkCode
		}
	}
	for _, path := range []string{".claude/settings.json", ".codex/hooks.json"} {
		hook := inspectDoctorHook(root, path)
		r.Hooks = append(r.Hooks, hook)
		if hook.State != "absent" && hook.State != "json_object" {
			r.Warnings = append(r.Warnings, diagnosticError{Code: "hook_file", Message: fmt.Sprintf("%s: %s; inspect this optional agent configuration", path, hook.State)})
		}
	}
	if _, err := exec.LookPath("naru"); err != nil {
		r.Warnings = append(r.Warnings, diagnosticError{Code: "naru_path", Message: "naru is not on this process's PATH; check the agent's PATH before using hooks"})
	}
	r.Ready = code == exitOK
	return emit(code)
}

func inspectDoctorCheck(root, name string, check config.Check, exclude []string) (doctorCheck, int) {
	r := doctorCheck{Check: name, Workdir: check.Workdir, Issues: []diagnosticError{}}
	if r.Workdir == "" {
		r.Workdir = "."
	}
	code := exitOK
	if u := environment.Inspect(check.Requires); u != nil {
		r.Issues = append(r.Issues, diagnosticError{Code: u.Reason, Message: u.Message()})
		code = exitNotDone
	}
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(r.Workdir)))
	if err != nil || !info.IsDir() {
		r.Issues = append(r.Issues, diagnosticError{Code: "workdir_unavailable", Message: fmt.Sprintf("workdir %q cannot be inspected as a directory; review the check's workdir", r.Workdir)})
		code = exitNotDone
	}
	s, err := fileset.Select(root, check.Inputs, exclude)
	if err != nil {
		r.Issues = append(r.Issues, diagnosticError{Code: "listing_error", Message: err.Error()})
		return r, exitInternal
	}
	count := len(s.Files)
	r.InputCount, r.Source = &count, s.Source
	if count == 0 {
		r.Issues = append(r.Issues, diagnosticError{Code: "empty_inputs", Message: fmt.Sprintf("no inputs selected; run naru inputs %s and review globs/exclusions", name)})
		code = exitNotDone
	}
	return r, code
}

func inspectDoctorHook(root, rel string) doctorHook {
	r := doctorHook{Path: rel, State: "unreadable"}
	path := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		r.State = "absent"
		return r
	}
	if err != nil {
		return r
	}
	if !info.Mode().IsRegular() {
		r.State = "non_regular"
		return r
	}
	// #nosec G304 -- Two fixed project-local advisory paths; bounded read, no command execution or content disclosure.
	f, err := os.Open(path)
	if err != nil {
		return r
	}
	const limit = 1 << 20
	data, readErr := io.ReadAll(io.LimitReader(f, limit+1))
	if err := errors.Join(readErr, f.Close()); err != nil {
		return r
	}
	if len(data) > limit {
		r.State = "too_large"
		return r
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		r.State = "invalid_json_object"
		return r
	}
	r.State = "json_object"
	return r
}

func writeDoctorReport(env Env, r doctorReport, asJSON bool, code int) (result int) {
	stdout, stderr := &outputWriter{Writer: env.Stdout}, &outputWriter{Writer: env.Stderr}
	env.Stdout, env.Stderr = stdout, stderr
	defer func() {
		if stdout.err != nil || stderr.err != nil {
			result = exitInternal
		}
	}()
	if asJSON {
		if err := json.NewEncoder(env.Stdout).Encode(r); err != nil {
			return exitInternal
		}
		return code
	}
	if r.Error != nil {
		_, _ = fmt.Fprintf(env.Stderr, "naru doctor: %s\n", r.Error.Message)
		return code
	}
	_, _ = fmt.Fprintf(env.Stdout, "local check prerequisites: ready=%t mode=%s (%s)\n", r.Ready, r.Mode, r.ModeSource)
	for _, c := range r.Checks {
		if c.InputCount != nil {
			_, _ = fmt.Fprintf(env.Stdout, "  %s: %d selected inputs (%s), workdir %q\n", c.Check, *c.InputCount, c.Source, c.Workdir)
		}
		for _, issue := range c.Issues {
			_, _ = fmt.Fprintf(env.Stdout, "  %s: %s: %s\n", c.Check, issue.Code, issue.Message)
		}
	}
	for _, h := range r.Hooks {
		_, _ = fmt.Fprintf(env.Stdout, "  optional %s: %s\n", h.Path, h.State)
	}
	for _, w := range r.Warnings {
		_, _ = fmt.Fprintf(env.Stdout, "  warning %s: %s\n", w.Code, w.Message)
	}
	_, _ = fmt.Fprintln(env.Stdout, "Readiness covers declared local prerequisites only. Checks, tool versions, services, policies and live hook loading were not verified. Run naru check for execution evidence.")
	return code
}
