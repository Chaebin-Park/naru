package observation

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
)

func publicBinding() *config.Binding {
	return &config.Binding{Version: 1, Env: []config.PublicEnv{{Name: "BUILD_MODE", Mode: "public-value", Values: []string{"prod", "", "dev"}, AllowAbsent: true}}}
}
func boundFixture(t *testing.T) (string, *config.Config) {
	t.Helper()
	root := t.TempDir()
	compatibilityWrite(t, root, "in.txt", "fixture")
	cfg, err := config.Parse([]byte(compatibilityConfig))
	if err != nil {
		t.Fatal(err)
	}
	ch := cfg.Checks["c"]
	ch.Bind = publicBinding()
	cfg.Checks["c"] = ch
	return root, cfg
}
func TestContextBindingObservation(t *testing.T) {
	root, cfg := boundFixture(t)
	// Fixed vectors pin the canonical definition, context encoding and file framing.
	const definition = `{"bind":{"version":1,"env":[{"name":"BUILD_MODE","mode":"public-value","values":["","dev","prod"],"allow_absent":true}]},"run":"true","workdir":"","timeout":"10m0s","inputs":["**"],"exclude":["excluded/**"]}`
	if cfg.Fingerprint("c") != definition {
		t.Fatal("bound definition bytes changed")
	}
	var previous string
	for _, tc := range []struct {
		env   []string
		tag   string
		index *int
		hash  string
	}{
		{nil, "absent", nil, "sha256:672fbcd5163502b6a69c32871521d94eb367faa39711ce37f77f3893b5d9ea2f"},
		{[]string{"BUILD_MODE="}, "value", intPointer(0), "sha256:7fdb29889351abbe5789aeee84e24146bfe726577942f983d247518b6b176a7c"},
		{[]string{"BUILD_MODE=dev"}, "value", intPointer(1), "sha256:bc04270981820677cb72ace17d074c08aabc1a31054f4943908c64df4382c990"},
		{[]string{"BUILD_MODE=prod"}, "value", intPointer(2), "sha256:5ae15bb814733e78f71c6eef3c1364c04348a69df0b158b20d407b74ffae48b9"},
	} {
		c := &Context{Env: tc.env, OS: "linux", Arch: "amd64"}
		salt, err := contextSalt(cfg.Fingerprint("c"), cfg.Checks["c"].Bind, c)
		if err != nil {
			t.Fatal(err)
		}
		var encoded struct {
			Domain string
			Env    []selection
		}
		if err := json.Unmarshal([]byte(salt), &encoded); err != nil {
			t.Fatal(err)
		}
		if encoded.Domain != "naru-public-context-v1" || len(encoded.Env) != 1 || encoded.Env[0].Tag != tc.tag || !reflect.DeepEqual(encoded.Env[0].Index, tc.index) {
			t.Fatalf("wrong finite encoding: %s", salt)
		}
		d, err := Check(root, cfg, "c", Local, c)
		if err != nil || d.FileCount != 1 || d.Source != fileset.SourceWalk || d.Hash == previous || d.Hash != tc.hash {
			t.Fatalf("selection digest %+v %v", d, err)
		}
		expected, err := fileset.Compute(root, cfg.Checks["c"].Inputs, cfg.Exclude, salt)
		if err != nil || d != expected {
			t.Fatalf("salt not used: %+v %v", expected, err)
		}
		previous = d.Hash
		c.Env = append(c.Env, "UNDECLARED=private-canary")
		again, err := Check(root, cfg, "c", Local, c)
		if err != nil || again != d {
			t.Fatal("unrelated context changed digest")
		}
	}
	t.Setenv("BUILD_MODE", "REJECTED-CONTEXT-CANARY")
	cfg.Checks["c"].Bind.Env[0].AllowAbsent = false
	for _, c := range []*Context{{OS: "linux"}, {Env: []string{"BUILD_MODE=REJECTED-CONTEXT-CANARY"}, OS: "linux"}, {Env: []string{"BUILD_MODE=dev", "BUILD_MODE=dev"}, OS: "linux"}} {
		d, err := Check(root, cfg, "c", Local, c)
		if ContextReason(err) == "" || d != (fileset.Digest{}) || strings.Contains(err.Error(), "REJECTED-CONTEXT-CANARY") {
			t.Fatalf("unsafe rejection: %+v %v", d, err)
		}
	}
	d, err := Check(root, cfg, "c", Relay, nil)
	if !errors.Is(err, ErrRelayContext) || d != (fileset.Digest{}) {
		t.Fatal("relay reached context: ", err)
	}
	// An unbound observation ignores even an unusable supplied capture.
	ch := cfg.Checks["c"]
	ch.Bind = nil
	cfg.Checks["c"] = ch
	d, err = Check(root, cfg, "c", Local, &Context{Env: []string{"BUILD_MODE=bad", "BUILD_MODE=bad"}})
	if err != nil || d.Hash == "" {
		t.Fatal("unbound capture changed behavior")
	}
}
func intPointer(v int) *int { return &v }

func TestContextBindingEnvironmentNames(t *testing.T) {
	for _, tc := range []struct {
		name, goos, decl string
		env              []string
		reason           string
		tag              string
	}{
		{"unix_case", "linux", "BUILD_MODE", []string{"build_mode=dev"}, "", "absent"},
		{"unix_distinct", "darwin", "BUILD_MODE", []string{"BUILD_MODE=dev", "build_mode=prod"}, "", "value"},
		{"unix_duplicate", "linux", "BUILD_MODE", []string{"BUILD_MODE=dev", "BUILD_MODE=dev"}, "context_env_ambiguous", ""},
		{"windows_case", "windows", "BUILD_MODE", []string{"build_mode=dev", "=C:=C:\\fixture"}, "", "value"},
		{"windows_duplicate_equal", "windows", "BUILD_MODE", []string{"BUILD_MODE=dev", "build_mode=dev"}, "context_env_ambiguous", ""},
		{"windows_duplicate_different", "windows", "BUILD_MODE", []string{"BUILD_MODE=dev", "build_mode=prod"}, "context_env_ambiguous", ""},
		{"kelvin_collision", "windows", "KEY", []string{"KEY=dev"}, "context_env_ambiguous", ""},
		{"long_s_presence", "windows", "SYSTEMROOT", []string{"ſYSTEMROOT=dev"}, "context_env_ambiguous", ""},
		{"systemroot_empty", "windows", "SYSTEMROOT", nil, "", "value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := publicBinding()
			b.Env[0].Name = tc.decl
			env := append([]string(nil), tc.env...)
			c := &Context{Env: env, OS: tc.goos, Arch: "amd64"}
			salt, err := contextSalt("definition", b, c)
			if ContextReason(err) != tc.reason {
				t.Fatalf("reason %v expected %s", err, tc.reason)
			}
			if tc.reason != "" {
				if salt != "" {
					t.Fatal("rejected context encoded")
				}
				return
			}
			if err != nil || !strings.Contains(salt, `"tag":"`+tc.tag+`"`) {
				t.Fatalf("selection %s %v", salt, err)
			}
			if !reflect.DeepEqual(env, tc.env) {
				t.Fatal("capture mutated")
			}
		})
	}
	b := publicBinding()
	b.Env[0].Name = "SYSTEMROOT"
	b.Env[0].Values = []string{"dev"}
	if _, err := contextSalt("definition", b, &Context{OS: "windows"}); ContextReason(err) != "context_env_value" {
		t.Fatal("allow_absent authorized effective empty SYSTEMROOT")
	}
	env := []string{"=C:=C:\\fixture", "build_mode=dev"}
	normalized := launchEnvironment(env, "windows")
	if len(normalized) != 3 || normalized[0] != env[0] || normalized[2] != "SYSTEMROOT=" {
		t.Fatal("drive or SYSTEMROOT normalization")
	}
	if runtime.GOOS == "windows" {
		t.Run("native_children", nativeContextEnvironment)
	}
}

// Runs with native Windows os/exec and the test toolchain, never a folded-map mock.
func nativeContextEnvironment(t *testing.T) {
	t.Helper()
	for _, tc := range []struct {
		name      string
		env       []string
		key, want string
		present   bool
		denied    bool
	}{
		{"ascii_case", []string{"build_mode=dev"}, "BUILD_MODE", "dev", true, false},
		{"duplicates_equal", []string{"BUILD_MODE=dev", "build_mode=dev"}, "BUILD_MODE", "dev", true, true},
		{"duplicates_different", []string{"BUILD_MODE=dev", "build_mode=prod"}, "BUILD_MODE", "prod", true, true},
		{"kelvin", []string{"KEY=dev", "KEY=prod"}, "KEY", "", false, true},
		{"long_s", []string{"SYSTEMROOT=dev", "ſYSTEMROOT=prod"}, "SYSTEMROOT", "", false, true},
		{"systemroot_empty", nil, "SYSTEMROOT", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := launchEnvironment(append([]string{"=C:=C:\\fixture"}, tc.env...), "windows")
			b := publicBinding()
			b.Env[0].Name = tc.key
			_, err := contextSalt("fixture", b, &Context{Env: env, OS: "windows", Arch: runtime.GOARCH})
			if tc.denied != (ContextReason(err) == "context_env_ambiguous") {
				t.Fatalf("admission %v", err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestContextBindingEnvironmentChild$") // #nosec G204 G702 -- Fixed helper in the test-owned binary.
			cmd.Env = append(env, "NARU_CONTEXT_CHILD=1", "NARU_CONTEXT_KEY="+tc.key)
			// Test no late SYSTEMROOT read even when the parent changes after capture.
			t.Setenv("SYSTEMROOT", "later-parent-value")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("native child: %v %s", err, out)
			}
			var got struct {
				Value   string
				Present bool
				Drive   bool
			}
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("native child output: %v %s", err, out)
			}
			if !got.Drive {
				t.Fatal("native child lost drive entry")
			}
			if !tc.denied && (got.Value != tc.want || got.Present != tc.present) {
				t.Fatalf("native lookup %+v", got)
			}
			if tc.name == "duplicates_equal" || tc.name == "duplicates_different" {
				if got.Value != tc.want || !got.Present {
					t.Fatalf("native dedup %+v", got)
				}
			}
			// Unicode cases are deliberately denied, regardless of platform lookup:
			// report actual child lookup without treating a modeled fold as proof.
			t.Logf("native %s lookup %s: present=%t value=%q; context denied=%t", tc.name, tc.key, got.Present, got.Value, tc.denied)
		})
	}
}
func TestContextBindingEnvironmentChild(t *testing.T) {
	if os.Getenv("NARU_CONTEXT_CHILD") != "1" {
		return
	}
	value, present := os.LookupEnv(os.Getenv("NARU_CONTEXT_KEY"))
	drive := false
	for _, entry := range os.Environ() {
		if entry == "=C:=C:\\fixture" {
			drive = true
		}
	}
	data, err := json.Marshal(struct {
		Value   string
		Present bool
		Drive   bool
	}{value, present, drive})
	if err != nil {
		panic(err)
	}
	if _, err := fmt.Print(string(data)); err != nil {
		panic(err)
	}
	os.Exit(0)
}
func TestContextBindingProcessPlatform(t *testing.T) {
	root, cfg := boundFixture(t)
	for _, selectors := range [][]string{{"os"}, {"arch"}, {"arch", "os"}} {
		ch := cfg.Checks["c"]
		ch.Bind = &config.Binding{Version: 1, Platform: selectors}
		cfg.Checks["c"] = ch
		base := &Context{OS: "linux", Arch: "amd64"}
		d, err := Check(root, cfg, "c", Local, base)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			os, arch string
			change   string
		}{{"windows", "amd64", "os"}, {"linux", "arm64", "arch"}, {"linux", "amd64", "env"}} {
			next, err := Check(root, cfg, "c", Local, &Context{Env: []string{"GOOS=changed", "GOARCH=changed"}, OS: tc.os, Arch: tc.arch})
			if err != nil {
				t.Fatal(err)
			}
			wantChange := false
			for _, p := range selectors {
				if p == tc.change {
					wantChange = true
				}
			}
			if (next.Hash != d.Hash) != wantChange {
				t.Fatalf("platform selectors %v: %s", selectors, tc.change)
			}
		}
	}
	capture := Capture()
	if capture.OS != runtime.GOOS || capture.Arch != runtime.GOARCH {
		t.Fatal("process platform not captured")
	}
	ch := cfg.Checks["c"]
	ch.Requires = config.Requirements{Tools: []string{"naru-missing-tool"}, OS: []string{"windows"}}
	cfg.Checks["c"] = ch
	if _, err := Check(root, cfg, "c", Local, nil); err != nil {
		t.Fatalf("observation probed prerequisites: %v", err)
	}
}
