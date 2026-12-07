package observation

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
)

// Context is one captured incoming process environment and process platform.
// Launchers use Env unchanged, apart from their reserved NARU_* entries.
type Context struct {
	Env      []string
	OS, Arch string
}

// Capture freezes a copied launch environment and the current process platform.
func Capture() *Context {
	return &Context{Env: launchEnvironment(os.Environ(), runtime.GOOS), OS: runtime.GOOS, Arch: runtime.GOARCH}
}

// Explicit empty SYSTEMROOT suppresses os/exec's late ambient fallback on
// Windows. Its presence test uses EqualFold, distinct from ToLower deduplication.
func launchEnvironment(env []string, goos string) []string {
	out := append([]string(nil), env...)
	if goos == "windows" {
		for _, entry := range out {
			name, _, ok := strings.Cut(entry, "=")
			if ok && strings.EqualFold(name, "SYSTEMROOT") {
				return out
			}
		}
		out = append(out, "SYSTEMROOT=")
	}
	return out
}

type contextError struct{ reason, name string }

func (e *contextError) Error() string {
	return fmt.Sprintf("%s: declared environment %s", e.reason, e.name)
}

// ContextReason exposes only the bounded rejection code, never observed values.
func ContextReason(err error) string {
	var e *contextError
	if errors.As(err, &e) {
		return e.reason
	}
	return fileset.BindingReason(err)
}

// ErrRelayContext rejects definitions requiring unattested remote context.
var ErrRelayContext = errors.New("relay_context_unsupported")

// RelayAdmission runs before context capture, packet export or authority changes.
func RelayAdmission(ch config.Check) error {
	if ch.Bind != nil {
		return ErrRelayContext
	}
	return nil
}

type selection struct {
	Name  string `json:"name"`
	Tag   string `json:"tag"`
	Index *int   `json:"index,omitempty"`
}

func contextSalt(definition string, bind *config.Binding, captured *Context) (string, error) {
	if err := bind.Validate(); err != nil {
		return "", err
	}
	if captured == nil {
		captured = Capture()
	}
	b := bind.Canonical()
	salt := struct {
		Domain     string      `json:"domain"`
		Definition string      `json:"definition"`
		Env        []selection `json:"env,omitempty"`
		OS         string      `json:"os,omitempty"`
		Arch       string      `json:"arch,omitempty"`
	}{Domain: "naru-public-context-v1", Definition: definition}
	// Never normalize away duplicates before checking declared names.
	env := launchEnvironment(captured.Env, captured.OS)
	for _, decl := range b.Env {
		count := 0
		value := ""
		for _, entry := range env {
			key, v, ok := strings.Cut(entry, "=")
			if !ok || key == "" {
				continue
			} // Preserve Windows drive entries in the launch slice.
			match := key == decl.Name
			if captured.OS == "windows" {
				match = strings.ToLower(key) == strings.ToLower(decl.Name) //nolint:staticcheck // SA6005: match Go 1.23 os/exec Windows deduplication; EqualFold has different Unicode collisions.
				// Go folding alone cannot establish native LookupEnv identity for unusual
				// Unicode keys. Deny only collisions with a declared ASCII name.
				if (match || strings.EqualFold(key, decl.Name)) && !ascii(key) {
					return "", &contextError{"context_env_ambiguous", decl.Name}
				}
			}
			if match {
				count++
				value = v
			}
		}
		if count > 1 {
			return "", &contextError{"context_env_ambiguous", decl.Name}
		}
		s := selection{Name: decl.Name, Tag: "absent"}
		if count == 0 {
			if !decl.AllowAbsent {
				return "", &contextError{"context_env_absent", decl.Name}
			}
		} else {
			index := -1
			for i, v := range decl.Values {
				if value == v {
					index = i
					break
				}
			}
			if index < 0 {
				return "", &contextError{"context_env_value", decl.Name}
			}
			s.Tag = "value"
			s.Index = &index
		}
		salt.Env = append(salt.Env, s)
	}
	for _, p := range b.Platform {
		if p == "os" {
			salt.OS = captured.OS
		} else {
			salt.Arch = captured.Arch
		}
	}
	data, err := json.Marshal(salt)
	return string(data), err
}
func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 128 {
			return false
		}
	}
	return true
}
