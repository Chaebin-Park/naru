package cli

import (
	"context"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func TestReleaseVerification(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("verifier subprocess fixture uses a POSIX executable script")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal("Python 3 required for release verification tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// #nosec G204 -- Fixed repository-owned tests use synthetic output and a test-owned verifier.
	output, err := exec.CommandContext(ctx, python, "-B", "../../scripts/test_verify_release.py").CombinedOutput()
	if err != nil {
		t.Fatalf("release verification: %v\n%s", err, output)
	}
}

func TestReleaseVerificationWorkflowContract(t *testing.T) {
	for _, tc := range []struct {
		file, job, refCondition, checkout, mode string
	}{
		{"release.yml", "build", "startsWith(github.ref, 'refs/tags/v')", "${{ github.ref }}", `--version "${GITHUB_REF#refs/tags/}"`},
		{"release-attestation-validation.yml", "validate", "github.ref == 'refs/heads/ci/release-attestation-validation'", "${{ github.sha }}", "--validation"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			// #nosec G304 -- The filename comes only from the fixed workflow table above.
			data, err := os.ReadFile("../../.github/workflows/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			var workflow struct {
				On          map[string]any
				Permissions map[string]string
				Jobs        map[string]struct {
					If          string
					RunsOn      string `yaml:"runs-on"`
					Permissions map[string]string
					Env         map[string]string
					Steps       []struct {
						Uses            string
						Run             string
						Shell           string
						If              string
						ContinueOnError bool `yaml:"continue-on-error"`
						With            map[string]string
						Env             map[string]string
					}
				}
			}
			if err := yaml.Unmarshal(data, &workflow); err != nil {
				t.Fatal(err)
			}
			job, ok := workflow.Jobs[tc.job]
			if !ok || len(workflow.Jobs) != 1 {
				t.Fatal("expected one restricted signing job")
			}
			// Equality of the three conjunctions excludes an OR/always() escape.
			conditions := strings.Split(strings.Join(strings.Fields(job.If), " "), " && ")
			wantConditions := []string{
				"github.repository == 'Chaebin-Park/naru'",
				"github.repository_id == '1443888618'",
				tc.refCondition,
			}
			if !reflect.DeepEqual(conditions, wantConditions) {
				t.Fatalf("signing must require canonical name, immutable repository ID and allowed ref: %q", job.If)
			}
			if _, ok := workflow.On["workflow_dispatch"]; !ok || len(workflow.On) != 1 {
				t.Fatal("signing must be manually dispatched")
			}
			if len(workflow.Permissions) != 0 || !reflect.DeepEqual(job.Permissions, map[string]string{
				"contents": "read", "id-token": "write", "attestations": "write",
			}) || job.RunsOn != "ubuntu-24.04" {
				t.Fatal("signing permissions or hosted runner changed")
			}
			if job.Env["APPROVED_SOURCE"] != "${{ inputs.source_commit }}" {
				t.Fatal("approved source must come from the dispatch input")
			}
			actions := map[string]bool{}
			var runs string
			verificationSteps := 0
			for _, step := range job.Steps {
				if step.Uses != "" {
					actions[step.Uses] = true
				}
				if strings.HasPrefix(step.Uses, "actions/checkout@") && (step.With["ref"] != tc.checkout || step.With["persist-credentials"] != "false") {
					t.Fatal("checkout identity or credential persistence changed")
				}
				if strings.HasPrefix(step.Uses, "actions/attest@") && step.With["subject-path"] != "${{ env.PACKAGE_DIR }}/*.tar.gz\n${{ env.PACKAGE_DIR }}/*.zip\n${{ env.PACKAGE_DIR }}/SHA256SUMS\n" {
					t.Fatal("all archives and the checksum manifest must be attested")
				}
				if strings.Contains(step.Run, "scripts/verify-release.py") {
					verificationSteps++
					bundle := "${{ steps.attestation.outputs.bundle-path }}"
					if tc.job == "validate" {
						bundle = "${{ steps.test-attestation.outputs.bundle-path }}"
					}
					if step.Shell != "bash" || step.If != "" || step.ContinueOnError || step.Env["GH_TOKEN"] != "${{ github.token }}" || step.Env["BUNDLE"] != bundle {
						t.Fatal("verification must be required and use the attested bundle")
					}
				}
				runs += step.Run + "\n"
			}
			if verificationSteps != 1 {
				t.Fatal("expected one required shared verification step")
			}
			wantActions := map[string]bool{
				"actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1": true,
				"actions/setup-go@b7ad1dad31e06c5925ef5d2fc7ad053ef454303e": true,
				"actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6":   true,
			}
			if tc.job == "build" {
				wantActions["actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9"] = true
			}
			if !reflect.DeepEqual(actions, wantActions) {
				t.Fatal("release actions must retain reviewed immutable pins")
			}
			for _, required := range []string{
				`[[ "$APPROVED_SOURCE" =~ ^[0-9a-f]{40}$ ]]`,
				`test "$APPROVED_SOURCE" = "$GITHUB_SHA"`,
				`test "$APPROVED_SOURCE" = "$GITHUB_WORKFLOW_SHA"`,
				`test "$APPROVED_SOURCE" = "$(git rev-parse HEAD)"`,
				`for path in "$PACKAGE_DIR"/*.tar.gz "$PACKAGE_DIR"/*.zip "$PACKAGE_DIR/SHA256SUMS"; do`,
				`python3 -B scripts/verify-release.py "$path" --bundle "$BUNDLE"`,
				`--source "$APPROVED_SOURCE" ` + tc.mode,
			} {
				if !strings.Contains(runs, required) {
					t.Errorf("missing source or shared verification contract: %s", required)
				}
			}
			if tc.job == "build" && strings.Contains(runs, "gh attestation verify") {
				t.Error("production must verify through the repository-ID wrapper")
			}
			if tc.job == "validate" {
				for _, required := range []string{
					`reject "changed bytes" python3 -B scripts/verify-release.py "$tampered"`,
					`reject "absent evidence" python3 -B scripts/verify-release.py "$subject" --bundle "$empty_bundle"`,
					`reject "wrong signer" verify_mismatch "${identity/.yml@/-other.yml@}" "$APPROVED_SOURCE"`,
					`reject "wrong source" verify_mismatch "$identity" "$rejected_source"`,
					`--repo Chaebin-Park/naru --cert-identity "$identity"`,
					`--cert-oidc-issuer https://token.actions.githubusercontent.com`,
					`--signer-digest "$APPROVED_SOURCE" --source-digest "$revision"`,
					`--source-ref refs/heads/ci/release-attestation-validation`,
					`--predicate-type https://slsa.dev/provenance/v1 --deny-self-hosted-runners`,
					`if "$@"; then`,
				} {
					if !strings.Contains(runs, required) {
						t.Errorf("missing constrained negative probe: %s", required)
					}
				}
			}
		})
	}
}
