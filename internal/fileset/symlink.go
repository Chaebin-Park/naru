package fileset

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

const (
	symlinkFileLimit  int64 = 256 << 20
	symlinkTotalLimit int64 = 512 << 20
	symlinkCountLimit       = 256
	symlinkPathLimit        = 4096
	symlinkDepthLimit       = 128

	bindingUnreadable bindingFailure = "binding_input_unreadable"
	bindingRejected   bindingFailure = "binding_target_rejected"
	bindingLimit      bindingFailure = "binding_limit_exceeded"
)

// Bound failures deliberately retain neither paths nor underlying I/O errors.
type bindingFailure string

func (e bindingFailure) Error() string { return string(e) }

// BindingReason extracts a finite filesystem-binding reason, or returns empty
// for errors outside this contract.
func BindingReason(err error) string {
	var failure bindingFailure
	if errors.As(err, &failure) {
		switch failure {
		case bindingUnreadable, bindingRejected, bindingLimit:
			return string(failure)
		}
	}
	return ""
}

// ComputeSymlinkFiles binds selected files and one-hop, eligible in-root file
// symlinks. It observes a stable filesystem; it is not a confinement boundary.
func ComputeSymlinkFiles(root string, include, exclude []string, salt string) (Digest, error) {
	return computeSymlinkFiles(root, include, exclude, salt, openSymlinkContent)
}

// Only content acquisition is injectable, so tests can prove refusals precede
// content opens and exercise handle failures without mutable global hooks.
type symlinkContent interface {
	io.Reader
	Stat() (fs.FileInfo, error)
	Close() error
}

type symlinkContentOpen func(string) (symlinkContent, error)

func openSymlinkContent(path string) (symlinkContent, error) {
	return os.Open(path) // #nosec G304 -- Validated local observation path; hostile filesystem races are outside the contract.
}

type symlinkInput struct {
	name, target, raw string
	info              fs.FileInfo
}

func computeSymlinkFiles(root string, include, exclude []string, salt string, open symlinkContentOpen) (Digest, error) {
	root, err := symlinkRoot(root)
	if err != nil {
		return Digest{}, err
	}
	selected, eligible, err := symlinkSelection(root, include, exclude)
	if err != nil {
		return Digest{}, err
	}
	preflight := symlinkTotalLimit
	inputs, err := prepareSymlinkInputs(root, selected.Files, eligible, true, &preflight)
	if err != nil {
		return Digest{}, err
	}
	h := sha256.New()
	writeField(h, "naru-symlink-files-v1")
	writeField(h, salt)
	remaining := symlinkTotalLimit
	for _, input := range inputs {
		fingerprint, err := symlinkInputSum(root, input, &remaining, open)
		if err != nil {
			return Digest{}, err
		}
		writeField(h, input.name)
		writeField(h, fingerprint)
	}
	return Digest{Hash: "sha256:" + hex.EncodeToString(h.Sum(nil)), FileCount: len(inputs), Source: selected.Source}, nil
}

func symlinkSelection(root string, include, exclude []string) (Selection, map[string]bool, error) {
	selected, err := Select(root, include, exclude)
	if err != nil {
		return Selection{}, nil, bindingUnreadable
	}
	excluded, err := NewMatcher(append(ReservedPatterns(), exclude...))
	if err != nil {
		return Selection{}, nil, bindingUnreadable
	}
	eligible := make(map[string]bool, len(selected.Files)+len(selected.Unmatched))
	for _, group := range [][]string{selected.Files, selected.Unmatched} {
		for _, name := range group {
			// Select classifies unmatched inputs before exclusions.
			if !excluded.Match(name) {
				eligible[name] = true
			}
		}
	}
	sort.Strings(selected.Files)
	return selected, eligible, nil
}

func prepareSymlinkInputs(root string, names []string, eligible map[string]bool, bindSymlinks bool, remaining *int64) ([]symlinkInput, error) {
	inputs := make([]symlinkInput, 0, len(names))
	links := 0
	for _, name := range names {
		info, err := inspectSymlinkPath(root, name)
		if err != nil {
			return nil, err
		}
		input := symlinkInput{name: name, target: name, info: info}
		if info.Mode()&fs.ModeSymlink != 0 {
			links++
			if links > symlinkCountLimit {
				return nil, bindingLimit
			}
			raw, err := os.Readlink(filepath.Join(root, filepath.FromSlash(name)))
			if err != nil {
				return nil, bindingUnreadable
			}
			if !bindSymlinks {
				if len(raw) > symlinkPathLimit {
					return nil, bindingLimit
				}
				input.raw, input.target = filepath.ToSlash(raw), ""
				inputs = append(inputs, input)
				continue
			}
			input.raw, input.target, err = resolveSymlinkTarget(name, raw)
			if err != nil {
				return nil, err
			}
			if !eligible[input.target] {
				return nil, bindingRejected
			}
			input.info, err = inspectSymlinkPath(root, input.target)
			if err != nil {
				return nil, err
			}
		}
		if !symlinkPlain(input.info, 0) {
			return nil, bindingRejected
		}
		if err := symlinkSize(input.info.Size(), symlinkFileLimit, *remaining); err != nil {
			return nil, err
		}
		*remaining -= input.info.Size()
		inputs = append(inputs, input)
	}
	return inputs, nil
}

func symlinkInputSum(root string, input symlinkInput, remaining *int64, open symlinkContentOpen) (string, error) {
	if input.target == "" {
		return "symlink:" + input.raw, nil
	}
	fingerprint, err := symlinkRegularSum(filepath.Join(root, filepath.FromSlash(input.target)), remaining, open)
	if err != nil {
		return "", err
	}
	if input.raw != "" {
		link := sha256.New()
		writeField(link, "naru-symlink-file-v1")
		writeField(link, input.raw)
		writeField(link, input.target)
		writeField(link, fingerprint)
		fingerprint = "symlink-file:" + hex.EncodeToString(link.Sum(nil))
	}
	return fingerprint, nil
}

func symlinkSize(size, perFile, remaining int64) error {
	if size < 0 {
		return bindingUnreadable
	}
	if size > perFile || size > remaining {
		return bindingLimit
	}
	return nil
}

func symlinkRegularSum(path string, remaining *int64, open symlinkContentOpen) (sum string, err error) {
	f, err := open(path)
	if err != nil {
		return "", bindingUnreadable
	}
	defer func() {
		if f.Close() != nil {
			sum, err = "", bindingUnreadable
		}
	}()
	info, err := f.Stat()
	if err != nil || info == nil {
		return "", bindingUnreadable
	}
	if !symlinkPlain(info, 0) {
		return "", bindingRejected
	}
	if err := symlinkSize(info.Size(), symlinkFileLimit, *remaining); err != nil {
		return "", err
	}
	sum, err = symlinkStreamSum(f, symlinkFileLimit, remaining)
	if err != nil {
		return "", err
	}
	if info.Mode().Perm()&0o111 != 0 {
		return "x:" + sum, nil
	}
	return "f:" + sum, nil
}

func symlinkStreamSum(r io.Reader, perFile int64, remaining *int64) (string, error) {
	limit := min(perFile, *remaining)
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(r, limit+1))
	*remaining -= n
	if err != nil {
		return "", bindingUnreadable
	}
	if n > limit {
		return "", bindingLimit
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
