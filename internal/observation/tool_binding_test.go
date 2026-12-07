package observation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/surface"
)

const toolObservationBinding = `{version: 1, tools: [{path: tools/checker}]}`

func toolObservationFixture(t *testing.T, binding string) (string, *config.Config) {
	t.Helper()
	root := t.TempDir()
	compatibilityWrite(t, root, "input.txt", "input\n")
	compatibilityWrite(t, root, "tools/checker", "tool\n")
	cfg, err := config.Parse([]byte("version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks: {c: {run: 'true', inputs: [input.txt], bind: " + binding + "}}\nsurfaces: {api: {run: 'true', inputs: [input.txt], extractor_version: v1, bind: " + binding + "}}\n"))
	if err != nil {
		t.Fatalf("valid tools configuration must reach observation: %v", err)
	}
	return root, cfg
}

func TestToolArtifactBindingCompatibility(t *testing.T) {
	t.Run("outside_input_freshness", func(t *testing.T) {
		root, cfg := toolObservationFixture(t, toolObservationBinding)
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
		before, err := Check(root, cfg, "c", Local, nil)
		if err != nil || before.FileCount != 1 {
			t.Fatalf("before check observation: %+v %v", before, err)
		}
		beforeSurface, err := Surface(root, cfg, "api", nil)
		if err != nil || beforeSurface.FileCount != 1 {
			t.Fatalf("before surface observation: %+v %v", beforeSurface, err)
		}
		definition, surfaceDefinition := cfg.Fingerprint("c"), cfg.SurfaceFingerprint("api")
		compatibilityWrite(t, root, "tools/checker", "changed tool\n")
		after, err := Check(root, cfg, "c", Local, nil)
		if err != nil {
			t.Fatalf("after check observation: %v", err)
		}
		if after.FileCount != before.FileCount || after.Source != before.Source {
			t.Fatalf("tools changed selected count/source: %+v -> %+v", before, after)
		}
		if after.Hash == before.Hash {
			t.Errorf("outside-input tool content mutation did not change check digest: %s", after.Hash)
		}
		afterSurface, err := Surface(root, cfg, "api", nil)
		if err != nil {
			t.Fatalf("after surface observation: %v", err)
		}
		if afterSurface.FileCount != beforeSurface.FileCount || afterSurface.Source != beforeSurface.Source {
			t.Fatal("tools changed surface selected count/source")
		}
		if afterSurface.Hash == beforeSurface.Hash {
			t.Errorf("outside-input tool content mutation did not change surface digest: %s", afterSurface.Hash)
		}
		if definition != cfg.Fingerprint("c") || surfaceDefinition != cfg.SurfaceFingerprint("api") {
			t.Fatal("observed content contaminated declaration identity")
		}
	})
	// These four hashes and exact definition strings were independently frozen
	// with Python hashlib before implementation; no production hash helper supplies expectations.
	t.Run("literal_vectors", func(t *testing.T) {
		for _, tc := range []struct{ name, binding, definition, surfaceDefinition, checkHash, surfaceHash string }{
			{"tools_only", toolObservationBinding,
				`{"bind":{"version":1,"tools":[{"path":"tools/checker"}]},"run":"true","workdir":"","timeout":"10m0s","inputs":["input.txt"],"exclude":null}`,
				`{"Definition":"{\"bind\":{\"version\":1,\"tools\":[{\"path\":\"tools/checker\"}]},\"run\":\"true\",\"workdir\":\"\",\"timeout\":\"10m0s\",\"inputs\":[\"input.txt\"],\"exclude\":null}","ExtractorVersion":"v1"}`,
				"sha256:be66ef57e5700232c8173c8f70a9a6f70fefae404923eefec2bc3f9b3ff815fa",
				"sha256:96320a9b1f71b4a9c4793c1b45376f0567858dc2adfa8458ddb97e359e3a7deb"},
			{"combined", `{version: 1, symlinks: in-root-files, tools: [{path: tools/checker}]}`,
				`{"bind":{"version":1,"symlinks":"in-root-files","tools":[{"path":"tools/checker"}]},"run":"true","workdir":"","timeout":"10m0s","inputs":["input.txt"],"exclude":null}`,
				`{"Definition":"{\"bind\":{\"version\":1,\"symlinks\":\"in-root-files\",\"tools\":[{\"path\":\"tools/checker\"}]},\"run\":\"true\",\"workdir\":\"\",\"timeout\":\"10m0s\",\"inputs\":[\"input.txt\"],\"exclude\":null}","ExtractorVersion":"v1"}`,
				"sha256:eb7e6e4a8e524bbb076f774a676c16c2361c73d506ad14f3d8f60192e543f4e8",
				"sha256:47563a3ce57c3fc8a05035f8195fb704113ce8ed7c72eda46ab18b783015e708"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root, cfg := toolObservationFixture(t, tc.binding)
				if cfg.Fingerprint("c") != tc.definition || cfg.SurfaceFingerprint("api") != tc.surfaceDefinition {
					t.Fatalf("frozen definitions changed: %s\n%s", cfg.Fingerprint("c"), cfg.SurfaceFingerprint("api"))
				}
				d, err := Check(root, cfg, "c", Local, &Context{Env: []string{"UNDECLARED=canary"}, OS: "linux", Arch: "amd64"})
				if err != nil || d.Hash != tc.checkHash || d.FileCount != 1 || d.Source != fileset.SourceWalk {
					t.Fatalf("check vector: %+v %v; want %s", d, err, tc.checkHash)
				}
				d, err = Surface(root, cfg, "api", nil)
				if err != nil || d.Hash != tc.surfaceHash || d.FileCount != 1 || d.Source != fileset.SourceWalk {
					t.Fatalf("surface vector: %+v %v; want %s", d, err, tc.surfaceHash)
				}
			})
		}
	})
	t.Run("canonical_order", func(t *testing.T) {
		root, cfg := toolObservationFixture(t, `{version: 1, tools: [{path: tools/helper}, {path: tools/checker}]}`)
		compatibilityWrite(t, root, "tools/helper", "helper\n")
		before, err := Check(root, cfg, "c", Local, nil)
		if err != nil {
			t.Fatal(err)
		}
		beforeSurface, err := Surface(root, cfg, "api", nil)
		if err != nil {
			t.Fatal(err)
		}
		definition, surfaceDefinition := cfg.Fingerprint("c"), cfg.SurfaceFingerprint("api")
		cfg.Checks["c"].Bind.Tools[0], cfg.Checks["c"].Bind.Tools[1] = cfg.Checks["c"].Bind.Tools[1], cfg.Checks["c"].Bind.Tools[0]
		cfg.Surfaces["api"].Bind.Tools[0], cfg.Surfaces["api"].Bind.Tools[1] = cfg.Surfaces["api"].Bind.Tools[1], cfg.Surfaces["api"].Bind.Tools[0]
		after, err := Check(root, cfg, "c", Local, nil)
		if err != nil || after != before {
			t.Fatalf("reorder changed observation: %+v %v", after, err)
		}
		afterSurface, err := Surface(root, cfg, "api", nil)
		if err != nil || afterSurface != beforeSurface || cfg.Fingerprint("c") != definition || cfg.SurfaceFingerprint("api") != surfaceDefinition {
			t.Fatal("canonical order changed fixed-input surface identity")
		}
	})
	t.Run("pack_raw_bytes", func(t *testing.T) {
		root := t.TempDir()
		compatibilityWrite(t, root, "input.txt", "input\n")
		compatibilityWrite(t, root, "tools/checker", "tool\n")
		compatibilityWrite(t, root, "tools/helper", "helper\n")
		compatibilityWrite(t, root, ".naru/config.yaml", "version: 1\ndefault_mode: m\nmodes: {m: [demo.c]}\npacks: [packs/demo/pack.yaml]\n")
		binding := `{version: 1, tools: [{path: tools/checker}, {path: tools/helper}]}`
		pack := "schema: 1\nid: demo\nversion: v1\nchecks: {c: {run: 'true', inputs: [input.txt], bind: " + binding + "}}\nsurfaces: {api: {run: 'true', inputs: [input.txt], extractor_version: v1, bind: " + binding + "}}\n"
		compatibilityWrite(t, root, "packs/demo/pack.yaml", pack)
		first, err := config.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		before, err := Check(root, first, "demo.c", Local, nil)
		if err != nil {
			t.Fatal(err)
		}
		beforeSurface, err := Surface(root, first, "demo.api", nil)
		if err != nil {
			t.Fatal(err)
		}
		compatibilityWrite(t, root, "packs/demo/pack.yaml", strings.ReplaceAll(pack, "{path: tools/checker}, {path: tools/helper}", "{path: tools/helper}, {path: tools/checker}"))
		second, err := config.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first.Checks["demo.c"].Bind.Canonical(), second.Checks["demo.c"].Bind.Canonical()) || !reflect.DeepEqual(first.Surfaces["demo.api"].Bind.Canonical(), second.Surfaces["demo.api"].Bind.Canonical()) {
			t.Fatal("pack reordering changed canonical declarations")
		}
		if first.Fingerprint("demo.c") == second.Fingerprint("demo.c") || first.SurfaceFingerprint("demo.api") == second.SurfaceFingerprint("demo.api") {
			t.Fatal("raw pack bytes omitted from definitions")
		}
		// The pack is outside inputs. Observing the old loaded definition after
		// rewriting it isolates packDigest from selected/tool content changes.
		unchanged, err := Check(root, first, "demo.c", Local, nil)
		if err != nil || unchanged != before {
			t.Fatal("pack unexpectedly selected or tool bytes changed")
		}
		unchangedSurface, err := Surface(root, first, "demo.api", nil)
		if err != nil || unchangedSurface != beforeSurface {
			t.Fatal("surface fixture changed beyond loaded definition")
		}
		after, err := Check(root, second, "demo.c", Local, nil)
		if err != nil || after.Hash == before.Hash || after.FileCount != 1 || before.FileCount != 1 {
			t.Fatalf("raw pack did not invalidate salted check: %+v %v", after, err)
		}
		afterSurface, err := Surface(root, second, "demo.api", nil)
		if err != nil || afterSurface.Hash == beforeSurface.Hash || afterSurface.FileCount != 1 || beforeSurface.FileCount != 1 {
			t.Fatalf("raw pack did not invalidate salted surface: %+v %v", afterSurface, err)
		}
	})
	t.Run("semantic_identity", func(t *testing.T) {
		root, cfg := toolObservationFixture(t, toolObservationBinding)
		build := func() *surface.Snapshot {
			t.Helper()
			d, err := Surface(root, cfg, "api", nil)
			if err != nil {
				t.Fatal(err)
			}
			s, err := surface.Build(surface.Request{Schema: surface.Schema, SurfaceID: "api", ExtractorVersion: "v1", InputDigest: strings.TrimPrefix(d.Hash, "sha256:")}, []byte(`{"schema":1,"items":[{"id":"route","value":{"path":"/health"}}]}`), nil)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		before := build()
		compatibilityWrite(t, root, "tools/checker", "changed tool\n")
		after := build()
		if before.InputDigest == after.InputDigest || before.Digest != after.Digest || string(before.Canonical) != string(after.Canonical) || after.Policy != "surface-json-v1" {
			t.Fatal("tool freshness lost or changed semantic surface identity")
		}
	})
	t.Run("combined_context", func(t *testing.T) {
		root, cfg := toolObservationFixture(t, `{version: 1, tools: [{path: tools/checker}], symlinks: in-root-files, platform: [os, arch], env: [{name: BUILD_MODE, mode: public-value, values: [prod, dev], allow_absent: false}]}`)
		base := &Context{Env: []string{"BUILD_MODE=dev"}, OS: "linux", Arch: "amd64"}
		before, err := Check(root, cfg, "c", Local, base)
		if err != nil {
			t.Fatal(err)
		}
		for _, capture := range []*Context{{Env: []string{"BUILD_MODE=prod"}, OS: base.OS, Arch: base.Arch}, {Env: base.Env, OS: "windows", Arch: base.Arch}, {Env: base.Env, OS: base.OS, Arch: "arm64"}} {
			after, err := Check(root, cfg, "c", Local, capture)
			if err != nil || after.Hash == before.Hash {
				t.Fatalf("combined public context not bound: %+v %v", after, err)
			}
		}
		base.Env = append(base.Env, "UNDECLARED=private-canary")
		if after, err := Check(root, cfg, "c", Local, base); err != nil || after != before {
			t.Fatal("undeclared context changed digest")
		}
		for _, tc := range []struct {
			env    []string
			reason string
		}{{nil, "context_env_absent"}, {[]string{"BUILD_MODE=private-canary"}, "context_env_value"}, {[]string{"BUILD_MODE=dev", "BUILD_MODE=prod"}, "context_env_ambiguous"}} {
			d, err := Check(root, cfg, "c", Local, &Context{Env: tc.env, OS: "linux"})
			if ContextReason(err) != tc.reason || d != (fileset.Digest{}) || strings.Contains(err.Error(), "private-canary") {
				t.Fatalf("finite context rejection: %+v %v", d, err)
			}
		}
	})
	t.Run("safe_reasons", func(t *testing.T) {
		for _, tc := range []struct{ name, reason string }{{"missing_root", "binding_input_unreadable"}, {"excluded", "binding_target_rejected"}, {"missing_tool", "binding_target_rejected"}, {"oversized", "binding_limit_exceeded"}} {
			t.Run(tc.name, func(t *testing.T) {
				root, cfg := toolObservationFixture(t, toolObservationBinding)
				switch tc.name {
				case "missing_root":
					root = filepath.Join(root, "private-path-canary")
				case "excluded":
					cfg.Exclude = []string{"tools/**"}
				case "missing_tool":
					if err := os.Remove(filepath.Join(root, "tools/checker")); err != nil {
						t.Fatal(err)
					}
				case "oversized":
					if err := os.Truncate(filepath.Join(root, "tools/checker"), (256<<20)+1); err != nil {
						t.Fatal(err)
					}
				}
				for _, observe := range []func() (fileset.Digest, error){func() (fileset.Digest, error) { return Check(root, cfg, "c", Local, nil) }, func() (fileset.Digest, error) { return Surface(root, cfg, "api", nil) }} {
					d, err := observe()
					if ContextReason(err) != tc.reason || d != (fileset.Digest{}) {
						t.Fatalf("safe rejection: %+v %v", d, err)
					}
					var pathError *os.PathError
					if errors.As(err, &pathError) || len(err.Error()) > 128 || strings.Contains(err.Error(), root) || strings.Contains(err.Error(), "checker") || strings.Contains(err.Error(), "private-path-canary") {
						t.Fatalf("filesystem details leaked: %v", err)
					}
					if ContextReason(fmt.Errorf("observation: %w", err)) != tc.reason {
						t.Fatal("wrapped finite reason lost")
					}
				}
			})
		}
		for _, err := range []error{nil, errors.New("binding_target_rejected"), errors.New("context_env_value")} {
			if ContextReason(err) != "" {
				t.Fatal("arbitrary error authorized a reason")
			}
		}
	})
}
