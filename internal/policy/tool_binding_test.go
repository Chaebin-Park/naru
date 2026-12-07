package policy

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
)

func TestToolArtifactBindingPolicy(t *testing.T) {
	for _, mode := range []string{"tools_only", "combined"} {
		t.Run(mode, func(t *testing.T) {
			for _, change := range []string{"content", "rejected_artifact", "removed_binding"} {
				t.Run(change, func(t *testing.T) {
					root := policyProject(t, 1)
					binding := "{version: 1, tools: [{path: tools/artifact}]}"
					withoutTools := ""
					if mode == "combined" {
						binding = "{version: 1, symlinks: in-root-files, tools: [{path: tools/artifact}]}"
						withoutTools = "    bind: {version: 1, symlinks: in-root-files}\n"
					}
					definition := strings.Replace(policyTestConfig, "inputs: [findings.json, mode.txt, src/**]", "inputs: [findings.json, mode.txt, src/**, source-link]", 1) + "    bind: " + binding + "\n"
					policyWrite(t, root, ".naru/config.yaml", []byte(definition))
					policyWrite(t, root, "data/target.txt", []byte("original"))
					if err := os.Symlink(filepath.FromSlash("data/target.txt"), filepath.Join(root, "source-link")); err != nil {
						t.Fatalf("required real file symlink (NARU_SYMLINK_ACCEPTANCE=%s): %v", os.Getenv("NARU_SYMLINK_ACCEPTANCE"), err)
					}
					policyWrite(t, root, "tools/artifact", []byte("original"))
					policyBootstrap(t, root)
					policyWrite(t, root, "findings.json", policyOutput(t, 0))
					if report := policyCheck(t, root); report.State != "resolved" {
						t.Fatalf("real reduction candidate: %+v", report)
					}
					preview, err := Preview(root, "reduction")
					if err != nil {
						t.Fatal(err)
					}
					idx, err := Load(root)
					if err != nil {
						t.Fatal(err)
					}
					original, err := (baseline.Store{Root: root}).Current("policy-findings")
					if err != nil || original == nil || original.Snapshot == nil {
						t.Fatalf("real source snapshot: %+v %v", original, err)
					}
					paths := []string{baselinePath, candidatePath, ".naru/state/surfaces/policy-findings.json"}
					before := make([][]byte, len(paths))
					for i, path := range paths {
						before[i] = policyRead(t, root, path)
					}
					switch change {
					case "content":
						policyWrite(t, root, "tools/artifact", []byte("changed outside input globs"))
					case "rejected_artifact":
						if err := os.Remove(filepath.Join(root, "tools/artifact")); err != nil {
							t.Fatal(err)
						}
						if err := os.Mkdir(filepath.Join(root, "tools/artifact"), 0o700); err != nil {
							t.Fatal(err)
						}
					case "removed_binding":
						policyWrite(t, root, ".naru/config.yaml", []byte(strings.Replace(definition, "    bind: "+binding+"\n", withoutTools, 1)))
					}
					for _, operation := range []func() error{
						func() error { _, err := Evaluate(root); return err },
						func() error { _, err := Preview(root, "reduction"); return err },
						func() error {
							_, err := Approve(root, *preview, "reviewer", "must refuse", context.Background())
							return err
						},
					} {
						err := operation()
						if change == "rejected_artifact" {
							if observation.ContextReason(err) != "binding_target_rejected" {
								t.Fatalf("source rejection not reobserved: %v", err)
							}
						} else if !errors.Is(err, ErrStale) {
							t.Fatalf("stale source accepted: %v", err)
						}
						for i, path := range paths {
							if !bytes.Equal(before[i], policyRead(t, root, path)) {
								t.Fatalf("read-only refusal changed %s", path)
							}
						}
					}
					current, err := Load(root)
					if err != nil || (current.DefinitionDigest == idx.DefinitionDigest) != (change != "removed_binding") {
						t.Fatalf("declarations and observations conflated: %+v %v", current, err)
					}
					if change == "removed_binding" {
						return
					}
					_, err = Check(root, context.Background())
					state, stateErr := (baseline.Store{Root: root}).Current("policy-findings")
					if change == "content" {
						if err != nil || stateErr != nil || state == nil || state.Snapshot == nil || state.Snapshot.Digest != original.Snapshot.Digest || state.Snapshot.InputDigest == original.Snapshot.InputDigest {
							t.Fatalf("semantic/source identity conflated: %+v %v %v", state, err, stateErr)
						}
					} else {
						if observation.ContextReason(err) != "binding_target_rejected" || stateErr != nil || state == nil || state.Phase != "failed" || state.Snapshot != nil {
							t.Fatalf("failed refresh retained source: %+v %v %v", state, err, stateErr)
						}
						if err := os.Remove(filepath.Join(root, "tools/artifact")); err != nil {
							t.Fatal(err)
						}
					}
					policyWrite(t, root, "tools/artifact", []byte("original"))
					if _, err := Evaluate(root); err == nil {
						t.Fatal("restoration bypassed required fresh extraction")
					}
					if report := policyCheck(t, root); report.State != "resolved" {
						t.Fatalf("fresh semantic restoration: %+v", report)
					}
					restored, err := (baseline.Store{Root: root}).Current("policy-findings")
					if err != nil || restored == nil || restored.Snapshot == nil || restored.Snapshot.Digest != original.Snapshot.Digest || restored.Snapshot.InputDigest != original.Snapshot.InputDigest {
						t.Fatalf("restored source evidence: %+v %v", restored, err)
					}
					policyUnchanged(t, root, before[0])
				})
			}

		})
	}
}
