package config

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Chaebin-Park/naru/internal/fileset"
	"go.yaml.in/yaml/v3"
)

// Binding declares finite public context and opt-in file dependencies.
type Binding struct {
	Version  int            `yaml:"version" json:"version"`
	Env      []PublicEnv    `yaml:"env" json:"env,omitempty"`
	Platform []string       `yaml:"platform" json:"platform,omitempty"`
	Symlinks string         `yaml:"symlinks" json:"symlinks,omitempty"`
	Tools    []ToolArtifact `yaml:"tools" json:"tools,omitempty"`
}

// ToolArtifact declares one project-root-relative file whose bytes are bound.
type ToolArtifact struct {
	Path string `yaml:"path" json:"path"`
}

// PublicEnv lists the complete finite set of permitted public values for a name.
type PublicEnv struct {
	Name        string   `yaml:"name" json:"name"`
	Mode        string   `yaml:"mode" json:"mode"`
	Values      []string `yaml:"values" json:"values"`
	AllowAbsent bool     `yaml:"allow_absent" json:"allow_absent"`
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Validate enforces host-independent version-1 declaration bounds.
func (b *Binding) Validate() error {
	if b == nil {
		return nil
	}
	bad := func() error {
		return errors.New("invalid bind: require version 1, bounded public-value declarations, os/arch selectors, symlinks: in-root-files and/or 1–32 portable tool paths")
	}
	if b.Version != 1 || (len(b.Env)+len(b.Platform)+len(b.Tools) == 0 && b.Symlinks == "") || len(b.Env) > 32 || len(b.Platform) > 2 || (b.Symlinks != "" && b.Symlinks != "in-root-files") {
		return bad()
	}
	if b.Tools != nil {
		paths := make([]string, len(b.Tools))
		for i, tool := range b.Tools {
			paths[i] = tool.Path
		}
		if err := fileset.ValidateToolPaths(paths); err != nil {
			return bad()
		}
	}
	names := map[string]bool{}
	size := 0
	for _, e := range b.Env {
		key := strings.ToUpper(e.Name)
		if !envName.MatchString(e.Name) || len(e.Name) > 128 || strings.HasPrefix(key, "NARU_") || names[key] || e.Mode != "public-value" || len(e.Values) == 0 || len(e.Values) > 32 {
			return bad()
		}
		names[key] = true
		size += len(e.Name)
		values := map[string]bool{}
		for _, value := range e.Values {
			if len(value) > 256 || !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) || values[value] {
				return bad()
			}
			values[value] = true
			size += len(value)
		}
	}
	if size > 16*1024 {
		return bad()
	}
	selectors := map[string]bool{}
	for _, p := range b.Platform {
		if p != "os" && p != "arch" || selectors[p] {
			return bad()
		}
		selectors[p] = true
	}
	return nil
}

// Canonical returns a deep copy; definition hashing never mutates declarations.
func (b *Binding) Canonical() *Binding {
	if b == nil {
		return nil
	}
	c := *b
	c.Env = append([]PublicEnv(nil), b.Env...)
	for i := range c.Env {
		c.Env[i].Values = append([]string(nil), c.Env[i].Values...)
		sort.Strings(c.Env[i].Values)
	}
	sort.Slice(c.Env, func(i, j int) bool { return c.Env[i].Name < c.Env[j].Name })
	c.Platform = append([]string(nil), b.Platform...)
	sort.Strings(c.Platform)
	c.Tools = append([]ToolArtifact(nil), b.Tools...)
	sort.Slice(c.Tools, func(i, j int) bool { return c.Tools[i].Path < c.Tools[j].Path })
	return &c
}

// Preflight preserves strict ordinary decoding, including embedded Surface fields.
// In particular, yaml bypasses pointer unmarshalling for null, and Node.Decode
// would lose KnownFields. Aliases remain supported when they supply no binding.
func preflightBindings(data []byte) error {
	var doc yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc); err != nil {
		return err
	}
	// Follow only schema locations that can contain bindings. A check, surface,
	// mode or supported tool named "bind" remains an ordinary name.
	const (
		root = iota
		entries
		definition
	)
	type visit struct {
		node       *yaml.Node
		place      int
		inherited  bool
		collection string
	}
	// Preserve schema position and inheritance in the key so a direct visit
	// cannot exempt a later alias, without repeatedly expanding shared nodes.
	seen := map[visit]bool{}
	// Merge sources share the destination's decoded identifier namespace. Keep
	// checks and surfaces separate, including when they share an aliased node.
	names := map[string]map[string]bool{}
	hasBinding, duplicateName := false, false
	var walk func(*yaml.Node, int, bool, string) error
	walk = func(n *yaml.Node, place int, inherited bool, collection string) error {
		v := visit{n, place, inherited, collection}
		if n == nil || seen[v] {
			return nil // The ordinary decoder still rejects recursive aliases.
		}
		seen[v] = true
		if n.Kind == yaml.AliasNode {
			return walk(n.Alias, place, true, collection)
		}
		if n.Kind == yaml.MappingNode {
			if place == entries && names[collection] == nil {
				names[collection] = map[string]bool{}
			}
			for i := 0; i < len(n.Content); i += 2 {
				key, value := n.Content[i], n.Content[i+1]
				// The decoder recognizes merges on the original scalar key only.
				if key.Kind == yaml.ScalarNode && key.Value == "<<" && (key.Tag == "" || key.Tag == "!" || key.ShortTag() == "!!merge") {
					if err := walk(value, place, true, collection); err != nil {
						return err
					}
					continue
				}
				aliasedKey := key.Kind == yaml.AliasNode
				if aliasedKey && key.Alias != nil {
					key = key.Alias
				}
				if key.Kind != yaml.ScalarNode {
					continue // Ordinary decoding reports invalid mapping keys.
				}
				// Match the decoder's field identity, including binary-tagged keys.
				// Decode only this scalar; ordinary decoding still enforces KnownFields.
				var name string
				if err := key.Decode(&name); err != nil {
					continue
				}
				if place == entries {
					duplicateName = duplicateName || names[collection][name]
					names[collection][name] = true
				}
				switch {
				case place == definition && name == "bind":
					if inherited || aliasedKey {
						return errors.New("bind data must not be supplied by aliases or merges")
					}
					if key.Tag != "!!str" {
						return errors.New("bind requires a string key")
					}
					if err := bindingShape(value); err != nil {
						return err
					}
					hasBinding = true
				case place == root && (name == "checks" || name == "surfaces"), place == entries:
					nextCollection := collection
					if place == root {
						nextCollection = name
					}
					if err := walk(value, place+1, inherited || aliasedKey, nextCollection); err != nil {
						return err
					}
				}
			}
			return nil
		}
		for _, child := range n.Content {
			if err := walk(child, place, inherited, collection); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(&doc, root, false, ""); err != nil {
		return err
	}
	if hasBinding && duplicateName {
		return errors.New("bind requires unique decoded check and surface names")
	}
	return nil
}

func bindingMap(n *yaml.Node, required, optional []string) (map[string]*yaml.Node, error) {
	if n.Kind != yaml.MappingNode || n.Tag != "!!map" {
		return nil, errors.New("bind requires an explicit mapping")
	}
	fields := map[string]*yaml.Node{}
	allowed := map[string]bool{}
	for _, key := range append(append([]string{}, required...), optional...) {
		allowed[key] = true
	}
	for i := 0; i < len(n.Content); i += 2 {
		key := n.Content[i]
		if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || !allowed[key.Value] || fields[key.Value] != nil {
			return nil, errors.New("bind contains unknown, duplicate or non-string keys")
		}
		fields[key.Value] = n.Content[i+1]
	}
	for _, key := range required {
		if fields[key] == nil {
			return nil, fmt.Errorf("bind requires %s", key)
		}
	}
	return fields, nil
}
func bindingScalar(n *yaml.Node, tag string) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.Tag == tag
}
func bindingSequence(n *yaml.Node) bool {
	return n.Kind == yaml.SequenceNode && n.Tag == "!!seq" && len(n.Content) > 0
}
func bindingShape(n *yaml.Node) error {
	fields, err := bindingMap(n, []string{"version"}, []string{"env", "platform", "symlinks", "tools"})
	if err != nil {
		return err
	}
	if !bindingScalar(fields["version"], "!!int") {
		return errors.New("bind.version requires an integer")
	}
	if s := fields["symlinks"]; s != nil && (!bindingScalar(s, "!!str") || s.Value != "in-root-files") {
		return errors.New("bind.symlinks requires in-root-files")
	}
	if tools := fields["tools"]; tools != nil {
		if !bindingSequence(tools) || len(tools.Content) > 32 {
			return errors.New("bind.tools requires 1–32 explicit path mappings")
		}
		for _, entry := range tools.Content {
			tool, err := bindingMap(entry, []string{"path"}, nil)
			if err != nil {
				return err
			}
			if !bindingScalar(tool["path"], "!!str") {
				return errors.New("bind.tools.path requires a string")
			}
		}
	}
	if env := fields["env"]; env != nil {
		if !bindingSequence(env) {
			return errors.New("bind.env requires a nonempty sequence")
		}
		for _, entry := range env.Content {
			e, err := bindingMap(entry, []string{"name", "mode", "values", "allow_absent"}, nil)
			if err != nil {
				return err
			}
			if !bindingScalar(e["name"], "!!str") || !bindingScalar(e["mode"], "!!str") || !bindingScalar(e["allow_absent"], "!!bool") || !bindingSequence(e["values"]) {
				return errors.New("bind.env requires explicit strings, values and boolean allow_absent")
			}
			for _, value := range e["values"].Content {
				if !bindingScalar(value, "!!str") {
					return errors.New("bind.env.values requires strings")
				}
			}
		}
	}
	if p := fields["platform"]; p != nil {
		if !bindingSequence(p) {
			return errors.New("bind.platform requires a nonempty sequence")
		}
		for _, selector := range p.Content {
			if !bindingScalar(selector, "!!str") {
				return errors.New("bind.platform requires strings")
			}
		}
	}
	return nil
}
