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
// Both purposes use the existing unbound definition and input encoding.
func Check(root string, cfg *config.Config, name string, purpose Purpose) (fileset.Digest, error) {
	if purpose != Local && purpose != Relay {
		return fileset.Digest{}, fmt.Errorf("observation: unknown check purpose %q", purpose)
	}
	ch, ok := cfg.Checks[name]
	if !ok {
		return fileset.Digest{}, fmt.Errorf("observation: unknown check %q", name)
	}
	return fileset.Compute(root, ch.Inputs, cfg.Exclude, cfg.Fingerprint(name))
}

// Surface observes extractor inputs without changing semantic surface identity.
func Surface(root string, cfg *config.Config, name string) (fileset.Digest, error) {
	def, ok := cfg.Surfaces[name]
	if !ok {
		return fileset.Digest{}, fmt.Errorf("observation: unknown surface %q", name)
	}
	return fileset.Compute(root, def.Inputs, cfg.Exclude, cfg.SurfaceFingerprint(name))
}
