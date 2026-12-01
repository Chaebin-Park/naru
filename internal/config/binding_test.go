package config

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const bindingFixture = `{version: 1, env: [{name: BUILD_MODE, mode: public-value, values: [dev, prod], allow_absent: false}], platform: [os, arch]}`

func bindingConfig(binding string) string {
	return "version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks:\n  c:\n    run: 'true'\n    inputs: [in.txt]\n    bind: " + binding + "\n"
}

func TestContextBindingConfig(t *testing.T) {
	t.Run("boundaries", TestContextBindingConfigBoundaries)
	t.Run("aliases", TestContextBindingConfigAliases)
	for _, b := range []string{bindingFixture, `{version: 1, platform: [os]}`, `{version: 1, env: [{name: MODE, mode: public-value, values: [""], allow_absent: true}]}`} {
		if _, err := Parse([]byte(bindingConfig(b))); err != nil {
			t.Fatalf("valid binding: %v", err)
		}
	}
	for _, b := range []string{"null", "~", "", "[]", "true", "{}", "{version: 1}", "{platform: [os]}", "{version: null, platform: [os]}", "{version: '1', platform: [os]}", "{version: 2, platform: [os]}", "{version: 1, env: null, platform: [os]}", "{version: 1, env: []}", "{version: 1, env: [null]}", "{version: 1, platform: []}", "{version: 1, platform: null}", "{version: 1, platform: [os, os]}", "{version: 1, platform: [cpu]}", "{version: 1, platform: [true]}", "{version: 1, platform: [os], extra: true}", "{version: 1, version: 1, platform: [os]}"} {
		t.Run(b, func(t *testing.T) {
			if _, err := Parse([]byte(bindingConfig(b))); err == nil {
				t.Fatal("accepted invalid bind")
			}
		})
	}
	for _, replacement := range []struct{ old, new string }{
		{"BUILD_MODE", "1MODE"}, {"BUILD_MODE", "nArU_TOKEN"}, {"BUILD_MODE", strings.Repeat("A", 129)}, {"public-value", "secret"}, {"public-value", "null"}, {"values: [dev, prod]", "values: []"}, {"values: [dev, prod]", "values: [null]"}, {"values: [dev, prod]", "values: [true]"}, {"values: [dev, prod]", "values: [dev, dev]"}, {"values: [dev, prod]", "values: ['" + strings.Repeat("x", 257) + "']"}, {"values: [dev, prod]", `values: ["a\nb"]`}, {"allow_absent: false", "allow_absent: null"}, {"allow_absent: false", "allow_absent: 'false'"}, {", allow_absent: false", ""}, {"name: BUILD_MODE, ", ""}, {"mode: public-value, ", ""}, {"values: [dev, prod], ", ""},
	} {
		t.Run(replacement.new, func(t *testing.T) {
			if _, err := Parse([]byte(bindingConfig(strings.Replace(bindingFixture, replacement.old, replacement.new, 1)))); err == nil {
				t.Fatal("accepted invalid declaration")
			}
		})
	}
	for _, replacement := range []struct{ old, new string }{
		{"version: 1", "version: !!float 1"}, {"env: [", "env: !custom ["},
		{"name: BUILD_MODE", "name: null"}, {"name: BUILD_MODE", "name: !!binary QlVJTERfTU9ERQ=="},
		{"name: BUILD_MODE", "name: BUILD_MODE, name: BUILD_MODE"}, {"mode: public-value", "mode: public-value, extra: false"},
		{"values: [dev, prod]", "values: null"}, {"values: [dev, prod]", "values: [!!binary ZGV2]"},
		{"platform: [os, arch]", "platform: [os, arch, os]"}, {"platform: [os, arch]", "platform: [!!binary b3M=]"},
	} {
		if _, err := Parse([]byte(bindingConfig(strings.Replace(bindingFixture, replacement.old, replacement.new, 1)))); err == nil {
			t.Fatalf("accepted wrong binding shape/tag: %s", replacement.new)
		}
	}
}

func TestContextBindingConfigBoundaries(t *testing.T) {
	t.Run("size", func(t *testing.T) {
		b := &Binding{Version: 1}
		for _, name := range []string{strings.Repeat("A", 128), strings.Repeat("B", 128)} {
			e := PublicEnv{Name: name, Mode: "public-value"}
			for i := 0; i < 32; i++ {
				e.Values = append(e.Values, fmt.Sprintf("%03d", i)+strings.Repeat("v", 249))
			}
			b.Env = append(b.Env, e)
		}
		if err := b.Validate(); err != nil {
			t.Fatal("16 KiB boundary: ", err)
		}
		b.Env[0].Values[0] += "x"
		if b.Validate() == nil {
			t.Fatal("accepted >16 KiB")
		}
	})
	t.Run("counts_and_utf8", func(t *testing.T) {
		b := &Binding{Version: 1}
		for i := 0; i < 32; i++ {
			b.Env = append(b.Env, PublicEnv{Name: fmt.Sprintf("E%d", i), Mode: "public-value", Values: []string{strings.Repeat("한", 85)}})
		}
		if err := b.Validate(); err != nil {
			t.Fatal(err)
		}
		b.Env = append(b.Env, PublicEnv{Name: "E32", Mode: "public-value", Values: []string{"ok"}})
		if b.Validate() == nil {
			t.Fatal("33 names accepted")
		}
		b.Env = b.Env[:1]
		b.Env[0].Values = []string{strings.Repeat("v", 256)}
		if err := b.Validate(); err != nil {
			t.Fatal("256-byte value boundary: ", err)
		}
		for _, value := range []string{strings.Repeat("한", 86), string([]byte{0xff}), "a\x00b", "a\u0085b"} {
			b.Env[0].Values = []string{value}
			if b.Validate() == nil {
				t.Fatal("invalid value accepted")
			}
		}
		b.Env[0].Values = nil
		for i := 0; i < 33; i++ {
			b.Env[0].Values = append(b.Env[0].Values, fmt.Sprint(i))
		}
		if b.Validate() == nil {
			t.Fatal("33 values accepted")
		}
	})
	t.Run("duplicate_names", func(t *testing.T) {
		for _, name := range []string{"BUILD_MODE", "build_mode"} {
			b := strings.Replace(bindingFixture, "}], platform", "}, {name: "+name+", mode: public-value, values: [dev], allow_absent: true}], platform", 1)
			if _, err := Parse([]byte(bindingConfig(b))); err == nil {
				t.Fatal("duplicate names accepted")
			}
		}
	})
}

func TestContextBindingConfigAliases(t *testing.T) {
	prefix := "version: 1\ndefault_mode: m\nmodes: {m: [c]}\n"
	entry := "{run: 'true', inputs: [in.txt], bind: " + bindingFixture + "}"
	for _, text := range []string{
		"<<: &root {version: 1, default_mode: m, modes: {m: [c]}, checks: {c: " + entry + "}}",
		prefix + "checks: &entries {c: " + entry + "}\nsurfaces: *entries",
		prefix + "checks: {a: &entry " + entry + ", c: *entry}",
		prefix + "checks: {a: {run: 'true', inputs: [in.txt], &key bind: " + bindingFixture + "}, c: {run: 'true', inputs: [in.txt], *key: null}}",
		prefix + "checks: {c: {<<: &entry " + entry + "}}",
		prefix + "checks: {a: {run: 'true', inputs: [in.txt], bind: &b " + bindingFixture + "}, c: {run: 'true', inputs: [in.txt], bind: *b}}",
		bindingConfig("{<<: &b {version: 1, platform: [os]}}"),
		bindingConfig("{version: 1, env: [{name: BUILD_MODE, mode: public-value, values: &v [dev], allow_absent: false}, {name: OTHER, mode: public-value, values: *v, allow_absent: false}]}"),
		prefix + "checks: {c: {<<: &b {run: 'true', inputs: [in.txt], bind: null}}}",
		"&root {<<: *root, version: 1, checks: {c: " + entry + "}}",
	} {
		if _, err := Parse([]byte(text)); err == nil || !strings.Contains(err.Error(), "bind") {
			t.Fatalf("binding alias was not rejected by preflight: %v\n%s", err, text)
		}
	}
	for _, text := range []string{
		prefix + "checks: {a: &entry {run: 'true', inputs: [in.txt]}, c: *entry}",
		"<<: &root {version: 1, default_mode: m, modes: {m: [c]}, checks: {c: {run: 'true', inputs: [in.txt]}}}",
		prefix + "checks: {c: {<<: &entry {run: 'true', inputs: [in.txt]}}}\nsurfaces: {api: {<<: *entry, extractor_version: v1}}",
		"version: 1\ndefault_mode: bind\nmodes: {bind: [bind]}\nchecks: {bind: &entry {run: 'true', inputs: [in.txt]}, c: *entry}\nsurfaces: {bind: {<<: *entry, extractor_version: v1}}\nmode_surfaces: {bind: [bind]}\nmode_policy: {bind: true}",
		"<<: &root {version: 1, default_mode: bind, modes: {bind: [bind]}, checks: {bind: {run: 'true', inputs: [in.txt]}}}",
		"version: 1\ndefault_mode: m\nmodes: {m: [c]}\nchecks: &entries {c: {run: 'true', inputs: [in.txt]}}\nsurfaces: {bind: {run: 'true', inputs: [in.txt], extractor_version: v1}}",
	} {
		if _, err := Parse([]byte(text)); err != nil {
			t.Fatalf("unbound alias changed: %v", err)
		}
	}
	text := bindingConfig(bindingFixture) + "surfaces: {api: {run: 'true', inputs: [in.txt], extractor_version: v1, bind: " + bindingFixture + "}}\n"
	c, err := Parse([]byte(text))
	if err != nil || c.Surfaces["api"].ExtractorVersion != "v1" {
		t.Fatalf("embedded surface decode: %+v %v", c, err)
	}
	for _, bad := range []string{strings.Replace(text, "extractor_version: v1", "extractor_version: v1, typo: x", 1), text + "---\n{}", strings.Replace(text, "bind: "+bindingFixture, "bind: !!str null", 1), strings.Replace(text, "bind: ", "!custom bind: ", 1)} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Fatal("strict original decoding lost")
		}
	}
}

func TestContextBindingDefinitionPurity(t *testing.T) {
	c, err := Parse([]byte(bindingConfig(bindingFixture)))
	if err != nil {
		t.Fatal(err)
	}
	ch := c.Checks["c"]
	ch.Bind.Env = append(ch.Bind.Env, PublicEnv{Name: "AAA", Mode: "public-value", Values: []string{"z", "", "a"}, AllowAbsent: true})
	c.Checks["c"] = ch
	original := *ch.Bind
	original.Env = append([]PublicEnv(nil), ch.Bind.Env...)
	original.Env[1].Values = append([]string(nil), ch.Bind.Env[1].Values...)
	original.Platform = append([]string(nil), ch.Bind.Platform...)
	first := c.Fingerprint("c")
	c.Surfaces = map[string]Surface{"api": {Check: ch, ExtractorVersion: "v1"}}
	surface := c.SurfaceFingerprint("api")
	t.Setenv("BUILD_MODE", "unrelated-rejected-canary")
	if c.Fingerprint("c") != first || c.SurfaceFingerprint("api") != surface || !reflect.DeepEqual(original, *ch.Bind) {
		t.Fatal("ambient or caller mutation in pure definition")
	}
	ch.Bind = ch.Bind.Canonical()
	c.Checks["c"] = ch
	if c.Fingerprint("c") != first {
		t.Fatal("canonical order differs")
	}
	ch.Bind.Env[1].Values = append(ch.Bind.Env[1].Values, "new")
	c.Checks["c"] = ch
	if c.Fingerprint("c") == first {
		t.Fatal("declaration omitted from definition")
	}
	t.Run("pack_raw_bytes", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".naru"), 0700); err != nil {
			t.Fatal(err)
		}
		write := func(rel, data string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(root, rel), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.MkdirAll(filepath.Join(root, "packs/demo"), 0700); err != nil {
			t.Fatal(err)
		}
		write(".naru/config.yaml", "version: 1\ndefault_mode: m\nmodes: {m: [demo.c]}\npacks: [packs/demo/pack.yaml]\n")
		pack := "schema: 1\nid: demo\nversion: v1\nchecks: {c: {run: 'true', inputs: [in.txt], bind: " + bindingFixture + "}}\nsurfaces: {api: {run: 'true', inputs: [in.txt], extractor_version: v1, bind: " + bindingFixture + "}}\n"
		write("packs/demo/pack.yaml", pack)
		cfg, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		first := cfg.Fingerprint("demo.c")
		write("packs/demo/pack.yaml", strings.ReplaceAll(pack, "[dev, prod]", "[prod, dev]"))
		cfg, err = Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Fingerprint("demo.c") == first {
			t.Fatal("raw pack hash was canonicalized")
		}
		write("packs/demo/pack.yaml", "schema: 1\nid: demo\nversion: v1\nsupported_tools: {bind: v1}\nchecks: {c: &entry {run: 'true', inputs: [in.txt]}, bind: *entry}\nsurfaces: {bind: {<<: *entry, extractor_version: v1}}\n")
		if _, err := Load(root); err != nil {
			t.Fatal("unbound pack names/aliases changed: ", err)
		}
		write("packs/demo/pack.yaml", strings.ReplaceAll(pack, "bind: "+bindingFixture, "bind: null"))
		if _, err := Load(root); err == nil {
			t.Fatal("pack bypassed preflight")
		}
	})
}
