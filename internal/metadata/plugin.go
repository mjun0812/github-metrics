package metadata

import (
	"bytes"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"
)

// Plugin is the part of a plugin's metadata.yml that this project
// reads: its page prose, what it supports, and its inputs.
type Plugin struct {
	Name        string           `yaml:"name"`
	Description string           `yaml:"description"`
	Supports    []string         `yaml:"supports"`
	Scopes      []string         `yaml:"scopes"`
	Inputs      map[string]Input `yaml:"inputs"`
	// InputOrder lists the keys of Inputs in declaration order.
	InputOrder []string `yaml:"-"`
}

// Input is one input declared in a plugin's metadata.yml.
type Input struct {
	// Plugin is the plugin directory that declares the input; set by
	// Load.
	Plugin      string `yaml:"-"`
	Description string `yaml:"description"`
	Type        string `yaml:"type"`
	// Default is the YAML text of a scalar default, as gen-action-yml
	// writes it into action.yml; "" when the input declares none.
	Default  Scalar `yaml:"default"`
	Required bool   `yaml:"required"`
	Inherits string `yaml:"inherits"`
	// Min and Max are the declared number limits; nil when open. Zero
	// names what 0 does, such as "disable".
	Min  *float64 `yaml:"min"`
	Max  *float64 `yaml:"max"`
	Zero string   `yaml:"zero"`
	// Warning flags an input this project accepts but does not act
	// on yet: "not implemented".
	Warning string `yaml:"warning"`
	// Format names how an array input's text separates its items:
	// comma-separated, newline-separated or space-separated.
	Format Formats `yaml:"format"`
}

// Formats is an input's format, written as one name or a list of them.
type Formats []string

// UnmarshalYAML reads a single format name or a sequence of them, and
// ignores a mapping.
func (formats *Formats) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		*formats = Formats{node.Value}
	case yaml.SequenceNode:
		var names []string
		if err := node.Decode(&names); err != nil {
			return fmt.Errorf("format: %w", err)
		}
		*formats = names
	}
	return nil
}

// DefaultPlaceholder is action.yml's default for an input whose default
// depends on context, as upstream writes it. The runner sends it for an
// input the workflow leaves unset, and the action reads it as unset, so
// the plugin picks the default for its context.
const DefaultPlaceholder = "<default-value>"

// contextDefaults are the inputs whose default depends on context:
// plugin_people_types defaults to stargazers, watchers in repository
// mode.
var contextDefaults = []string{"plugin_people_types"}

// ActionDefault returns the default action.yml gives key: its declared
// default, or DefaultPlaceholder when that depends on context.
func ActionDefault(key string, in Input) string {
	if slices.Contains(contextDefaults, key) {
		return DefaultPlaceholder
	}
	return string(in.Default)
}

// Bounded reports whether the input is a number with a declared limit.
func (in Input) Bounded() bool {
	return in.Type == "number" && (in.Min != nil || in.Max != nil)
}

// Scalar is the text of a YAML scalar, kept as written ("no", "7.5");
// a sequence or mapping reads as "".
type Scalar string

// UnmarshalYAML keeps a scalar's text and ignores any other node.
func (s *Scalar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*s = Scalar(n.Value)
	}
	return nil
}

// Parse decodes a metadata.yml document. With strict, a key this
// project does not read is an error, as for a translation overlay,
// where it is most likely a typo. An empty document returns an error
// wrapping io.EOF.
func Parse(raw []byte, strict bool) (Plugin, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(strict)
	var plugin Plugin
	if err := dec.Decode(&plugin); err != nil {
		return Plugin{}, fmt.Errorf("decode: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return Plugin{}, fmt.Errorf("decode: %w", err)
	}
	plugin.InputOrder = inputOrder(&doc)
	return plugin, nil
}

// inputOrder returns the keys of the document's inputs mapping in
// declaration order; Go maps lose it.
func inputOrder(doc *yaml.Node) []string {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0].Content
	for i := 0; i+1 < len(root); i += 2 {
		if v := root[i+1]; root[i].Value == "inputs" && v.Kind == yaml.MappingNode {
			out := make([]string, 0, len(v.Content)/2)
			for j := 0; j+1 < len(v.Content); j += 2 {
				out = append(out, v.Content[j].Value)
			}
			return out
		}
	}
	return nil
}
