package fileset

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func symlinkRoot(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", bindingUnreadable
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", bindingUnreadable
	}
	info, err := os.Lstat(resolved)
	if err != nil {
		return "", bindingUnreadable
	}
	if !symlinkPlain(info, fs.ModeDir) {
		return "", bindingRejected
	}
	return resolved, nil
}

func symlinkPathParts(name string) ([]string, error) {
	if len(name) > symlinkPathLimit || strings.Count(name, "/") >= symlinkDepthLimit {
		return nil, bindingLimit
	}
	if !utf8.ValidString(name) {
		return nil, bindingRejected
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if !symlinkSegment(part) || strings.EqualFold(part, ".git") || i == 0 && strings.EqualFold(part, ".naru") {
			return nil, bindingRejected
		}
	}
	return parts, nil
}

func symlinkSegment(part string) bool {
	if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
		return false
	}
	for _, r := range part {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return false
		}
	}
	base, _, _ := strings.Cut(strings.ToUpper(part), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	if strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT") {
		suffix := base[3:]
		if len([]rune(suffix)) == 1 && strings.ContainsAny(suffix, "123456789¹²³") {
			return false
		}
	}
	return true
}

func resolveSymlinkTarget(name, raw string) (string, string, error) {
	raw = filepath.ToSlash(raw)
	if len(raw) > symlinkPathLimit || strings.Count(raw, "/") >= symlinkDepthLimit {
		return "", "", bindingLimit
	}
	if !utf8.ValidString(raw) || raw == "" || strings.HasPrefix(raw, "/") || strings.Contains(raw, `\`) {
		return "", "", bindingRejected
	}
	parent := strings.Split(name, "/")
	parts := append([]string{}, parent[:len(parent)-1]...)
	prefix := true
	for _, part := range strings.Split(raw, "/") {
		if prefix && part == "." {
			continue
		}
		if prefix && part == ".." {
			if len(parts) == 0 {
				return "", "", bindingRejected
			}
			parts = parts[:len(parts)-1]
			continue
		}
		prefix = false
		if !symlinkSegment(part) {
			return "", "", bindingRejected
		}
		parts = append(parts, part)
	}
	if prefix {
		return "", "", bindingRejected
	}
	target := strings.Join(parts, "/")
	if _, err := symlinkPathParts(target); err != nil {
		return "", "", err
	}
	return raw, target, nil
}

// Inspect one component at a time, without trailing separators. Enumerating the
// parent proves byte-exact spelling before a file can reach content acquisition.
func inspectSymlinkPath(root, name string) (fs.FileInfo, error) {
	parts, err := symlinkPathParts(name)
	if err != nil {
		return nil, err
	}
	dir := root
	for i, part := range parts {
		if err := symlinkExactEntry(dir, part, i > 0); err != nil {
			return nil, err
		}
		path := filepath.Join(dir, part)
		info, err := os.Lstat(path)
		if err != nil {
			return nil, bindingUnreadable
		}
		if i == len(parts)-1 {
			return info, nil
		}
		if !symlinkPlain(info, fs.ModeDir) {
			return nil, bindingRejected
		}
		dir = path
	}
	return nil, bindingRejected
}

func symlinkExactEntry(dir, name string, nested bool) (err error) {
	f, err := os.Open(dir) // #nosec G304 -- Directory inspection of the canonical root or previously checked plain ancestors.
	if err != nil {
		return bindingUnreadable
	}
	defer func() {
		if f.Close() != nil {
			err = bindingUnreadable
		}
	}()
	found := false
	for {
		entries, readErr := f.Readdirnames(128)
		for _, entry := range entries {
			if nested && strings.EqualFold(entry, ".git") {
				return bindingRejected
			}
			if entry == name {
				found = true
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return bindingUnreadable
		}
	}
	if !found {
		return bindingRejected
	}
	return nil
}
