package observation

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
)

const compatibilityConfig = `version: 1
default_mode: m
modes: {m: [c]}
exclude: [excluded/**]
checks: {c: {run: 'true', inputs: ['**']}}
surfaces: {api: {run: 'true', inputs: ['**'], extractor_version: v1}}
`

const checkDefinition = `{"run":"true","workdir":"","timeout":"10m0s","inputs":["**"],"exclude":["excluded/**"]}`
const surfaceDefinition = `{"Definition":"{\"run\":\"true\",\"workdir\":\"\",\"timeout\":\"10m0s\",\"inputs\":[\"**\"],\"exclude\":[\"excluded/**\"]}","ExtractorVersion":"v1"}`

// These helpers initially exercised the original config/fileset boundary. The
// fixed expectations were verified there before any production caller migrated.
func observeCheck(root string, cfg *config.Config, name string) (fileset.Digest, error) {
	local, err := Check(root, cfg, name, Local, nil)
	if err != nil {
		return local, err
	}
	relay, err := Check(root, cfg, name, Relay, nil)
	if err != nil || relay != local {
		return fileset.Digest{}, fmt.Errorf("relay observation differs from local: %+v / %+v: %v", relay, local, err)
	}
	return local, nil
}

func observeSurface(root string, cfg *config.Config, name string) (fileset.Digest, error) {
	return Surface(root, cfg, name, nil)
}

func compatibilityWrite(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil { // #nosec G703 -- Fixed fixture-relative paths under a test-owned root.
		t.Fatal(err)
	}
}

func compatibilityGit(t *testing.T, root string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "core.autocrlf=false", "add", "--", "in.txt"}} {
		cmd := exec.Command("git", args...) // #nosec G204 -- Fixed Git fixture commands, no external arguments.
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
}

func requireDigest(t *testing.T, got fileset.Digest, err error, hash string, count int, source fileset.Source) {
	t.Helper()
	want := fileset.Digest{Hash: "sha256:" + hash, FileCount: count, Source: source}
	if err != nil || got != want {
		t.Fatalf("digest = %+v, %v; want %+v", got, err, want)
	}
}

func TestUnboundCompatibility(t *testing.T) {
	for _, source := range []fileset.Source{fileset.SourceWalk, fileset.SourceGit} {
		t.Run(string(source), func(t *testing.T) {
			for _, scenario := range []struct {
				name, checkHash, surfaceHash string
				count                        int
			}{
				{"original", "24cc33a6f09ffc477abd62e4044fa4700ae310d8ef59a50cde7ec92d326ffd7d", "70e4a1b89b175e19c0b6615cea72ec0f9b4cfbe74e0982d17a98119e4ba93cbe", 2},
				{"excluded_reserved", "24cc33a6f09ffc477abd62e4044fa4700ae310d8ef59a50cde7ec92d326ffd7d", "70e4a1b89b175e19c0b6615cea72ec0f9b4cfbe74e0982d17a98119e4ba93cbe", 2},
				{"content", "7c7141b34c2f8601df38f5ac0ce5b16271d3f2541807c31bfe18e3973a1a36e6", "6143826711bf3de074b05455850b5bb5c0021c016f071467ab8dd65a704e4456", 2},
				{"definition", "302436ef5b60d3b661cb0f9f8166021c56730af63c6f2a50ef65702fac80e26f", "70e4a1b89b175e19c0b6615cea72ec0f9b4cfbe74e0982d17a98119e4ba93cbe", 2},
				{"surface_version", "24cc33a6f09ffc477abd62e4044fa4700ae310d8ef59a50cde7ec92d326ffd7d", "2c3d334164a0ba6dcb6d28ec3b679c523506ef0047033edfe6406eabe676bd4a", 2},
				{"executable", "4b4504b3be0f00729927c536143dd21f678b834ecde66da4289a22f7f55543e0", "f90361e2202688240f863f806f15c7935f44ce1d33da61b9329f79819cdd272b", 2},
				{"symlink_text", "5771fcbb4c4db357c71a8d6b66948b44ab9340c1fd1aa6def7065b763b91c040", "6eb3c5133cbbeebe207851a08201f905bc296aa11b81c06a4d0d44abd262d17f", 3},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					root := t.TempDir()
					compatibilityWrite(t, root, "in.txt", "original")
					compatibilityWrite(t, root, "sub/data.txt", "data\n")
					if source == fileset.SourceGit {
						compatibilityGit(t, root)
					}
					cfg, err := config.Parse([]byte(compatibilityConfig))
					if err != nil {
						t.Fatal(err)
					}
					if cfg.Fingerprint("c") != checkDefinition || cfg.SurfaceFingerprint("api") != surfaceDefinition {
						t.Fatal("canonical definition bytes changed")
					}
					switch scenario.name {
					case "excluded_reserved":
						for _, rel := range []string{"excluded/noise", ".naru/noise", "sub/.git/noise"} {
							compatibilityWrite(t, root, rel, "ignored")
						}
						t.Setenv("NARU_OBSERVATION_FIXTURE", "ambient value is not input")
					case "content":
						compatibilityWrite(t, root, "in.txt", "changed")
					case "definition":
						ch := cfg.Checks["c"]
						ch.Run = "false"
						cfg.Checks["c"] = ch
					case "surface_version":
						s := cfg.Surfaces["api"]
						s.ExtractorVersion = "v2"
						cfg.Surfaces["api"] = s
					case "executable":
						if runtime.GOOS == "windows" {
							t.Skip("Windows does not expose Unix executable permission bits")
						}
						if err := os.Chmod(filepath.Join(root, "in.txt"), 0o700); err != nil { // #nosec G302 -- Test intentionally adds an executable bit to prove it changes the digest.
							t.Fatal(err)
						}
					case "symlink_text":
						if err := os.Symlink("excluded/target", filepath.Join(root, "link")); err != nil {
							if runtime.GOOS == "windows" {
								t.Skipf("Windows symlink creation unavailable: %v", err)
							}
							t.Fatal(err)
						}
					}
					d, err := observeCheck(root, cfg, "c")
					requireDigest(t, d, err, scenario.checkHash, scenario.count, source)
					d, err = observeSurface(root, cfg, "api")
					requireDigest(t, d, err, scenario.surfaceHash, scenario.count, source)
					if scenario.name == "symlink_text" {
						compatibilityWrite(t, root, "excluded/target", "target content is not observed")
						d, err = observeCheck(root, cfg, "c")
						requireDigest(t, d, err, scenario.checkHash, 3, source)
						if err := os.Remove(filepath.Join(root, "link")); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink("excluded/other", filepath.Join(root, "link")); err != nil {
							t.Fatal(err)
						}
						d, err = observeCheck(root, cfg, "c")
						requireDigest(t, d, err, "c3395626b9edaef5e78be1be1d1c1a2fc391c2d0c11dfbd50f95dc202e9ac53c", 3, source)
					}
				})
			}
			t.Run("pack", func(t *testing.T) { compatibilityPack(t, source) })
		})
	}
}

const compatibilityPackManifest = `schema: 1
id: demo
version: 1.0.0
requires: {tools: [z-missing, a-missing], os: [windows, linux, darwin]}
checks: {test: {run: 'true', inputs: [in.txt], timeout: 60s}}
surfaces: {api: {run: 'true', inputs: [in.txt], extractor_version: v1}}
`

func compatibilityPack(t *testing.T, source fileset.Source) {
	t.Helper()
	root := t.TempDir()
	compatibilityWrite(t, root, "in.txt", "original")
	compatibilityWrite(t, root, ".naru/config.yaml", "version: 1\ndefault_mode: m\nmodes: {m: [demo.test]}\npacks: [packs/demo/pack.yaml]\n")
	compatibilityWrite(t, root, "packs/demo/pack.yaml", compatibilityPackManifest)
	if source == fileset.SourceGit {
		compatibilityGit(t, root)
	}
	for _, scenario := range []struct{ asset, definition, surfaceDefinition, checkHash, surfaceHash string }{
		{"", `{"pack":"c454ffe12d9dc1a42a897898979665a80e82db19f27014414535205bd0b4e4c6","requires":{"tools":["a-missing","z-missing"],"os":["darwin","linux","windows"]},"run":"true","workdir":"","timeout":"1m0s","inputs":["in.txt"],"exclude":null}`, `{"Definition":"{\"pack\":\"c454ffe12d9dc1a42a897898979665a80e82db19f27014414535205bd0b4e4c6\",\"requires\":{\"tools\":[\"a-missing\",\"z-missing\"],\"os\":[\"darwin\",\"linux\",\"windows\"]},\"run\":\"true\",\"workdir\":\"\",\"timeout\":\"10m0s\",\"inputs\":[\"in.txt\"],\"exclude\":null}","ExtractorVersion":"v1"}`, "65156b2e03f9c896d60df74cfa11da7b06f4a0616020f830406ab312c13f2d37", "c67a45b39c8dc65b8789d47e2a97674e8e53085e96d3a38ae73a9ffda69be7ce"},
		{"asset\n", `{"pack":"f67b813453b2c6906f6f03cc372ac19fdf33b7e775c8e1c4039ca1cae7f083e8","requires":{"tools":["a-missing","z-missing"],"os":["darwin","linux","windows"]},"run":"true","workdir":"","timeout":"1m0s","inputs":["in.txt"],"exclude":null}`, `{"Definition":"{\"pack\":\"f67b813453b2c6906f6f03cc372ac19fdf33b7e775c8e1c4039ca1cae7f083e8\",\"requires\":{\"tools\":[\"a-missing\",\"z-missing\"],\"os\":[\"darwin\",\"linux\",\"windows\"]},\"run\":\"true\",\"workdir\":\"\",\"timeout\":\"10m0s\",\"inputs\":[\"in.txt\"],\"exclude\":null}","ExtractorVersion":"v1"}`, "5ef120ff5b32c2e3a912c35cfd9edffaf350d3369507db19a1b26d628e365542", "15869f0472892a16bd27cbf4a36fb10ead84cdee8977548f70573cc1b6f9a686"},
	} {
		if scenario.asset != "" {
			compatibilityWrite(t, root, "packs/demo/helper.sh", scenario.asset)
		}
		cfg, err := config.Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Fingerprint("demo.test") != scenario.definition || cfg.SurfaceFingerprint("demo.api") != scenario.surfaceDefinition {
			t.Fatal("pack definition bytes changed")
		}
		d, err := observeCheck(root, cfg, "demo.test")
		requireDigest(t, d, err, scenario.checkHash, 1, source)
		d, err = observeSurface(root, cfg, "demo.api")
		requireDigest(t, d, err, scenario.surfaceHash, 1, source)
	}
}

func TestObservationProgrammingErrors(t *testing.T) {
	cfg, err := config.Parse([]byte(compatibilityConfig))
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "missing")
	for _, purpose := range []Purpose{"", "unknown"} {
		d, err := Check(root, cfg, "c", purpose, nil)
		if err == nil || err.Error() != fmt.Sprintf("observation: unknown check purpose %q", purpose) || d != (fileset.Digest{}) {
			t.Fatalf("unknown purpose reached observation: %+v %v", d, err)
		}
	}
	d, err := Check(root, cfg, "missing", Local, nil)
	if err == nil || err.Error() != `observation: unknown check "missing"` || d != (fileset.Digest{}) {
		t.Fatalf("unknown check reached observation: %+v %v", d, err)
	}
	d, err = Surface(root, cfg, "missing", nil)
	if err == nil || err.Error() != `observation: unknown surface "missing"` || d != (fileset.Digest{}) {
		t.Fatalf("unknown surface reached observation: %+v %v", d, err)
	}
}
