//go:build !darwin && !linux

package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func toolTerminal(t *testing.T, binary, root string, want int, answers string, mutate func() error, args ...string) string {
	t.Helper()
	t.Fatal("synthetic terminal proof is only supported on Darwin/Linux; use the separate API reinspection and CLI terminal-guard tests on Windows")
	return ""
}

// Terminal refusal is deliberately a different case from the API reinspection
// tests in the required public family. It cannot establish source freshness.
func toolNativeApprovalReinspection(t *testing.T, binary string) {
	t.Helper()
	cliToolModes(t, func(t *testing.T, mode string) {
		t.Run("terminal_guard", func(t *testing.T) {
			for _, consumer := range []string{"baseline", "policy"} {
				root := cliToolProject(t, mode)
				args := []string{"baseline", "approve", "api"}
				authority := ".naru/baselines/api.json"
				if consumer == "baseline" {
					write(t, root, ".naru/config.yaml", cliToolConfig(mode)+cliToolSurface(mode))
				} else {
					root = cliToolPolicyProject(t, mode)
					args, authority = []string{"policy", "bootstrap"}, ".naru/policy-baseline.json"
				}
				r := invokeContextCLI(t, binary, root, "", 64, args...)
				if !strings.Contains(r.stderr, "requires terminal") {
					t.Fatalf("terminal guard changed: %+v", r)
				}
				if _, err := os.Stat(filepath.Join(root, authority)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("terminal refusal published authority: %v", err)
				}
			}
		})
	})
}
