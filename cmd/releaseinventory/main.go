// Command releaseinventory describes the Go modules in a release binary without running it.
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"go/version"
	"io"
	"os"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const modulePath = "github.com/Chaebin-Park/naru"

type identity struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Sum     string `json:"sum"`
}
type component struct {
	identity
	Replace *identity `json:"replace"`
}
type setting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}
type inventory struct {
	Schema int    `json:"schema"`
	Kind   string `json:"kind"`
	Binary struct {
		Filename string `json:"filename"`
		SHA256   string `json:"sha256"`
	} `json:"binary"`
	Source struct {
		Version  string `json:"version"`
		Revision string `json:"revision"`
	} `json:"source"`
	Target struct {
		OS   string `json:"goos"`
		Arch string `json:"goarch"`
	} `json:"target"`
	GoVersion    string      `json:"go_version"`
	MainPackage  string      `json:"main_package"`
	Main         component   `json:"main"`
	Dependencies []component `json:"dependencies"`
	Settings     []setting   `json:"settings"`
}

func header(data []byte, target string) bool {
	r := bytes.NewReader(data)
	switch target {
	case "darwin/amd64", "darwin/arm64":
		f, err := macho.NewFile(r)
		cpu := macho.CpuAmd64
		if target == "darwin/arm64" {
			cpu = macho.CpuArm64
		}
		return err == nil && f.Magic == macho.Magic64 && f.ByteOrder == binary.LittleEndian && f.Cpu == cpu && f.Type == macho.TypeExec
	case "linux/amd64", "linux/arm64":
		f, err := elf.NewFile(r)
		machine := elf.EM_X86_64
		if target == "linux/arm64" {
			machine = elf.EM_AARCH64
		}
		return err == nil && f.Class == elf.ELFCLASS64 && f.ByteOrder == binary.LittleEndian && f.Machine == machine && f.Type == elf.ET_EXEC
	case "windows/amd64":
		if !bytes.HasPrefix(data, []byte("MZ")) {
			return false
		}
		f, err := pe.NewFile(r)
		if err != nil {
			return false
		}
		h, ok := f.OptionalHeader.(*pe.OptionalHeader64)
		return ok && h.Magic == 0x20b && f.Machine == pe.IMAGE_FILE_MACHINE_AMD64 && f.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE != 0 && f.Characteristics&pe.IMAGE_FILE_DLL == 0
	}
	return false
}

const core = `v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)`
const identifier = `(0|[1-9][0-9]*|[0-9A-Za-z-]*[a-zA-Z-][0-9A-Za-z-]*)`

var (
	revisionRE = regexp.MustCompile("^[a-f0-9]{40}$")
	releaseRE  = regexp.MustCompile("^" + core + "$")
	moduleRE   = regexp.MustCompile("^" + core + "(-" + identifier + "(\\." + identifier + ")*)?(\\+incompatible)?$")
	segmentRE  = regexp.MustCompile(`^[A-Za-z0-9_~-][A-Za-z0-9._~-]*$`)
)

func validID(m *debug.Module) bool {
	if m == nil || !moduleRE.MatchString(m.Version) {
		return false
	}
	for _, part := range strings.Split(m.Path, "/") {
		if !segmentRE.MatchString(part) || strings.HasSuffix(part, ".") {
			return false
		}
	}
	return true
}
func validSum(s string) bool {
	b, err := base64.StdEncoding.Strict().DecodeString(strings.TrimPrefix(s, "h1:"))
	return err == nil && len(b) == sha256.Size && "h1:"+base64.StdEncoding.EncodeToString(b) == s
}
func clean(s string) bool { return utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0 }

func (inv *inventory) modules(info *debug.BuildInfo) bool {
	if info.Path != modulePath+"/cmd/naru" || info.Main != (debug.Module{Path: modulePath, Version: "(devel)"}) {
		return false
	}
	inv.MainPackage = info.Path
	inv.Main = component{identity: identity{info.Main.Path, info.Main.Version, ""}}
	inv.Dependencies = make([]component, 0, len(info.Deps))
	seen := map[string]bool{modulePath: true}
	for _, m := range info.Deps {
		if !validID(m) || seen[m.Path] {
			return false
		}
		seen[m.Path] = true
		c := component{identity: identity{m.Path, m.Version, m.Sum}}
		if rep := m.Replace; rep != nil {
			if m.Sum != "" || !validID(rep) || rep.Replace != nil || !validSum(rep.Sum) {
				return false
			}
			c.Replace = &identity{rep.Path, rep.Version, rep.Sum}
		} else if !validSum(m.Sum) {
			return false
		}
		inv.Dependencies = append(inv.Dependencies, c)
	}
	sort.Slice(inv.Dependencies, func(i, j int) bool { return inv.Dependencies[i].Path < inv.Dependencies[j].Path })
	return true
}

func (inv *inventory) settings(values []debug.BuildSetting) bool {
	required := map[string]string{"GOOS": inv.Target.OS, "GOARCH": inv.Target.Arch, "CGO_ENABLED": "0", "-compiler": "gc", "-buildmode": "exe", "-trimpath": "true"}
	arch := "GO" + strings.ToUpper(inv.Target.Arch)
	seen := map[string]bool{}
	for _, s := range values {
		k, v := s.Key, s.Value
		if k == "" || seen[k] || !clean(k) || !clean(v) || k == "vcs" || strings.HasPrefix(k, "vcs.") {
			return false
		}
		seen[k] = true
		if want, ok := required[k]; ok {
			if v != want {
				return false
			}
		} else {
			switch k {
			case "GOARM64", "GOAMD64":
				if k != arch || v == "" {
					return false
				}
			case "GOEXPERIMENT", "DefaultGODEBUG", "GOFIPS140":
			default:
				continue
			}
		}
		inv.Settings = append(inv.Settings, setting{k, v})
	}
	for k := range required {
		if !seen[k] {
			return false
		}
	}
	sort.Slice(inv.Settings, func(i, j int) bool { return inv.Settings[i].Key < inv.Settings[j].Key })
	return seen[arch]
}

func run(args []string, out io.Writer) error {
	flags := map[string]string{"--binary": "", "--target": "", "--revision": "", "--version": "", "--go-version": ""}
	if len(args) != 2*len(flags) {
		return fmt.Errorf("invalid arguments")
	}
	for i := 0; i < len(args); i += 2 {
		if v, ok := flags[args[i]]; !ok || v != "" || args[i+1] == "" {
			return fmt.Errorf("invalid argument")
		}
		flags[args[i]] = args[i+1]
	}
	rev, ver, compiler := flags["--revision"], flags["--version"], flags["--go-version"]
	suffix, candidate := strings.CutPrefix(ver, "candidate-")
	validCandidate := candidate && len(suffix) >= 12 && strings.HasPrefix(rev, suffix)
	if !revisionRE.MatchString(rev) || !releaseRE.MatchString(ver) && !validCandidate {
		return fmt.Errorf("invalid source identity")
	}
	if !clean(compiler) || !version.IsValid(compiler) || version.Compare(compiler, "go1.23.0") < 0 {
		return fmt.Errorf("invalid compiler")
	}
	data, err := os.ReadFile(flags["--binary"]) // #nosec G304 -- Explicit build input, inspected without execution.
	if err != nil || !header(data, flags["--target"]) {
		return fmt.Errorf("invalid executable or target")
	}
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil || info.GoVersion != compiler {
		return fmt.Errorf("unexpected compiler metadata")
	}
	inv := inventory{Schema: 1, Kind: "go-component-inventory", GoVersion: compiler}
	inv.Target.OS, inv.Target.Arch, _ = strings.Cut(flags["--target"], "/")
	inv.Binary.Filename = "naru"
	if inv.Target.OS == "windows" {
		inv.Binary.Filename += ".exe"
	}
	inv.Binary.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	inv.Source.Version, inv.Source.Revision = ver, rev
	if !inv.modules(info) || !inv.settings(info.Settings) {
		return fmt.Errorf("invalid module or build settings")
	}
	encoded, err := json.Marshal(inv)
	if err != nil {
		return fmt.Errorf("inventory encoding failed")
	}
	encoded = append(encoded, '\n')
	if n, err := out.Write(encoded); err != nil || n != len(encoded) {
		return fmt.Errorf("inventory write failed")
	}
	return nil
}
func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "releaseinventory:", err)
		os.Exit(1)
	}
}
