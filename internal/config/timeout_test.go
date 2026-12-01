package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTimeoutFingerprint(t *testing.T) {
	parse := func(timeout string) *Config {
		t.Helper()
		text := strings.Replace(valid, "    timeout: 30s\n", "", 1)
		if timeout != "" {
			text += "    timeout: " + timeout + "\n"
		}
		c, err := Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"30s", "30000ms", true}, {"", "10m", true},
		{"30s", "31s", false}, {"1.5ms", "1500us", true}, {"1.5ms", "1.500001ms", false},
	} {
		a, b := parse(tc.a), parse(tc.b)
		if (a.Fingerprint("test") == b.Fingerprint("test")) != tc.same {
			t.Errorf("timeout fingerprints %q / %q: want equivalent=%t", tc.a, tc.b, tc.same)
		}
		a.Surfaces = map[string]Surface{"api": {Check: a.Checks["test"], ExtractorVersion: "v1"}}
		b.Surfaces = map[string]Surface{"api": {Check: b.Checks["test"], ExtractorVersion: "v1"}}
		if (a.SurfaceFingerprint("api") == b.SurfaceFingerprint("api")) != tc.same {
			t.Errorf("surface timeout fingerprints %q / %q: want equivalent=%t", tc.a, tc.b, tc.same)
		}
	}
	cfg := parse("")
	ch := cfg.Checks["test"]
	old, err := json.Marshal(struct {
		Run     string   `json:"run"`
		Workdir string   `json:"workdir"`
		Inputs  []string `json:"inputs"`
		Exclude []string `json:"exclude"`
	}{ch.Run, ch.Workdir, ch.Inputs, cfg.Exclude})
	if err != nil {
		t.Fatal(err)
	}
	// The prior canonical definition omitted timeout, including the default.
	if cfg.Fingerprint("test") == string(old) {
		t.Error("pre-timeout default fingerprint remains authoritative")
	}
	for _, duration := range []string{"1ns", "999us", "0s", "-1s"} {
		if _, err := Parse([]byte(strings.Replace(valid, "30s", duration, 1))); err == nil {
			t.Errorf("accepted timeout that cannot be represented by a positive timeout_ms: %s", duration)
		}
	}
	parse("1ms")
}
