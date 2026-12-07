package fileset

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	toolCountLimit = 32
	toolPathLimit  = 1024
)

// ValidateToolPaths checks explicit portable root-relative declarations without
// filesystem access, rewriting names, or modifying the caller's slice.
func ValidateToolPaths(paths []string) error {
	if len(paths) == 0 || len(paths) > toolCountLimit {
		return bindingLimit
	}
	for i, name := range paths {
		if len(name) > toolPathLimit {
			return bindingLimit
		}
		if _, err := symlinkPathParts(name); err != nil {
			return err
		}
		for _, previous := range paths[:i] {
			if strings.EqualFold(previous, name) {
				return bindingRejected
			}
		}
	}
	return nil
}

// ComputeToolFiles binds selected entries and explicit eligible regular files.
// Selected symlinks retain link-text meaning unless bindSymlinks is enabled.
// All regular acquisitions share one budget, including repeated paths.
func ComputeToolFiles(root string, include, exclude []string, salt string, paths []string, bindSymlinks bool) (Digest, error) {
	return computeToolFiles(root, include, exclude, salt, paths, bindSymlinks, openSymlinkContent)
}

func computeToolFiles(root string, include, exclude []string, salt string, paths []string, bindSymlinks bool, open symlinkContentOpen) (Digest, error) {
	if err := ValidateToolPaths(paths); err != nil {
		return Digest{}, err
	}
	root, err := symlinkRoot(root)
	if err != nil {
		return Digest{}, err
	}
	selected, eligible, err := symlinkSelection(root, include, exclude)
	if err != nil {
		return Digest{}, err
	}
	paths = append([]string{}, paths...)
	sort.Strings(paths)
	preflight := symlinkTotalLimit
	inputs, err := prepareSymlinkInputs(root, selected.Files, eligible, bindSymlinks, &preflight)
	if err != nil {
		return Digest{}, err
	}
	for _, name := range paths {
		if !eligible[name] {
			return Digest{}, bindingRejected
		}
		info, err := inspectSymlinkPath(root, name)
		if err != nil {
			return Digest{}, err
		}
		if !symlinkPlain(info, 0) {
			return Digest{}, bindingRejected
		}
		if err := symlinkSize(info.Size(), symlinkFileLimit, preflight); err != nil {
			return Digest{}, err
		}
		preflight -= info.Size()
	}
	h := sha256.New()
	writeField(h, "naru-tool-files-v1")
	writeField(h, salt)
	writeField(h, "selected")
	writeField(h, strconv.Itoa(len(inputs)))
	remaining := symlinkTotalLimit
	for _, input := range inputs {
		fingerprint, err := symlinkInputSum(root, input, &remaining, open)
		if err != nil {
			return Digest{}, err
		}
		writeField(h, input.name)
		writeField(h, fingerprint)
	}
	writeField(h, "tools")
	writeField(h, strconv.Itoa(len(paths)))
	for _, name := range paths {
		fingerprint, err := symlinkRegularSum(filepath.Join(root, filepath.FromSlash(name)), &remaining, open)
		if err != nil {
			return Digest{}, err
		}
		writeField(h, name)
		writeField(h, fingerprint)
	}
	return Digest{Hash: "sha256:" + hex.EncodeToString(h.Sum(nil)), FileCount: len(inputs), Source: selected.Source}, nil
}
