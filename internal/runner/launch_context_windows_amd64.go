//go:build windows && amd64

package runner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
)

// windowsEnvironment supplies the missing os/exec transport transformation.
// The caller has already rejected declared-name ambiguity against its captured
// context. Match Go 1.23's ToLower keys, leading '=' parsing and surviving order;
// SYSTEMROOT's distinct EqualFold rule must never trigger an ambient recapture.
func windowsEnvironment(env []string) ([]uint16, error) {
	seen := make(map[string]bool, len(env))
	out := make([]string, 0, len(env)+1)
	for i := len(env) - 1; i >= 0; i-- {
		entry := env[i]
		if strings.IndexByte(entry, 0) >= 0 {
			return nil, errors.New("environment contains NUL")
		}
		equal := strings.IndexByte(entry, '=')
		if equal == 0 {
			equal = strings.IndexByte(entry[1:], '=') + 1
		}
		if equal < 0 {
			if entry != "" {
				out = append(out, entry)
			}
			continue
		}
		key := strings.ToLower(entry[:equal])
		if !seen[key] {
			seen[key] = true
			out = append(out, entry)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	root := false
	for _, entry := range out {
		key, _, ok := strings.Cut(entry, "=")
		root = root || (ok && strings.EqualFold(key, "SYSTEMROOT"))
	}
	if !root {
		out = append(out, "SYSTEMROOT=")
	}
	block := utf16.Encode([]rune(strings.Join(out, "\x00") + "\x00\x00"))
	return block, nil
}

// windowsExecutable retains os/exec's ambient lookup controls without changing
// the controller's environment or cwd. Path and argv[0] are deliberately separate.
func windowsExecutable(path, dir string) (string, error) {
	if path == "" || strings.IndexByte(path, 0) >= 0 || strings.IndexByte(dir, 0) >= 0 {
		return "", syscall.EINVAL
	}
	cmd := exec.Command(path) // #nosec G204 -- Lookup only; this Cmd is never started.
	if cmd.Err != nil {
		return "", cmd.Err
	}
	path = cmd.Path
	// Go 1.23 lookExtensions: recognized extensions are already resolved;
	// relative paths without an extension are searched relative to Dir.
	exts := strings.Split(strings.ToLower(os.Getenv("PATHEXT")), ";")
	if os.Getenv("PATHEXT") == "" {
		exts = []string{".com", ".exe", ".bat", ".cmd"}
	}
	resolved := false
	for _, ext := range exts {
		if ext != "" && ext[0] != '.' {
			ext = "." + ext
		}
		if ext != "" && strings.EqualFold(filepath.Ext(path), ext) {
			resolved = true
		}
	}
	if !resolved {
		if filepath.Base(path) == path {
			path = ".\\" + path
		}
		probe := path
		if dir != "" && filepath.VolumeName(path) == "" && !os.IsPathSeparator(path[0]) {
			probe = filepath.Join(dir, path)
		}
		found, err := exec.LookPath(probe)
		if err != nil {
			return "", err
		}
		path += strings.TrimPrefix(found, probe)
	}
	if dir == "" {
		return path, nil
	}
	return windowsExecutableInDir(path, dir)
}

// Match Go 1.23 syscall.joinExeDirAndFName, including drive-relative and
// root-relative names. filepath.Join alone changes these launch semantics.
func windowsExecutableInDir(path, dir string) (string, error) {
	slash := os.IsPathSeparator
	if len(path) > 2 && slash(path[0]) && slash(path[1]) {
		return path, nil
	}
	if len(path) > 1 && path[1] == ':' {
		if len(path) == 2 {
			return "", syscall.EINVAL
		}
		if slash(path[2]) {
			return path, nil
		}
	}
	full, err := syscall.FullPath(dir)
	if err != nil {
		return "", err
	}
	if len(full) < 2 || (slash(full[0]) && slash(full[1])) {
		return "", syscall.EINVAL
	}
	if len(path) > 1 && path[1] == ':' {
		if strings.EqualFold(path[:1], full[:1]) {
			return syscall.FullPath(full + "\\" + path[2:])
		}
		return syscall.FullPath(path)
	}
	if slash(path[0]) {
		return syscall.FullPath(full[:2] + path)
	}
	return syscall.FullPath(full + "\\" + path)
}
