package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
)

type diagnosticError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type inputsReport struct {
	Schema    int                `json:"schema"`
	Check     string             `json:"check"`
	Inputs    []string           `json:"inputs"`
	Exclude   []string           `json:"exclude"`
	Reserved  []string           `json:"reserved"`
	Selection *fileset.Selection `json:"selection"`
	Error     *diagnosticError   `json:"error"`
}

func cmdInputs(args []string, env Env) int {
	fs := newFlags("inputs", env)
	asJSON := fs.Bool("json", false, "emit a versioned input listing or diagnostic error")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(env.Stderr, "Usage: naru inputs [--json] <check>\nLists declared inputs without running a check. JSON includes the complete inventory.")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	report := inputsReport{Schema: 1, Inputs: []string{}, Exclude: []string{}, Reserved: fileset.ReservedPatterns()}
	fail := func(code int, reason, message string) int {
		report.Error = &diagnosticError{Code: reason, Message: message}
		return writeInputsReport(env, report, *asJSON, code)
	}
	if fs.NArg() != 1 {
		return fail(exitUsage, "usage", "use naru inputs [--json] <check>")
	}
	report.Check = fs.Arg(0)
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
	check, ok := cfg.Checks[report.Check]
	if !ok {
		return fail(exitUsage, "unknown_check", fmt.Sprintf("unknown check %q; inspect .naru/config.yaml", report.Check))
	}
	report.Inputs = check.Inputs
	report.Exclude = append(report.Exclude, cfg.Exclude...)
	selected, err := fileset.Select(root, check.Inputs, cfg.Exclude)
	if err != nil {
		return fail(exitInternal, "listing_error", err.Error())
	}
	report.Selection = &selected
	if len(selected.Files) == 0 {
		return fail(exitNotDone, "empty_inputs", "no inputs selected; review input globs, exclusions and Git ignore rules")
	}
	return writeInputsReport(env, report, *asJSON, exitOK)
}

func writeInputsReport(env Env, r inputsReport, asJSON bool, code int) (result int) {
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
	if s := r.Selection; s != nil {
		_, _ = fmt.Fprintf(env.Stdout, "%s: %d selected, %d excluded, %d outside inputs (%s)\n", r.Check, len(s.Files), len(s.Excluded), len(s.Unmatched), s.Source)
		_, _ = fmt.Fprintf(env.Stdout, "inputs: %q\nexclude: %q\nreserved: %q\n", r.Inputs, r.Exclude, r.Reserved)
		writeInputPaths(env.Stdout, "selected", s.Files)
		writeInputPaths(env.Stdout, "excluded", s.Excluded)
		writeInputPaths(env.Stdout, "outside inputs", s.Unmatched)
		_, _ = fmt.Fprintln(env.Stdout, "Listing only; use naru check for verification. Git-ignored paths and pruned state are not inventoried. Use --json for all listed paths.")
	}
	if r.Error != nil {
		_, _ = fmt.Fprintf(env.Stderr, "naru inputs: %s\n", r.Error.Message)
	}
	return code
}

func writeInputPaths(w io.Writer, label string, paths []string) {
	const limit = 20
	for i, path := range paths {
		if i == limit {
			_, _ = fmt.Fprintf(w, "  %s: %d more paths omitted\n", label, len(paths)-limit)
			break
		}
		_, _ = fmt.Fprintf(w, "  %s: %q\n", label, path)
	}
}
