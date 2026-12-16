//go:build darwin || linux

package main

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

const rev = "0123456789abcdef0123456789abcdef01234567"
const native = runtime.GOOS + "/" + runtime.GOARCH

func arguments(file, target string) []string {
	return []string{"--binary", file, "--target", target, "--revision", rev, "--version", "v1.2.3", "--go-version", runtime.Version()}
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- Test fixture paths only.
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func inspect(t *testing.T, file, target string) (inventory, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if err := run(arguments(file, target), &buf); err != nil {
		t.Fatal(err)
	}
	var inv inventory
	if err := json.Unmarshal(buf.Bytes(), &inv); err != nil {
		t.Fatal(err)
	}
	if inv.Binary.SHA256 != fmt.Sprintf("%x", sha256.Sum256(read(t, file))) {
		t.Fatal("wrong binary hash")
	}
	return inv, buf.Bytes()
}
func reject(t *testing.T, args []string) {
	t.Helper()
	var buf bytes.Buffer
	err := run(args, &buf)
	if err == nil || buf.Len() != 0 || strings.Contains(err.Error(), "sentinel") {
		t.Fatalf("unexpected result %v %d bytes", err, buf.Len())
	}
}
func fixture(t *testing.T, target string) string {
	return filepath.Join(fixtures(t), strings.ReplaceAll(target, "/", "-"))
}

var targets = []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64"}

func TestReleaseInventoryBinaries(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "executed")
	t.Setenv("TEST_EXEC_MARK", marker)
	for _, target := range targets {
		inv, data := inspect(t, fixture(t, target), target)
		if inv.Schema != 1 || inv.Kind != "go-component-inventory" || inv.Source.Revision != rev || inv.Source.Version != "v1.2.3" || inv.GoVersion != runtime.Version() || inv.Target.OS+"/"+inv.Target.Arch != target || inv.MainPackage != modulePath+"/cmd/naru" || inv.Main.identity != (identity{modulePath, "(devel)", ""}) || inv.Main.Replace != nil || len(inv.Dependencies) != 2 || bytes.Count(data, []byte("\n")) != 1 || data[len(data)-1] != '\n' {
			t.Fatalf("bad inventory %s", data)
		}
		for i, name := range []string{"dep", "second"} {
			d := inv.Dependencies[i]
			if d.Path != "example.org/"+name || d.Version != "v1.0.0" || d.Replace != nil || d.Sum != string(read(t, fixture(t, name+"v1.0.0"))) {
				t.Fatal(d)
			}
		}
		settings := map[string]string{}
		for i, s := range inv.Settings {
			if i > 0 && inv.Settings[i-1].Key >= s.Key {
				t.Fatal("settings order")
			}
			settings[s.Key] = s.Value
		}
		if settings["GOOS"]+"/"+settings["GOARCH"] != target || settings["CGO_ENABLED"] != "0" || settings["-trimpath"] != "true" {
			t.Fatal(settings)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("inspected binary executed")
	}
}
func TestReleaseInventoryDeterminismAndDigest(t *testing.T) {
	file := fixture(t, native)
	_, first := inspect(t, file, native)
	path := filepath.Join(t.TempDir(), "moved bin")
	for _, extra := range []string{"", "extra"} {
		if err := os.WriteFile(path, append(read(t, file), extra...), 0600); err != nil {
			t.Fatal(err)
		}
		_, next := inspect(t, path, native)
		if bytes.Equal(first, next) != (extra == "") {
			t.Fatal("digest or location mismatch")
		}
	}
}
func TestReleaseInventoryReplacements(t *testing.T) {
	for _, name := range []string{"fork", "same"} {
		inv, _ := inspect(t, fixture(t, name), native)
		d := inv.Dependencies[0]
		if name == "same" {
			name = "dep"
		}
		expected := identity{"example.org/" + name, "v1.1.0", string(read(t, fixture(t, name+"v1.1.0")))}
		if d.identity != (identity{"example.org/dep", "v1.0.0", ""}) || d.Replace == nil || *d.Replace != expected {
			t.Fatal(d)
		}
	}
	reject(t, arguments(fixture(t, "local"), native))
}
func TestReleaseInventoryValidation(t *testing.T) {
	file := fixture(t, "private")
	_, data := inspect(t, file, native)
	if !bytes.Contains(read(t, file), []byte("/private/sentinel")) || bytes.Contains(data, []byte("sentinel")) {
		t.Fatal("compiler flag privacy")
	}
	for i, values := range map[int][]string{0: {"--target", "--unknown"}, 3: {"unsupported", "windows/amd64"}, 5: {rev + "a", strings.ToUpper(rev)}, 7: {"v01.2.3", "candidate-0123456789a", "candidate-0123456789abf", "v1.0.0-rc1"}, 9: {"go1.22.3", "go1.99.0", "bad"}} {
		for _, v := range values {
			args := arguments(file, native)
			args[i] = v
			reject(t, args)
		}
	}
	for _, n := range []int{12, 40} {
		args := arguments(file, native)
		args[7] = "candidate-" + rev[:n]
		var buf bytes.Buffer
		if err := run(args, &buf); err != nil {
			t.Fatal(err)
		}
	}
	reject(t, arguments(file, native)[:9])
	reject(t, append(arguments(file, native), "extra"))
	for _, target := range targets {
		b := read(t, fixture(t, target))
		offsets := []int{0, 4, 12}
		if strings.HasPrefix(target, "linux") {
			offsets = []int{0, 4, 5, 16, 18}
		}
		if target == "windows/amd64" {
			pe := int(binary.LittleEndian.Uint32(b[60:]))
			offsets = []int{0, pe, pe + 4, pe + 20, pe + 22, pe + 23, pe + 24}
		}
		for _, off := range offsets {
			copyB := bytes.Clone(b)
			mask := byte(2)
			if target == "windows/amd64" && off == offsets[4]+1 {
				mask = 32
			}
			copyB[off] ^= mask
			if header(copyB, target) {
				t.Fatalf("accepted %s at %d", target, off)
			}
		}
		if header(b[:60], target) || header(append([]byte{0xca, 0xfe, 0xba, 0xbe}, b...), target) {
			t.Fatal("bad container accepted")
		}
	}
	sum := string(read(t, fixture(t, "depv1.0.0")))
	for _, s := range []string{sum + " ", sum[:len(sum)-1], "h1:AAAA", "h1:" + strings.Repeat("A", 42) + "B="} {
		if validSum(s) {
			t.Fatal(s)
		}
	}
	for _, path := range []string{"", "../x", "/abs", "C:x", "a//b", "a/./b", "file:x", "a b", "a\\b"} {
		if validID(&debug.Module{Path: path, Version: "v1.2.3"}) {
			t.Fatal(path)
		}
	}
	for _, v := range []string{"v1.0.0-rc.1", "v0.0.0-20240101000000-abcdef123456", "v2.3.4+incompatible"} {
		if !moduleRE.MatchString(v) {
			t.Fatal(v)
		}
	}
	checkMetadata(t, file)
}
func checkMetadata(t *testing.T, file string) {
	info, err := buildinfo.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var inv inventory
	inv.Target.OS, inv.Target.Arch = runtime.GOOS, runtime.GOARCH
	for _, extra := range [][]debug.BuildSetting{{{Key: "vcs.git", Value: "x"}}, {{Key: "-ignored"}, {Key: "-ignored"}}, {{Key: "GOOS"}}, {{Key: "bad\n"}}, {{Key: "private", Value: "\xff"}}} {
		if inv.settings(append(info.Settings, extra...)) {
			t.Fatal(extra)
		}
	}
	for i, s := range info.Settings {
		switch s.Key {
		case "GOOS", "GOARCH", "-compiler", "-buildmode", "-trimpath", "CGO_ENABLED", "GOARM64", "GOAMD64":
			if inv.settings(append(append([]debug.BuildSetting{}, info.Settings[:i]...), info.Settings[i+1:]...)) {
				t.Fatal(s)
			}
		}
	}
	dep := info.Deps[0]
	for _, deps := range [][]*debug.Module{{nil}, {dep, dep}, {{Path: dep.Path, Version: dep.Version, Replace: &debug.Module{Path: dep.Path, Version: dep.Version, Sum: dep.Sum, Replace: dep}}}, {{Path: dep.Path, Version: dep.Version, Replace: &debug.Module{Path: "local"}}}} {
		info.Deps = deps
		if inv.modules(info) {
			t.Fatal("invalid dependency accepted")
		}
	}
}
