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

func TestToolArtifactBindingBaseline(t *testing.T) {
	for _, mode := range []string{"tools_only", "combined"} {
		t.Run(mode, func(t *testing.T) {
			for _, change := range []string{"content", "rejected_artifact", "removed_binding"} {
				t.Run(change, func(t *testing.T) {
					root := t.TempDir()
					binding := "{version: 1, tools: [{path: tools/artifact}]}"
					withoutTools := ""
					if mode == "combined" {
						binding = "{version: 1, symlinks: in-root-files, tools: [{path: tools/artifact}]}"
						withoutTools = "    bind: {version: 1, symlinks: in-root-files}\n"
					}
					definition := strings.Replace(symlinkBaselineConfig, "{version: 1, symlinks: in-root-files}", binding, 1)
					symlinkBaselineWrite(t, root, ".naru/config.yaml", definition)
					symlinkBaselineWrite(t, root, "tools/artifact", "original")
					symlinkBaselineWrite(t, root, "output.json", `{"schema":1,"items":[{"id":"api","value":{"method":"GET"}}]}`)
					if err := os.Symlink(filepath.FromSlash("data/target.txt"), filepath.Join(root, "input.txt")); err != nil {
						t.Fatalf("required real file symlink (NARU_SYMLINK_ACCEPTANCE=%s): %v", os.Getenv("NARU_SYMLINK_ACCEPTANCE"), err)
					}
					symlinkBaselineWrite(t, root, "data/target.txt", "stable selected target")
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
						symlinkBaselineWrite(t, root, "tools/artifact", "changed outside input globs")
					case "rejected_artifact":
						if err := os.Remove(filepath.Join(root, "tools/artifact")); err != nil {
							t.Fatal(err)
						}
						if err := os.Mkdir(filepath.Join(root, "tools/artifact"), 0o700); err != nil {
							t.Fatal(err)
						}
					case "removed_binding":
						symlinkBaselineWrite(t, root, ".naru/config.yaml", strings.Replace(definition, "    bind: "+binding+"\n", withoutTools, 1))
					}
					for _, operation := range []func() error{
						func() error { _, err := baseline.Diff(root, "api"); return err },
						func() error {
							_, err := baseline.Approve(context.Background(), root, "api", *preview, "reviewer", "must refuse")
							return err
						},
					} {
						err := operation()
						if change == "rejected_artifact" {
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
						if err := os.Remove(filepath.Join(root, "tools/artifact")); err != nil {
							t.Fatal(err)
						}
					}
					symlinkBaselineWrite(t, root, "tools/artifact", "original")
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

		})
	}
}
