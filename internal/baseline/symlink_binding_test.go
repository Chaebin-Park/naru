package baseline_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/baseline"
	"github.com/Chaebin-Park/naru/internal/observation"
	"github.com/Chaebin-Park/naru/internal/runner"
)

const symlinkBaselineConfig = `version: 1
default_mode: m
modes: {m: [c]}
checks: {c: {run: 'true', inputs: [input.txt]}}
surfaces:
  api:
    run: 'cat output.json'
    inputs: [input.txt, output.json]
    extractor_version: v1
    bind: {version: 1, symlinks: in-root-files}
`

func symlinkBaselineWrite(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil { // #nosec G703 -- Fixed synthetic paths beneath a test-owned root.
		t.Fatal(err)
	}
}

func symlinkBaselineRead(t *testing.T, root, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- Fixed candidate and approval paths beneath a test-owned root.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSymlinkBindingBaseline(t *testing.T) {
	for _, change := range []string{"content", "rejected_target", "removed_binding"} {
		t.Run(change, func(t *testing.T) {
			root := t.TempDir()
			symlinkBaselineWrite(t, root, ".naru/config.yaml", symlinkBaselineConfig)
			symlinkBaselineWrite(t, root, "data/target.txt", "original")
			symlinkBaselineWrite(t, root, "output.json", `{"schema":1,"items":[{"id":"api","value":{"method":"GET"}}]}`)
			if err := os.Symlink(filepath.FromSlash("data/target.txt"), filepath.Join(root, "input.txt")); err != nil {
				t.Fatalf("required real file symlink (NARU_SYMLINK_ACCEPTANCE=%s): %v", os.Getenv("NARU_SYMLINK_ACCEPTANCE"), err)
			}
			original, err := runner.Extract(root, "api", context.Background())
			if err != nil {
				t.Fatal(err)
			}
			preview, err := baseline.Diff(root, "api")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := baseline.Approve(context.Background(), root, "api", *preview, "reviewer", "real extractor fixture"); err != nil {
				t.Fatal(err)
			}
			preview, err = baseline.Diff(root, "api")
			if err != nil || preview.State != "unchanged" {
				t.Fatalf("approved fixture: %+v %v", preview, err)
			}
			paths := []string{".naru/baselines/api.json", ".naru/state/surfaces/api.json"}
			before := [][]byte{symlinkBaselineRead(t, root, paths[0]), symlinkBaselineRead(t, root, paths[1])}
			switch change {
			case "content":
				symlinkBaselineWrite(t, root, "data/target.txt", "changed outside input globs")
			case "rejected_target":
				if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(filepath.Join(root, "data/target.txt"), 0o700); err != nil {
					t.Fatal(err)
				}
			case "removed_binding":
				symlinkBaselineWrite(t, root, ".naru/config.yaml", strings.Replace(symlinkBaselineConfig, "    bind: {version: 1, symlinks: in-root-files}\n", "", 1))
			}
			for _, operation := range []func() error{
				func() error { _, err := baseline.Diff(root, "api"); return err },
				func() error {
					_, err := baseline.Approve(context.Background(), root, "api", *preview, "reviewer", "must refuse")
					return err
				},
			} {
				err := operation()
				if change == "rejected_target" {
					if observation.ContextReason(err) != "binding_target_rejected" {
						t.Fatalf("target rejection was not reobserved: %v", err)
					}
				} else if !errors.Is(err, baseline.ErrStale) {
					t.Fatalf("stale source accepted: %v", err)
				}
				for i, path := range paths {
					if !bytes.Equal(before[i], symlinkBaselineRead(t, root, path)) {
						t.Fatalf("read-only refusal changed %s", path)
					}
				}
			}
			if change == "removed_binding" {
				return
			}
			next, err := runner.Extract(root, "api", context.Background())
			if change == "content" {
				if err != nil || next.Digest != original.Digest || next.InputDigest == original.InputDigest {
					t.Fatalf("semantic/source identity conflated: %+v %v", next, err)
				}
			} else {
				if observation.ContextReason(err) != "binding_target_rejected" || next != nil {
					t.Fatalf("rejected extraction produced candidate: %+v %v", next, err)
				}
				state, err := (baseline.Store{Root: root}).Current("api")
				if err != nil || state == nil || state.Phase != "failed" || state.Snapshot != nil {
					t.Fatalf("failed extraction retained candidate: %+v %v", state, err)
				}
				if err := os.Remove(filepath.Join(root, "data/target.txt")); err != nil {
					t.Fatal(err)
				}
			}
			symlinkBaselineWrite(t, root, "data/target.txt", "original")
			if _, err := baseline.Diff(root, "api"); err == nil {
				t.Fatal("restoration reused stale or failed extraction")
			}
			restored, err := runner.Extract(root, "api", context.Background())
			if err != nil || restored.Digest != original.Digest || restored.InputDigest != original.InputDigest {
				t.Fatalf("fresh restoration: %+v %v", restored, err)
			}
			if report, err := baseline.Diff(root, "api"); err != nil || report.State != "unchanged" {
				t.Fatalf("fresh semantic identity not reusable: %+v %v", report, err)
			}
			if !bytes.Equal(before[0], symlinkBaselineRead(t, root, paths[0])) {
				t.Fatal("extraction or restoration changed approved authority")
			}
		})
	}
}
