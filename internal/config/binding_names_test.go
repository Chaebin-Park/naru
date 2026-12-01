package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestContextBindingConfigKeyIdentity(t *testing.T) {
	for _, form := range []struct {
		name   string
		encode func(string) string
	}{
		{"binary", func(s string) string { return "!!binary " + base64.StdEncoding.EncodeToString([]byte(s)) }},
		{"merge_tag", func(s string) string { return "!!merge " + s }},
	} {
		for _, source := range []string{"config", "pack"} {
			for _, collection := range []string{"checks", "surfaces"} {
				fields := "run: 'true', inputs: [in.txt]"
				other := "surfaces: {bind: {" + fields + ", extractor_version: v1}}\n"
				if collection == "surfaces" {
					other = "checks: {bind: {" + fields + "}}\n"
					fields += ", extractor_version: v1"
				}
				encoded, bindingKey := form.encode(collection), form.encode("bind")
				entry := "{" + fields + ", bind: " + bindingFixture + "}"
				for _, tc := range []struct {
					name, body   string
					valid, bound bool
				}{
					{"unbound_collection", encoded + ": {bind: {" + fields + "}}", true, false},
					{"unbound_identifier", collection + ": {" + bindingKey + ": {" + fields + "}}", true, false},
					{"valid_collection", encoded + ": {bind: " + entry + "}", true, true},
					{"binding_null", collection + ": {bind: {" + fields + ", " + bindingKey + ": null}}", false, false},
					{"binding_tag", collection + ": {bind: {" + fields + ", " + bindingKey + ": " + bindingFixture + "}}", false, false},
					{"collection_null", encoded + ": {bind: {" + fields + ", bind: null}}", false, false},
					{"collection_missing_boolean", encoded + ": {bind: {" + fields + ", bind: " + strings.Replace(bindingFixture, ", allow_absent: false", "", 1) + "}}", false, false},
					{"root_merge", "<<: {" + encoded + ": {bind: " + entry + "}}", false, false},
					{"collection_merge", encoded + ": {<<: {bind: " + entry + "}}", false, false},
					{"entry_alias", encoded + ": {first: &entry " + entry + ", bind: *entry}", false, false},
					{"entry_merge", encoded + ": {bind: {<<: " + entry + "}}", false, false},
					{"aliased_binding_null", collection + ": {first: {" + strings.Replace(fields, "in.txt", "&field "+bindingKey, 1) + "}, bind: {" + fields + ", *field: null}}", false, false},
					{"unbound_aliased_collection", "*collectionkey: {bind: {" + fields + "}}", true, false},
					{"bound_aliased_collection", "*collectionkey: {bind: " + entry + "}", false, false},
					{"null_aliased_collection", "*collectionkey: {bind: {" + fields + ", bind: null}}", false, false},
				} {
					t.Run(source+"/"+collection+"/"+form.name+"/"+tc.name, func(t *testing.T) {
						prefix := other
						if strings.Contains(tc.name, "aliased_collection") {
							prefix = strings.Replace(prefix, "in.txt", "&collectionkey "+encoded, 1)
						}
						cfg, err := parseBindingNames(t, source, prefix+tc.body+"\n")
						if !tc.valid {
							if err == nil || !strings.Contains(err.Error(), "bind") {
								t.Fatalf("encoded key bypassed preflight: %v", err)
							}
							return
						}
						if err != nil {
							t.Fatalf("ordinary decoded key changed: %v", err)
						}
						name := "bind"
						if source == "pack" {
							name = "demo.bind"
						}
						b := cfg.Checks[name].Bind
						if collection == "surfaces" {
							b = cfg.Surfaces[name].Bind
						}
						if (b != nil) != tc.bound {
							t.Fatal("decoded binding identity changed")
						}
					})
				}
			}
		}
	}
}

func TestContextBindingConfigDuplicateNames(t *testing.T) {
	for _, source := range []string{"config", "pack"} {
		for _, collection := range []string{"checks", "surfaces"} {
			fields := "run: 'true', inputs: [in.txt]"
			other := "surfaces: {bind: {" + fields + ", extractor_version: v1}}\n"
			if collection == "surfaces" {
				other = "checks: {bind: {" + fields + "}}\n"
				fields += ", extractor_version: v1"
			}
			for _, key := range []struct{ name, text string }{{"binary", "!!binary YmluZA=="}, {"alias", "*name"}} {
				for _, bound := range []string{"unbound", "first", "last", "other_collection"} {
					t.Run(source+"/"+collection+"/"+key.name+"/"+bound, func(t *testing.T) {
						first, last, prefix := fields, fields, other
						switch bound {
						case "first":
							first += ", bind: " + bindingFixture
						case "last":
							last += ", bind: " + bindingFixture
						case "other_collection":
							prefix = strings.Replace(prefix, "}}", ", bind: "+bindingFixture+"}}", 1)
						}
						body := collection + ": {&name bind: {" + first + "}, " + key.text + ": {" + last + "}}\n"
						_, err := parseBindingNames(t, source, prefix+body)
						if bound == "unbound" {
							if err != nil {
								t.Fatalf("legacy unbound decoding changed: %v", err)
							}
						} else if err == nil || !strings.Contains(err.Error(), "bind") {
							t.Fatalf("duplicate decoded names can hide binding: %v", err)
						}
					})
				}
			}
		}
	}
}

func TestContextBindingConfigMergeNames(t *testing.T) {
	for _, source := range []string{"config", "pack"} {
		for _, collection := range []string{"checks", "surfaces"} {
			fields := "run: 'true', inputs: [in.txt]"
			other := "surfaces: {bind: {" + fields + ", extractor_version: v1}}\n"
			if collection == "surfaces" {
				other = "checks: {bind: {" + fields + "}}\n"
				fields += ", extractor_version: v1"
			}
			for _, name := range []string{"1", "true"} {
				for _, form := range []string{"merge_first", "merge_last", "merge_sequence", "disjoint_merge"} {
					for _, bound := range []bool{false, true} {
						label := "unbound"
						if bound {
							label = "bound"
						}
						t.Run(source+"/"+collection+"/"+name+"/"+form+"/"+label, func(t *testing.T) {
							direct := fields
							if bound {
								direct += ", bind: " + bindingFixture
							}
							mergedName := name
							if form == "disjoint_merge" {
								mergedName = "other"
							}
							merge := "{\"" + mergedName + "\": {" + strings.Replace(fields, "'true'", "'printf merged'", 1) + "}}"
							entries := "bind: {" + fields + "}, " + name + ": {" + direct + "}"
							body := collection + ": {" + entries + ", <<: " + merge + "}\n"
							switch form {
							case "merge_first":
								body = collection + ": {<<: " + merge + ", " + entries + "}\n"
							case "merge_sequence":
								body = collection + ": {" + entries + ", <<: [" + merge + "]}\n"
							}
							cfg, err := parseBindingNames(t, source, other+body)
							if bound && form != "disjoint_merge" {
								if err == nil || !strings.Contains(err.Error(), "bind") {
									t.Fatalf("merged decoded name can hide binding: %v", err)
								}
								return
							}
							if err != nil {
								t.Fatalf("unambiguous or unbound merge changed: %v", err)
							}
							id := name
							if source == "pack" {
								id = "demo." + id
							}
							got := cfg.Checks[id]
							if collection == "surfaces" {
								got = cfg.Surfaces[id].Check
							}
							if (got.Bind != nil) != bound {
								t.Fatal("binding changed across a disjoint merge")
							}
							if !bound && form != "disjoint_merge" && got.Run != "printf merged" {
								t.Fatalf("unbound decoder precedence changed: %q", got.Run)
							}
						})
					}
				}
			}
		}
	}
}

func TestContextBindingConfigNames(t *testing.T) {
	const base = "version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks: {c: {run: 'true', inputs: [in.txt]}}\nsurfaces: {api: {run: 'true', inputs: [in.txt], extractor_version: v1}}\n"
	for _, tc := range []struct {
		name, text, check, mode, surface string
	}{
		{"check", strings.ReplaceAll(strings.ReplaceAll(base, "[c]", "[bind]"), "{c:", "{bind:"), "bind", "m", "api"},
		{"mode", strings.ReplaceAll(strings.ReplaceAll(base, "default_mode: m", "default_mode: bind"), "{m:", "{bind:"), "c", "bind", "api"},
		{"surface", strings.ReplaceAll(base, "{api:", "{bind:"), "c", "m", "bind"},
		{"mode_selections", strings.ReplaceAll(strings.ReplaceAll(base, "default_mode: m", "default_mode: bind"), "{m:", "{bind:") + "mode_surfaces: {bind: [api]}\nmode_policy: {bind: true}\n", "c", "bind", "api"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tc.text))
			if err != nil {
				t.Fatalf("unbound identifier named bind: %v", err)
			}
			if cfg.Checks[tc.check].Run != "true" || cfg.Checks[tc.check].Bind != nil || cfg.DefaultMode != tc.mode || cfg.Modes[tc.mode][0] != tc.check || cfg.Surfaces[tc.surface].ExtractorVersion != "v1" || cfg.Surfaces[tc.surface].Bind != nil {
				t.Fatalf("unbound names changed: %+v", cfg)
			}
			if tc.name == "mode_selections" && (len(cfg.ModeSurfaces["bind"]) != 1 || cfg.ModeSurfaces["bind"][0] != "api" || !cfg.ModePolicy["bind"]) {
				t.Fatalf("mode selections changed: %+v", cfg)
			}
		})
	}
}

// Configs and pack manifests share the checks/surfaces schema positions.
func parseBindingNames(t *testing.T, source, body string) (*Config, error) {
	t.Helper()
	if source == "config" {
		return Parse([]byte("version: 1\ndefault_mode: m\nmodes: {m: [bind]}\n" + body))
	}
	root := t.TempDir()
	packFile(t, root, ".naru/config.yaml", "version: 1\ndefault_mode: m\nmodes: {m: [demo.bind]}\npacks: [packs/demo/pack.yaml]\n")
	packFile(t, root, "packs/demo/pack.yaml", "schema: 1\nid: demo\nversion: v1\n"+body)
	return Load(root)
}

func TestContextBindingConfigNameInheritance(t *testing.T) {
	const check = "{run: 'true', inputs: [in.txt]}"
	const surface = "{run: 'true', inputs: [in.txt], extractor_version: v1}"
	for _, source := range []string{"config", "pack"} {
		t.Run(source, func(t *testing.T) {
			for _, tc := range []struct{ name, body string }{
				{"direct", "checks: {bind: " + check + "}\nsurfaces: {bind: " + surface + "}\n"},
				{"root_merge", "<<: {checks: {bind: " + check + "}, surfaces: {bind: " + surface + "}}\n"},
				{"root_merge_sequence", "<<: [{checks: {bind: " + check + "}}, {surfaces: {bind: " + surface + "}}]\n"},
				{"collection_alias", "<<: {checks: &checks {bind: " + check + "}, surfaces: &surfaces {bind: " + surface + "}}\nchecks: *checks\nsurfaces: *surfaces\n"},
				{"collection_merge", "checks: {<<: {bind: " + check + "}}\nsurfaces: {<<: {bind: " + surface + "}}\n"},
				{"collection_merge_sequence", "checks: {<<: [{first: " + check + "}, {bind: " + check + "}]}\nsurfaces: {<<: [{first: " + surface + "}, {bind: " + surface + "}]}\n"},
				{"entry_alias", "checks: {first: &check " + check + ", bind: *check}\nsurfaces: {first: &surface " + surface + ", bind: *surface}\n"},
				{"entry_merge", "checks: {bind: {<<: &check " + check + "}}\nsurfaces: {bind: {<<: *check, extractor_version: v1}}\n"},
				{"entry_merge_sequence", "checks: {bind: {<<: [{run: 'true'}, {inputs: [in.txt]}]}}\nsurfaces: {bind: {<<: [{run: 'true'}, {inputs: [in.txt]}], extractor_version: v1}}\n"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					cfg, err := parseBindingNames(t, source, tc.body)
					if err != nil {
						t.Fatalf("unbound inheritance changed: %v", err)
					}
					name := "bind"
					if source == "pack" {
						name = "demo.bind"
					}
					ch, s := cfg.Checks[name], cfg.Surfaces[name]
					if ch.Run != "true" || len(ch.Inputs) != 1 || ch.Inputs[0] != "in.txt" || ch.Bind != nil || s.Run != "true" || len(s.Inputs) != 1 || s.Inputs[0] != "in.txt" || s.ExtractorVersion != "v1" || s.Bind != nil {
						t.Fatalf("inherited entries changed: check=%+v surface=%+v", ch, s)
					}
				})
			}
		})
	}
}

func TestContextBindingPackToolNames(t *testing.T) {
	for _, tc := range []struct{ name, tools string }{
		{"direct", "{bind: '1.x'}"},
		{"alias", "{git: &version '1.x', bind: *version}"},
		{"merge", "{<<: {bind: '1.x'}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := packProject(t)
			packFile(t, root, "packs/demo/pack.yaml", strings.Replace(testPack, "{git: '2.x (fixture only)'}", tc.tools, 1))
			cfg, err := Load(root)
			if err != nil {
				t.Fatalf("supported tool named bind: %v", err)
			}
			if cfg.Checks["demo.test"].Bind != nil || cfg.Surfaces["demo.routes"].Bind != nil {
				t.Fatal("tool name became binding data")
			}
		})
	}
}

func TestContextBindingConfigAncestorBindings(t *testing.T) {
	for _, source := range []string{"config", "pack"} {
		for _, collection := range []string{"checks", "surfaces"} {
			for _, binding := range []struct{ name, value string }{{"null", "null"}, {"valid", bindingFixture}} {
				t.Run(source+"/"+collection+"/"+binding.name, func(t *testing.T) {
					fields := "run: 'true', inputs: [in.txt]"
					other := "surfaces: {bind: {" + fields + ", extractor_version: v1}}\n"
					if collection == "surfaces" {
						other = "checks: {bind: {" + fields + "}}\n"
						fields += ", extractor_version: v1"
					}
					entry := "{" + fields + ", bind: " + binding.value + "}"
					entries := "{bind: " + entry + "}"
					for _, tc := range []struct{ name, body string }{
						{"direct", collection + ": " + entries + "\n"},
						{"root_merge", "<<: {" + collection + ": " + entries + "}\n"},
						{"root_merge_sequence", "<<: [{" + collection + ": " + entries + "}]\n"},
						{"collection_merge", collection + ": {<<: " + entries + "}\n"},
						{"collection_merge_sequence", collection + ": {<<: [" + entries + "]}\n"},
						{"entry_alias_after_direct", collection + ": {first: &entry " + entry + ", bind: *entry}\n"},
						{"entry_merge", collection + ": {bind: {<<: " + entry + "}}\n"},
						{"entry_merge_sequence", collection + ": {bind: {<<: [" + entry + "]}}\n"},
						{"collection_alias_after_direct", collection + ": &entries " + entries + "\n<<: {" + collection + ": *entries}\n"},
						{"entry_cycle", collection + ": {bind: &entry {<<: *entry, " + fields + ", bind: " + binding.value + "}}\n"},
					} {
						t.Run(tc.name, func(t *testing.T) {
							cfg, err := parseBindingNames(t, source, other+tc.body)
							if tc.name == "direct" && binding.name == "valid" {
								if err != nil {
									t.Fatalf("valid binding on entry named bind: %v", err)
								}
								name := "bind"
								if source == "pack" {
									name = "demo.bind"
								}
								b := cfg.Checks[name].Bind
								if collection == "surfaces" {
									b = cfg.Surfaces[name].Bind
								}
								if b == nil || b.Version != 1 || len(b.Env) != 1 || len(b.Platform) != 2 {
									t.Fatalf("binding was not decoded: %+v", b)
								}
								return
							}
							if err == nil || !strings.Contains(err.Error(), "bind") {
								t.Fatalf("binding did not fail preflight: %v", err)
							}
						})
					}
				})
			}
		}
	}
}

func TestContextBindingConfigRootCycles(t *testing.T) {
	for _, binding := range []string{"", ", bind: null", ", bind: " + bindingFixture} {
		text := "&root\n<<: *root\nversion: 1\ndefault_mode: m\nmodes: {m: [bind]}\nchecks: {bind: {run: 'true', inputs: [in.txt]" + binding + "}}\n"
		_, err := Parse([]byte(text))
		if err == nil {
			t.Fatal("accepted cyclic root")
		}
		if binding == "" {
			if !strings.Contains(err.Error(), "anchor 'root' value contains itself") {
				t.Fatalf("unbound cycle did not reach ordinary decoding: %v", err)
			}
		} else if !strings.Contains(err.Error(), "bind") {
			t.Fatalf("inherited binding escaped preflight: %v", err)
		}
	}
}

func TestContextBindingConfigAliasKeys(t *testing.T) {
	const prefix = "version: 1\ndefault_mode: m\nmodes: {m: [c]}\n"
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"unbound_collection_key", "exclude: [&field checks]\n*field: {c: {run: 'true', inputs: [in.txt]}}", true},
		{"bound_collection_key", "exclude: [&field checks]\n*field: {c: {run: 'true', inputs: [in.txt], bind: " + bindingFixture + "}}", false},
		{"null_collection_key", "exclude: [&field checks]\n*field: {c: {run: 'true', inputs: [in.txt], bind: null}}", false},
		{"unbound_entry_key", "exclude: [&name c]\nchecks: {*name: {run: 'true', inputs: [in.txt]}}", true},
		{"bound_entry_key", "exclude: [&name c]\nchecks: {*name: {run: 'true', inputs: [in.txt], bind: " + bindingFixture + "}}", false},
		{"unbound_field_key", "checks: {c: {inputs: [&field run], *field: 'true'}}", true},
		{"binding_key", "checks: {c: {run: 'true', inputs: [&field bind], *field: " + bindingFixture + "}}", false},
		{"null_binding_key", "checks: {c: {run: 'true', inputs: [&field bind], *field: null}}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(prefix + tc.body))
			if tc.valid {
				if err != nil {
					t.Fatalf("unbound key alias changed: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "bind") {
				t.Fatalf("binding key alias escaped preflight: %v", err)
			}
		})
	}
}
