// Package observation binds selected inputs to their pure configured definition.
// Callers retain responsibility for prerequisites, freshness and publication.
package observation

import (
	"fmt"

	"github.com/Chaebin-Park/naru/internal/config"
	"github.com/Chaebin-Park/naru/internal/fileset"
)

// Purpose identifies local execution evidence or human-relayed evidence.
type Purpose string

const (
	Local Purpose = "local"
	Relay Purpose = "relay"
)

// Check observes a configured check without probing execution prerequisites.
// A nil context captures fresh context only when the definition binds it.
func Check(root string, cfg *config.Config, name string, purpose Purpose, captured *Context) (fileset.Digest, error) {
	if purpose != Local && purpose != Relay {
		return fileset.Digest{}, fmt.Errorf("observation: unknown check purpose %q", purpose)
	}
	ch, ok := cfg.Checks[name]
	if !ok {
		return fileset.Digest{}, fmt.Errorf("observation: unknown check %q", name)
	}
	if purpose == Relay {
		if err := RelayAdmission(ch); err != nil {
			return fileset.Digest{}, err
		}
	}
	return compute(root, ch, cfg.Exclude, cfg.Fingerprint(name), captured)
}

// Surface observes extractor inputs without changing semantic surface identity.
func Surface(root string, cfg *config.Config, name string, captured *Context) (fileset.Digest, error) {
	def, ok := cfg.Surfaces[name]
	if !ok {
		return fileset.Digest{}, fmt.Errorf("observation: unknown surface %q", name)
	}
	return compute(root, def.Check, cfg.Exclude, cfg.SurfaceFingerprint(name), captured)
}

func compute(root string, ch config.Check, exclude []string, definition string, captured *Context) (fileset.Digest, error) {
	if ch.Bind != nil {
		salt, err := contextSalt(definition, ch.Bind, captured)
		if err != nil {
			return fileset.Digest{}, err
		}
		definition = salt
		if len(ch.Bind.Tools) > 0 {
			paths := make([]string, len(ch.Bind.Tools))
			for i, tool := range ch.Bind.Tools {
				paths[i] = tool.Path
			}
			return fileset.ComputeToolFiles(root, ch.Inputs, exclude, definition, paths, ch.Bind.Symlinks == "in-root-files")
		}
		if ch.Bind.Symlinks == "in-root-files" {
			return fileset.ComputeSymlinkFiles(root, ch.Inputs, exclude, definition)
		}
	}
	return fileset.Compute(root, ch.Inputs, exclude, definition)
}
