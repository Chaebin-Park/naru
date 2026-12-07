package observation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
	"github.com/Chaebin-Park/naru/internal/surface"
)

func TestSymlinkBindingCompatibility(t *testing.T) {
	// Literal vectors were independently computed with Python hashlib using the
	// specified length-prefixed domains, canonical declarations and context salt.
	t.Run("legacy_vectors", func(t *testing.T) {
		combined := publicBinding()
		combined.Platform = []string{"os", "arch"}
		for _, tc := range []struct {
			name, bindingJSON, checkHash, surfaceHash string
			bind                                      *config.Binding
		}{
			{"unbound", "", "d179e46ba0dd233d4dcea6b2c25ad72e5800dcc51c717a3cb76945dde283711c", "c49e6a7a951b28f01ba69d9e2390d5d14fed3803f962e5dcbf412bffbc192449", nil},
			{"env", `{"version":1,"env":[{"name":"BUILD_MODE","mode":"public-value","values":["","dev","prod"],"allow_absent":true}]}`, "bc04270981820677cb72ace17d074c08aabc1a31054f4943908c64df4382c990", "24915c0dd70010301963867929e2c04681c961a6e9c18a0afecbd917dbcb49e5", publicBinding()},
			{"platform", `{"version":1,"platform":["arch","os"]}`, "dca48288658d62538d9c87d37412ab2fa51de8d8064831f3728db32e74a3dd49", "5ab43e3c66ad285875113459be249d3904ee783d534d7b913380afa2c4074a12", &config.Binding{Version: 1, Platform: []string{"os", "arch"}}},
			{"combined", `{"version":1,"env":[{"name":"BUILD_MODE","mode":"public-value","values":["","dev","prod"],"allow_absent":true}],"platform":["arch","os"]}`, "92bd16aba39dc2b067f63c76001e36fe603b00ae2e09beebfac21ddd5be872e9", "b55d49a580a070da41e30d8ba1bb0c3387b300db397255136ca67c1cac97ddbb", combined},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root, cfg := boundFixture(t)
				ch := cfg.Checks["c"]
				ch.Bind = tc.bind
				cfg.Checks["c"] = ch
				cfg.Surfaces["api"] = config.Surface{Check: ch, ExtractorVersion: "v1"}
				definition := checkDefinition
				if tc.bind != nil {
					definition = `{"bind":` + tc.bindingJSON + `,` + strings.TrimPrefix(checkDefinition, "{")
				}
				if cfg.Fingerprint("c") != definition || strings.Contains(definition, "symlinks") {
					t.Fatalf("old definition bytes changed: %s", cfg.Fingerprint("c"))
				}
				capture := &Context{Env: []string{"BUILD_MODE=dev", "UNDECLARED=private-canary"}, OS: "linux", Arch: "amd64"}
				d, err := Check(root, cfg, "c", Local, capture)
				requireDigest(t, d, err, tc.checkHash, 1, fileset.SourceWalk)
				d, err = Surface(root, cfg, "api", capture)
				requireDigest(t, d, err, tc.surfaceHash, 1, fileset.SourceWalk)
			})
		}
	})
	t.Run("symlink_vectors", func(t *testing.T) {
		for _, tc := range []struct {
			name, checkHash, surfaceHash string
			inputs                       []string
			count                        int
			env, platform                bool
		}{
			{"ordinary", "2bdf5375835beddab7c588632af1aa6e3043c12dd34fce5047bfe87127172e20", "afb646a6e08e6cba856329d748e93f2ce9d62839a9ded8dd2748dc2f2fc91301", []string{"in.txt"}, 1, false, false},
			{"link", "32e10615ac0964427b47eee47448141e7a2e34ff75eb66831df47206a6ced2d4", "a77fc4212c3db4c80ddc095cf7e2978a7b797fc306d3d24d2131259d26c5356d", []string{"alias"}, 1, false, false},
			{"selected_target", "8d1cd15eabbfbdf1213d36c768221f04b35e02946b0a94cbf50ab70724554370", "0dd92799022034463a687f54812e32b281f236bbb36eb7db8a7a3477d0f9e8d8", []string{"alias", "target.txt"}, 2, false, false},
			{"empty", "0dd45243355ac48fc9b46ad257d192f4adfee7c0fe68e2019903109996c1a4dc", "f5808b23182d9f4c00965d8982b4a9af9aa8c01d9760d10405e2ca706728082f", []string{"missing"}, 0, false, false},
			{"changed", "37f6a17b50de27866cf784880eb6fe4d3e41887ec47983871da2315afcc6c8ec", "0ba4018c4defe1af1fcf57e7e14be459d4f69d6e6c5485cae107d50b72068879", []string{"alias"}, 1, false, false},
			{"env", "5e7002f9e20da709a0d21cda6df83650ab7461c1a2f074edcdd0d61ff39531c7", "ceb8c2ef5c05398b3fdc3e4499db63fa64e4016c2a6b290d2608d8a30b7392a8", []string{"alias"}, 1, true, false},
			{"platform", "06f379bebc52168c106094dcef9566a8622f24fa75847dc2b0795014920d11d1", "402735958b5e6d641353c18e2bdce2560c753df4378bf58d9263990708df6c8d", []string{"alias"}, 1, false, true},
			{"combined", "13725ae68b096944b9edd75b806c44f0b4a086da334d0672b15e81cad1c39044", "49bc3656a4ec28622baa167d2ce2ec8545473d69a6b202bc38e321c7d04a9dfa", []string{"alias"}, 1, true, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				bind := &config.Binding{Version: 1, Symlinks: "in-root-files"}
				if tc.env {
					bind.Env = publicBinding().Env
				}
				if tc.platform {
					bind.Platform = []string{"os", "arch"}
				}
				root, cfg := symlinkObservationFixture(t, tc.inputs, bind)
				if tc.name == "changed" {
					compatibilityWrite(t, root, "target.txt", "changed")
				}
				capture := &Context{Env: []string{"BUILD_MODE=dev"}, OS: "linux", Arch: "amd64"}
				d, err := Check(root, cfg, "c", Local, capture)
				requireDigest(t, d, err, tc.checkHash, tc.count, fileset.SourceWalk)
				d, err = Surface(root, cfg, "api", capture)
				requireDigest(t, d, err, tc.surfaceHash, tc.count, fileset.SourceWalk)
			})
		}
		if runtime.GOOS != "windows" {
			t.Run("executable", func(t *testing.T) {
				root, cfg := symlinkObservationFixture(t, []string{"alias"}, &config.Binding{Version: 1, Symlinks: "in-root-files"})
				if err := os.Chmod(filepath.Join(root, "target.txt"), 0o700); err != nil { // #nosec G302 -- Fixture intentionally tests executable-bit identity.
					t.Fatal(err)
				}
				d, err := Check(root, cfg, "c", Local, nil)
				requireDigest(t, d, err, "650c5e1a743358cf5e988ffc7746992194e4d56e7ac4608641f13006dfdfc3b4", 1, fileset.SourceWalk)
				d, err = Surface(root, cfg, "api", nil)
				requireDigest(t, d, err, "1d41318a2be15b6f0f6650692299b1bc4487b673af0f7a8e3e4f8de513285522", 1, fileset.SourceWalk)
			})
		}
	})
	t.Run("mutation_and_semantic_identity", func(t *testing.T) {
		root, cfg := symlinkObservationFixture(t, []string{"alias"}, &config.Binding{Version: 1, Symlinks: "in-root-files"})
		definition, surfaceDefinition := cfg.Fingerprint("c"), cfg.SurfaceFingerprint("api")
		const expected = `{"bind":{"version":1,"symlinks":"in-root-files"},"run":"true","workdir":"","timeout":"10m0s","inputs":["alias"],"exclude":["excluded/**"]}`
		if definition != expected {
			t.Fatalf("symlink-only definition: %s", definition)
		}
		before, err := Surface(root, cfg, "api", nil)
		if err != nil {
			t.Fatal(err)
		}
		build := func(d fileset.Digest) *surface.Snapshot {
			t.Helper()
			r := surface.Request{Schema: surface.Schema, SurfaceID: "api", ExtractorVersion: "v1", InputDigest: strings.TrimPrefix(d.Hash, "sha256:")}
			s, err := surface.Build(r, []byte(`{"schema":1,"items":[{"id":"route","value":{"path":"/health"}}]}`), nil)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		original := build(before)
		compatibilityWrite(t, root, "target.txt", "changed")
		after, err := Surface(root, cfg, "api", nil)
		if err != nil || after.Hash == before.Hash || after.FileCount != 1 {
			t.Fatalf("target mutation not observed: %+v %v", after, err)
		}
		changed := build(after)
		if original.Digest != changed.Digest || string(original.Canonical) != string(changed.Canonical) || changed.InputDigest == original.InputDigest || changed.Policy != "surface-json-v1" {
			t.Fatal("input freshness changed semantic surface identity")
		}
		t.Setenv("BUILD_MODE", "undeclared-private-canary")
		if cfg.Fingerprint("c") != definition || cfg.SurfaceFingerprint("api") != surfaceDefinition {
			t.Fatal("observations changed pure declarations")
		}
		ch := cfg.Checks["c"]
		ch.Bind = nil
		cfg.Checks["c"] = ch
		if cfg.Fingerprint("c") == definition {
			t.Fatal("binding declaration omitted from definition identity")
		}
	})
	t.Run("legacy_link_text_only", func(t *testing.T) {
		for _, bind := range []*config.Binding{nil, publicBinding(), {Version: 1, Platform: []string{"os", "arch"}}} {
			root, cfg := symlinkObservationFixture(t, []string{"alias"}, bind)
			before, err := Check(root, cfg, "c", Local, &Context{OS: "linux", Arch: "amd64"})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(root, "target.txt")); err != nil {
				t.Fatal(err)
			}
			after, err := Check(root, cfg, "c", Local, &Context{OS: "linux", Arch: "amd64"})
			if err != nil || before != after {
				t.Fatalf("default/env/platform-only link semantics changed: %+v %v", after, err)
			}
		}
	})
	t.Run("safe_reasons", symlinkObservationReasons)
	t.Run("combined_context", func(t *testing.T) {
		bind := publicBinding()
		bind.Symlinks, bind.Platform, bind.Env[0].AllowAbsent = "in-root-files", []string{"os", "arch"}, false
		root, cfg := symlinkObservationFixture(t, []string{"alias"}, bind)
		base := &Context{Env: []string{"BUILD_MODE=dev"}, OS: "linux", Arch: "amd64"}
		before, err := Check(root, cfg, "c", Local, base)
		if err != nil {
			t.Fatal(err)
		}
		for _, context := range []*Context{{Env: []string{"BUILD_MODE=prod"}, OS: "linux", Arch: "amd64"}, {Env: base.Env, OS: "windows", Arch: "amd64"}, {Env: base.Env, OS: "linux", Arch: "arm64"}} {
			next, err := Check(root, cfg, "c", Local, context)
			if err != nil || next.Hash == before.Hash {
				t.Fatalf("declared context change not observed: %+v %v", next, err)
			}
		}
		base.Env = append(base.Env, "UNDECLARED=private-canary")
		if next, err := Check(root, cfg, "c", Local, base); err != nil || next != before {
			t.Fatalf("undeclared context changed observation: %+v %v", next, err)
		}
		for _, tc := range []struct {
			env    []string
			reason string
		}{{nil, "context_env_absent"}, {[]string{"BUILD_MODE=private-canary"}, "context_env_value"}, {[]string{"BUILD_MODE=dev", "BUILD_MODE=prod"}, "context_env_ambiguous"}} {
			_, err := Check(root, cfg, "c", Local, &Context{Env: tc.env, OS: "linux"})
			if ContextReason(err) != tc.reason || err.Error() != tc.reason+": declared environment BUILD_MODE" {
				t.Fatalf("existing environment rejection changed: %v", err)
			}
		}
	})
	t.Run("relay_rejected_before_observation", func(t *testing.T) {
		root, cfg := symlinkObservationFixture(t, []string{"alias"}, &config.Binding{Version: 1, Symlinks: "in-root-files"})
		if err := RelayAdmission(cfg.Checks["c"]); !errors.Is(err, ErrRelayContext) {
			t.Fatalf("symlink-only relay admitted: %v", err)
		}
		d, err := Check(filepath.Join(root, "missing"), cfg, "c", Relay, nil)
		if !errors.Is(err, ErrRelayContext) || d != (fileset.Digest{}) || ContextReason(err) != "" {
			t.Fatalf("relay reached filesystem observation: %+v %v", d, err)
		}
	})
}

func symlinkObservationFixture(t *testing.T, inputs []string, bind *config.Binding) (string, *config.Config) {
	t.Helper()
	root, cfg := boundFixture(t)
	compatibilityWrite(t, root, "target.txt", "fixture")
	if err := os.Symlink("target.txt", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	ch := cfg.Checks["c"]
	ch.Inputs, ch.Bind = inputs, bind
	cfg.Checks["c"] = ch
	cfg.Surfaces["api"] = config.Surface{Check: ch, ExtractorVersion: "v1"}
	return root, cfg
}

func symlinkObservationReasons(t *testing.T) {
	for _, tc := range []struct{ name, reason string }{
		{"missing_root", "binding_input_unreadable"},
		{"excluded", "binding_target_rejected"},
		{"absolute", "binding_target_rejected"},
		{"oversized", "binding_limit_exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, cfg := symlinkObservationFixture(t, []string{"alias"}, &config.Binding{Version: 1, Symlinks: "in-root-files"})
			const canary = "private-target-canary"
			switch tc.name {
			case "missing_root":
				root = filepath.Join(root, canary)
			case "excluded":
				cfg.Exclude = append(cfg.Exclude, "target.txt")
			case "absolute":
				if err := os.Remove(filepath.Join(root, "alias")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(t.TempDir(), canary), filepath.Join(root, "alias")); err != nil {
					t.Fatal(err)
				}
			case "oversized":
				if err := os.Truncate(filepath.Join(root, "target.txt"), (256<<20)+1); err != nil {
					t.Fatal(err)
				}
			}
			for _, observe := range []func() (fileset.Digest, error){
				func() (fileset.Digest, error) { return Check(root, cfg, "c", Local, nil) },
				func() (fileset.Digest, error) { return Surface(root, cfg, "api", nil) },
			} {
				d, err := observe()
				if ContextReason(err) != tc.reason || d != (fileset.Digest{}) {
					t.Fatalf("safe denial: %+v %v, want %s", d, err, tc.reason)
				}
				var pathError *os.PathError
				if errors.As(err, &pathError) || strings.Contains(err.Error(), root) || strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), "target.txt") || len(err.Error()) > 128 {
					t.Fatalf("raw filesystem details leaked: %v", err)
				}
				if got := ContextReason(fmt.Errorf("observation: %w", err)); got != tc.reason {
					t.Fatalf("wrapped safe reason lost: %s", got)
				}
			}
		})
	}
	for _, err := range []error{nil, errors.New("binding_target_rejected"), errors.New("context_env_value"), &os.PathError{Op: "open", Path: "private-target-canary", Err: os.ErrPermission}} {
		if ContextReason(err) != "" {
			t.Fatal("untyped error became an authorized context reason")
		}
	}
}
