package config

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const symlinkBindingFixture = `{version: 1, symlinks: in-root-files}`

func TestSymlinkBindingConfig(t *testing.T) {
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
					{"only", symlinkBindingFixture, true},
					{"quoted", `{version: 1, symlinks: "in-root-files"}`, true},
					{"string_tag", `{version: 1, symlinks: !!str in-root-files}`, true},
					{"env", `{version: 1, symlinks: in-root-files, env: [{name: MODE, mode: public-value, values: [dev], allow_absent: false}]}`, true},
					{"platform", `{version: 1, symlinks: in-root-files, platform: [os, arch]}`, true},
					{"combined", strings.Replace(bindingFixture, "version: 1", "version: 1, symlinks: in-root-files", 1), true},
					{"bind_null", "null", false},
					{"bind_scalar", "in-root-files", false},
					{"bind_sequence", "[in-root-files]", false},
					{"bind_tag", "!custom " + symlinkBindingFixture, false},
					{"null", `{version: 1, symlinks: null}`, false},
					{"implicit_null", `{version: 1, symlinks:}`, false},
					{"empty", `{version: 1, symlinks: ''}`, false},
					{"empty_with_platform", `{version: 1, symlinks: '', platform: [os]}`, false},
					{"bool", `{version: 1, symlinks: true}`, false},
					{"integer", `{version: 1, symlinks: 1}`, false},
					{"sequence", `{version: 1, symlinks: [in-root-files]}`, false},
					{"mapping", `{version: 1, symlinks: {mode: in-root-files}}`, false},
					{"unknown_value", `{version: 1, symlinks: all}`, false},
					{"case", `{version: 1, symlinks: IN-ROOT-FILES}`, false},
					{"space", `{version: 1, symlinks: 'in-root-files '}`, false},
					{"custom_tag", `{version: 1, symlinks: !custom in-root-files}`, false},
					{"binary_tag", `{version: 1, symlinks: !!binary aW4tcm9vdC1maWxlcw==}`, false},
					{"key_tag", `{version: 1, !!binary c3ltbGlua3M=: in-root-files}`, false},
					{"missing_version", `{symlinks: in-root-files}`, false},
					{"null_version", `{version: null, symlinks: in-root-files}`, false},
					{"string_version", `{version: '1', symlinks: in-root-files}`, false},
					{"float_version", `{version: 1.0, symlinks: in-root-files}`, false},
					{"future_version", `{version: 2, symlinks: in-root-files}`, false},
					{"duplicate", `{version: 1, symlinks: in-root-files, symlinks: in-root-files}`, false},
					{"empty_tools", `{version: 1, symlinks: in-root-files, tools: []}`, false},
					{"unknown_key", `{version: 1, symlinks: in-root-files, unknown: []}`, false},
					{"merge", `{version: 1, <<: {symlinks: in-root-files}}`, false},
					{"null_env", `{version: 1, symlinks: in-root-files, env: null}`, false},
					{"empty_env", `{version: 1, symlinks: in-root-files, env: []}`, false},
					{"invalid_env", `{version: 1, symlinks: in-root-files, env: [{name: NARU_TOKEN, mode: public-value, values: [dev], allow_absent: false}]}`, false},
					{"duplicate_env", `{version: 1, symlinks: in-root-files, env: [{name: MODE, mode: public-value, values: [dev], allow_absent: false}, {name: mode, mode: public-value, values: [dev], allow_absent: false}]}`, false},
					{"null_platform", `{version: 1, symlinks: in-root-files, platform: null}`, false},
					{"empty_platform", `{version: 1, symlinks: in-root-files, platform: []}`, false},
					{"duplicate_platform", `{version: 1, symlinks: in-root-files, platform: [os, os]}`, false},
					{"unknown_platform", `{version: 1, symlinks: in-root-files, platform: [cpu]}`, false},
				} {
					t.Run(tc.name, func(t *testing.T) {
						body := other + collection + ": {bind: {" + fields + ", bind: " + tc.binding + "}}\n"
						cfg, err := parseBindingNames(t, source, body)
						if !tc.valid {
							if err == nil || !strings.Contains(err.Error(), "bind") {
								t.Fatalf("invalid binding accepted or missed preflight: %v", err)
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
						b, unbound := cfg.Checks[name].Bind, cfg.Surfaces[name].Bind
						if collection == "surfaces" {
							b, unbound = unbound, b
						}
						if b == nil || b.Symlinks != "in-root-files" || unbound != nil {
							t.Fatal("binding lost or inherited by an undeclared sibling")
						}
					})
				}
				entry := "{" + fields + ", bind: " + symlinkBindingFixture + "}"
				for _, tc := range []struct{ name, body string }{
					{"root_merge", "<<: {" + collection + ": {bind: " + entry + "}}"},
					{"collection_merge", collection + ": {<<: {bind: " + entry + "}}"},
					{"entry_merge", collection + ": {bind: {<<: " + entry + "}}"},
					{"entry_alias", collection + ": {first: &entry " + entry + ", bind: *entry}"},
					{"binding_alias", collection + ": {first: {" + fields + ", bind: &b " + symlinkBindingFixture + "}, bind: {" + fields + ", bind: *b}}"},
					{"value_alias", collection + ": {first: {" + fields + ", bind: {version: 1, symlinks: &s in-root-files}}, bind: {" + fields + ", bind: {version: 1, symlinks: *s}}}"},
					{"field_alias", collection + ": {first: {" + fields + ", bind: {version: 1, &s symlinks: in-root-files}}, bind: {" + fields + ", bind: {version: 1, *s: in-root-files}}}"},
					{"duplicate_decoded_name", collection + ": {bind: " + entry + ", !!binary YmluZA==: {" + fields + "}}"},
					{"duplicate_alias_name", collection + ": {&name bind: {" + fields + "}, *name: " + entry + "}"},
					{"duplicate_merge_name", collection + ": {bind: " + entry + ", <<: {bind: {" + fields + "}}}"},
					{"binding_key_tag", collection + ": {bind: {" + fields + ", !!binary YmluZA==: " + symlinkBindingFixture + "}}"},
				} {
					t.Run(tc.name, func(t *testing.T) {
						if _, err := parseBindingNames(t, source, other+tc.body+"\n"); err == nil || !strings.Contains(err.Error(), "bind") {
							t.Fatalf("inherited or hidden binding accepted: %v", err)
						}
					})
				}
			})
		}
	}
	t.Run("omission", func(t *testing.T) {
		for _, tc := range []struct{ binding, json string }{
			{`{version: 1, platform: [os]}`, `{"version":1,"platform":["os"]}`},
			{bindingFixture, `{"version":1,"env":[{"name":"BUILD_MODE","mode":"public-value","values":["dev","prod"],"allow_absent":false}],"platform":["arch","os"]}`},
			{symlinkBindingFixture, `{"version":1,"symlinks":"in-root-files"}`},
		} {
			cfg, err := Parse([]byte(bindingConfig(tc.binding)))
			if err != nil {
				t.Fatal(err)
			}
			b := cfg.Checks["c"].Bind
			data, err := json.Marshal(b.Canonical())
			if err != nil || string(data) != tc.json {
				t.Fatalf("canonical declaration = %s, %v; want %s", data, err, tc.json)
			}
			want := `{"bind":` + tc.json + `,"run":"true","workdir":"","timeout":"10m0s","inputs":["in.txt"],"exclude":null}`
			if cfg.Fingerprint("c") != want {
				t.Fatalf("definition bytes changed: %s", cfg.Fingerprint("c"))
			}
			before, err := json.Marshal(b)
			if err != nil {
				t.Fatal(err)
			}
			copy := b.Canonical()
			copy.Symlinks = "changed"
			if len(copy.Env) > 0 {
				copy.Env[0].Values[0] = "changed"
			}
			if len(copy.Platform) > 0 {
				copy.Platform[0] = "changed"
			}
			after, err := json.Marshal(b)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("canonicalization mutated caller declaration")
			}
		}
	})
	t.Run("direct_validation", func(t *testing.T) {
		for _, b := range []*Binding{{Version: 1, Symlinks: "all"}, {Version: 2, Symlinks: "in-root-files"}, {Version: 1, Symlinks: "in-root-files", Platform: []string{"cpu"}}} {
			if b.Validate() == nil {
				t.Fatal("invalid programmatic binding accepted")
			}
		}
	})
	t.Run("pack_has_no_binding_default", func(t *testing.T) {
		if _, err := parseBindingNames(t, "pack", "bind: "+symlinkBindingFixture+"\nchecks: {bind: {run: 'true', inputs: [in.txt]}}\n"); err == nil {
			t.Fatal("pack-level binding default accepted")
		}
	})
}
