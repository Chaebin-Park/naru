package config

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const toolBindingFixture = `{version: 1, tools: [{path: tools/checker}]}`

func TestToolArtifactBindingConfig(t *testing.T) {
	t.Run("valid_tools", func(t *testing.T) {
		if _, err := Parse([]byte(bindingConfig(`{version: 1, tools: [{path: tools/checker}]}`))); err != nil {
			t.Fatalf("valid explicit tool artifact declaration rejected: %v", err)
		}
	})
	for _, source := range []string{"config", "pack"} {
		for _, collection := range []string{"checks", "surfaces"} {
			t.Run(source+"/"+collection, func(t *testing.T) {
				fields := "run: 'true', inputs: [in.txt]"
				other := "surfaces: {bind: {" + fields + ", extractor_version: v1}}\n"
				if collection == "surfaces" {
					other = "checks: {bind: {" + fields + "}}\n"
					fields += ", extractor_version: v1"
				}
				for _, tc := range []struct {
					name, binding string
					valid         bool
				}{
					{"tools_only", toolBindingFixture, true},
					{"combined", `{version: 1, symlinks: in-root-files, platform: [os, arch], env: [{name: MODE, mode: public-value, values: [dev], allow_absent: false}], tools: [{path: tools/checker}]}`, true},
					{"literal_unicode", `{version: 1, tools: [{path: '도구/[check]{a} tool'}]}`, true},
					{"explicit_string", `{version: 1, tools: [{path: !!str checker}]}`, true},
					{"missing_version", `{tools: [{path: checker}]}`, false},
					{"wrong_version", `{version: 2, tools: [{path: checker}]}`, false},
					{"version_string", `{version: '1', tools: [{path: checker}]}`, false},
					{"null", `{version: 1, tools: null}`, false},
					{"empty", `{version: 1, tools: []}`, false},
					{"empty_combined", `{version: 1, platform: [os], tools: []}`, false},
					{"scalar", `{version: 1, tools: checker}`, false},
					{"mapping", `{version: 1, tools: {path: checker}}`, false},
					{"sequence_tag", `{version: 1, tools: !custom [{path: checker}]}`, false},
					{"scalar_entry", `{version: 1, tools: [checker]}`, false},
					{"null_entry", `{version: 1, tools: [null]}`, false},
					{"mapping_tag", `{version: 1, tools: [!custom {path: checker}]}`, false},
					{"missing_path", `{version: 1, tools: [{}]}`, false},
					{"null_path", `{version: 1, tools: [{path: null}]}`, false},
					{"empty_path", `{version: 1, tools: [{path: ''}]}`, false},
					{"boolean_path", `{version: 1, tools: [{path: true}]}`, false},
					{"number_path", `{version: 1, tools: [{path: 7}]}`, false},
					{"binary_path", `{version: 1, tools: [{path: !!binary Y2hlY2tlcg==}]}`, false},
					{"custom_path", `{version: 1, tools: [{path: !custom checker}]}`, false},
					{"binary_key", `{version: 1, tools: [{!!binary cGF0aA==: checker}]}`, false},
					{"unknown_key", `{version: 1, tools: [{path: checker, extra: true}]}`, false},
					{"duplicate_key", `{version: 1, tools: [{path: checker, path: other}]}`, false},
					{"duplicate_tools", `{version: 1, tools: [{path: checker}], tools: [{path: other}]}`, false},
					{"duplicate_path", `{version: 1, tools: [{path: checker}, {path: checker}]}`, false},
					{"fold_collision", `{version: 1, tools: [{path: Checker}, {path: checker}]}`, false},
					{"unicode_fold_collision", `{version: 1, tools: [{path: Kelvin}, {path: Kelvin}]}`, false},
					{"path_alias", `{version: 1, tools: [{path: &p checker}, {path: *p}]}`, false},
					{"entry_alias", `{version: 1, tools: [&p {path: checker}, *p]}`, false},
					{"entry_merge", `{version: 1, tools: [{<<: {path: checker}}]}`, false},
					{"binding_merge", `{version: 1, <<: {tools: [{path: checker}]}}`, false},
				} {
					t.Run(tc.name, func(t *testing.T) {
						cfg, err := parseBindingNames(t, source, other+collection+": {bind: {"+fields+", bind: "+tc.binding+"}}\n")
						if !tc.valid {
							if err == nil || !strings.Contains(err.Error(), "bind") {
								t.Fatalf("invalid tools escaped binding validation: %v", err)
							}
							return
						}
						if err != nil {
							t.Fatal(err)
						}
						name := "bind"
						if source == "pack" {
							name = "demo.bind"
						}
						bound, unbound := cfg.Checks[name].Bind, cfg.Surfaces[name].Bind
						if collection == "surfaces" {
							bound, unbound = unbound, bound
						}
						if bound == nil || len(bound.Tools) != 1 || unbound != nil {
							t.Fatal("binding lost or inherited by ordinary bind name")
						}
					})
				}
				entry := "{" + fields + ", bind: " + toolBindingFixture + "}"
				for _, tc := range []struct{ name, body string }{
					{"root_merge", "<<: {" + collection + ": {bind: " + entry + "}}"},
					{"collection_merge", collection + ": {<<: {bind: " + entry + "}}"},
					{"entry_merge", collection + ": {bind: {<<: " + entry + "}}"},
					{"entry_alias", collection + ": {first: &e " + entry + ", bind: *e}"},
					{"binding_alias", collection + ": {first: {" + fields + ", bind: &b " + toolBindingFixture + "}, bind: {" + fields + ", bind: *b}}"},
					{"duplicate_decoded_name", collection + ": {bind: " + entry + ", !!binary YmluZA==: {" + fields + "}}"},
					{"duplicate_alias_name", collection + ": {&name bind: {" + fields + "}, *name: " + entry + "}"},
					{"duplicate_merge_name", collection + ": {bind: " + entry + ", <<: {bind: {" + fields + "}}}"},
				} {
					t.Run(tc.name, func(t *testing.T) {
						if _, err := parseBindingNames(t, source, other+tc.body+"\n"); err == nil || !strings.Contains(err.Error(), "bind") {
							t.Fatalf("inherited/hidden binding accepted: %v", err)
						}
					})
				}
			})
		}
	}
	t.Run("path_boundaries", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			paths []string
			valid bool
		}{
			{"one", []string{"checker"}, true},
			{"bytes_1024", []string{strings.Repeat("a", 1024)}, true},
			{"bytes_1025", []string{strings.Repeat("a", 1025)}, false},
			{"utf8_bytes", []string{strings.Repeat("한", 342)}, false},
			{"components_128", []string{strings.Repeat("a/", 127) + "a"}, true},
			{"components_129", []string{strings.Repeat("a/", 128) + "a"}, false},
			{"normalization_distinct", []string{"é", "e\u0301"}, true},
			{"non_ascii_fold", []string{"ſcript", "script"}, false},
		} {
			t.Run(tc.name, func(t *testing.T) { assertToolPaths(t, tc.paths, tc.valid) })
		}
		for _, path := range []string{"", "/checker", `C:/checker`, `\\server\checker`, `tools\checker`, "./checker", "../checker", "a//b", "a/", "a/../b", "a/./b", "a\x00b", "a\u0085b", "a\u200db", "a*", "a?", "a:", "a<", "a>", `a"`, "a|", "a.", "a ", ".git/x", "a/.GIT/x", ".NaRu/x", "CON", "con.txt", "COM¹.txt", "LPT9", "CONOUT$"} {
			assertToolPaths(t, []string{path}, false)
		}
		for _, path := range []string{"a b", "a/.naru/checker", "[a]{b}", "도구/checker"} {
			assertToolPaths(t, []string{path}, true)
		}
		b := &Binding{Version: 1, Tools: []ToolArtifact{{Path: string([]byte{0xff})}}}
		if b.Validate() == nil {
			t.Fatal("invalid UTF-8 accepted by direct API")
		}
		b = &Binding{Version: 1, Platform: []string{"os"}, Tools: []ToolArtifact{}}
		if b.Validate() == nil {
			t.Fatal("explicit empty tools accepted by direct API")
		}
	})
	t.Run("counts", func(t *testing.T) {
		for _, n := range []int{0, 1, 32, 33} {
			paths := make([]string, n)
			for i := range paths {
				paths[i] = fmt.Sprintf("tools/checker%d", i)
			}
			assertToolPaths(t, paths, n > 0 && n <= 32)
		}
	})
	t.Run("no_pack_inheritance", func(t *testing.T) {
		if _, err := parseBindingNames(t, "pack", "bind: "+toolBindingFixture+"\nchecks: {bind: {run: 'true', inputs: [in.txt]}}\n"); err == nil {
			t.Fatal("pack-level binding default accepted")
		}
	})
}

func assertToolPaths(t *testing.T, paths []string, valid bool) {
	t.Helper()
	tools := make([]ToolArtifact, len(paths))
	for i, path := range paths {
		tools[i].Path = path
	}
	b := &Binding{Version: 1, Tools: tools}
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	// YAML folds a literal NEL as a line break; escape it to test the decoded path.
	encoded := strings.ReplaceAll(string(data), "\u0085", `\u0085`)
	_, parseErr := Parse([]byte(bindingConfig(encoded)))
	if (b.Validate() == nil) != valid || (parseErr == nil) != valid {
		t.Fatalf("path validation disagrees for %q: valid=%t, parse=%v", paths, valid, parseErr)
	}
	if !valid && parseErr != nil {
		for _, path := range paths {
			if len(path) > 12 && strings.Contains(parseErr.Error(), path) {
				t.Fatal("invalid path echoed in bounded error")
			}
		}
	}
}

func TestToolArtifactBindingDefinitionPurity(t *testing.T) {
	t.Run("canonical_order", func(t *testing.T) {
		b := &Binding{Version: 1, Tools: []ToolArtifact{{"é"}, {"z"}, {"A"}}, Platform: []string{"os", "arch"}, Env: []PublicEnv{{Name: "MODE", Mode: "public-value", Values: []string{"prod", "dev"}, AllowAbsent: true}}}
		cfg, err := Parse([]byte(bindingConfig(toolBindingFixture)))
		if err != nil {
			t.Fatal(err)
		}
		ch := cfg.Checks["c"]
		ch.Bind, ch.packDigest = b, "fixed-pack-digest"
		cfg.Checks["c"] = ch
		cfg.Surfaces = map[string]Surface{"api": {Check: ch, ExtractorVersion: "v1"}}
		original, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		first, firstSurface := cfg.Fingerprint("c"), cfg.SurfaceFingerprint("api")
		t.Setenv("MODE", "ambient-private-canary")
		packFile(t, t.TempDir(), "é", "unrelated filesystem bytes")
		c := b.Canonical()
		if !reflect.DeepEqual(c.Tools, []ToolArtifact{{"A"}, {"z"}, {"é"}}) {
			t.Fatalf("not raw byte order: %+v", c.Tools)
		}
		ch.Bind = c
		cfg.Checks["c"], cfg.Surfaces["api"] = ch, Surface{Check: ch, ExtractorVersion: "v1"}
		if first != cfg.Fingerprint("c") || firstSurface != cfg.SurfaceFingerprint("api") {
			t.Fatal("order or ambient state changed pure definition with other inputs fixed")
		}
		c.Tools[0].Path, c.Env[0].Values[0], c.Platform[0] = "changed", "changed", "changed"
		after, err := json.Marshal(b)
		if err != nil || string(after) != string(original) {
			t.Fatal("canonical copy shared caller storage")
		}
		if first == cfg.Fingerprint("c") || firstSurface == cfg.SurfaceFingerprint("api") {
			t.Fatal("declaration changes did not change definition")
		}
	})
	t.Run("pack_raw_bytes", func(t *testing.T) {
		root := t.TempDir()
		packFile(t, root, ".naru/config.yaml", "version: 1\ndefault_mode: m\nmodes: {m: [demo.c]}\npacks: [packs/demo/pack.yaml]\n")
		binding := `{version: 1, tools: [{path: tools/checker}, {path: tools/helper}]}`
		pack := "schema: 1\nid: demo\nversion: v1\nchecks: {c: {run: 'true', inputs: [input.txt], bind: " + binding + "}}\nsurfaces: {api: {run: 'true', inputs: [input.txt], extractor_version: v1, bind: " + binding + "}}\n"
		packFile(t, root, "packs/demo/pack.yaml", pack)
		first, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		packFile(t, root, "packs/demo/pack.yaml", strings.ReplaceAll(pack, "{path: tools/checker}, {path: tools/helper}", "{path: tools/helper}, {path: tools/checker}"))
		second, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first.Checks["demo.c"].Bind.Canonical(), second.Checks["demo.c"].Bind.Canonical()) || !reflect.DeepEqual(first.Surfaces["demo.api"].Bind.Canonical(), second.Surfaces["demo.api"].Bind.Canonical()) {
			t.Fatal("canonical declarations changed")
		}
		if first.Checks["demo.c"].packDigest == second.Checks["demo.c"].packDigest || first.Surfaces["demo.api"].packDigest == second.Surfaces["demo.api"].packDigest || first.Fingerprint("demo.c") == second.Fingerprint("demo.c") || first.SurfaceFingerprint("demo.api") == second.SurfaceFingerprint("demo.api") {
			t.Fatal("raw pack YAML was normalized")
		}
	})
	t.Run("omitted_bytes", func(t *testing.T) {
		for _, tc := range []struct{ binding, want string }{
			{`{version: 1, platform: [os]}`, `{"version":1,"platform":["os"]}`},
			{bindingFixture, `{"version":1,"env":[{"name":"BUILD_MODE","mode":"public-value","values":["dev","prod"],"allow_absent":false}],"platform":["arch","os"]}`},
			{symlinkBindingFixture, `{"version":1,"symlinks":"in-root-files"}`},
		} {
			cfg, err := Parse([]byte(bindingConfig(tc.binding)))
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(cfg.Checks["c"].Bind.Canonical())
			want := `{"bind":` + tc.want + `,"run":"true","workdir":"","timeout":"10m0s","inputs":["in.txt"],"exclude":null}`
			if err != nil || string(data) != tc.want || cfg.Fingerprint("c") != want {
				t.Fatalf("omitted tools changed old bytes: %s %v", data, err)
			}
		}
	})
}
