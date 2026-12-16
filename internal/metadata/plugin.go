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
	// EmptyDefaults lists, in declaration order, the inputs whose
	// default is written as an empty string rather than null.
	EmptyDefaults []string `yaml:"-"`
	// Anchored reports whether the document uses a YAML anchor, alias
	// or merge key, which would hide what an input inherits from the
	// checks Load makes on the document's text.
	Anchored bool `yaml:"-"`
}

// Input is one input declared in a plugin's metadata.yml.
type Input struct {
	// Plugin is the plugin directory that declares the input; set by
	// Load.
	Plugin      string `yaml:"-"`
	Description string `yaml:"description"`
	Type        string `yaml:"type"`
	// Default is the YAML text of a scalar default, as gen-action-yml
	// writes it into action.yml; "" when the input declares none, which
	// metadata.yml writes as null.
	Default  Scalar `yaml:"default"`
	Required bool   `yaml:"required"`
	Inherits string `yaml:"inherits"`
	// Min and Max are the declared number limits; nil when open. Zero
	// names what 0 does.
	Min  *float64 `yaml:"min"`
	Max  *float64 `yaml:"max"`
	Zero Zero     `yaml:"zero"`
	// Warning flags an input this project accepts but does not act
	// on yet: "not implemented".
	Warning string `yaml:"warning"`
	// Format names how an array input's text separates its items:
	// comma-separated, newline-separated or space-separated.
	Format Formats `yaml:"format"`
	// Values lists what a string input, or each item of an array
	// input, may be; empty when any value goes.
	Values []Scalar `yaml:"values"`
	// DeprecatedValues are values still accepted beside Values, which
	// the docs do not list; the plugin that reads the input warns when
	// one is used.
	DeprecatedValues []Scalar `yaml:"deprecated_values"`
	// UnsupportedValues are values upstream allows that this project
	// does not implement, which the docs do not list: a string input
	// given one fails the run, and an array drops the item with a
	// warning.
	UnsupportedValues []Scalar `yaml:"unsupported_values"`
}

// Zero names what a number input does with 0.
type Zero string

// The zero values a number input can declare. ZeroUnset is an input
// that declares none.
const (
	ZeroUnset Zero = ""
	// ZeroDisable lifts the limit, as upstream's disable does.
	ZeroDisable Zero = "disable"
	// ZeroNoLimit lifts the limit too.
	ZeroNoLimit Zero = "no limit"
	// ZeroNone keeps nothing, or waits for nothing.
	ZeroNone Zero = "none"
	// ZeroMax uses the input's max.
	ZeroMax Zero = "max"
	// ZeroAccountAge uses the account's age in days.
	ZeroAccountAge Zero = "account age"
	// ZeroSeeDescription defers to the input's description. Only
	// upstream's metadata uses it; Load rejects it, as this repository's
	// metadata names what 0 does.
	ZeroSeeDescription Zero = "see description"
)

// zeroValues are the Zero values a metadata.yml can write.
var zeroValues = []Zero{ZeroDisable, ZeroNoLimit, ZeroNone, ZeroMax, ZeroAccountAge, ZeroSeeDescription}

// UnmarshalYAML reads one of zeroValues, and rejects any other value.
func (zero *Zero) UnmarshalYAML(node *yaml.Node) error {
	var text string
	if err := node.Decode(&text); err != nil {
		return fmt.Errorf("zero: %w", err)
	}
	if !slices.Contains(zeroValues, Zero(text)) {
		return fmt.Errorf("line %d: zero: unknown value %q, want one of %q", node.Line, text, zeroValues)
	}
	*zero = Zero(text)
	return nil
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
// null, a sequence or a mapping reads as "".
type Scalar string

// UnmarshalYAML keeps a scalar's text and ignores null and any other
// node.
func (s *Scalar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.Tag != "!!null" {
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
	inputs := inputsNode(&doc)
	plugin.InputOrder = inputOrder(inputs)
	plugin.EmptyDefaults = emptyDefaults(inputs)
	plugin.Anchored = anchored(&doc)
	return plugin, nil
}

// anchored reports whether node or any node under it is a YAML anchor,
// alias or merge key.
func anchored(node *yaml.Node) bool {
	if node.Kind == yaml.AliasNode || node.Anchor != "" || node.Tag == "!!merge" {
		return true
	}
	return slices.ContainsFunc(node.Content, anchored)
}

// inputsNode returns the document's inputs mapping, or nil.
func inputsNode(doc *yaml.Node) *yaml.Node {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	root := doc.Content[0].Content
	for i := 0; i+1 < len(root); i += 2 {
		if v := root[i+1]; root[i].Value == "inputs" && v.Kind == yaml.MappingNode {
			return v
		}
	}
	return nil
}

// inputOrder returns the keys of the inputs mapping in declaration
// order; Go maps lose it.
func inputOrder(inputs *yaml.Node) []string {
	if inputs == nil {
		return nil
	}
	out := make([]string, 0, len(inputs.Content)/2)
	for j := 0; j+1 < len(inputs.Content); j += 2 {
		out = append(out, inputs.Content[j].Value)
	}
	return out
}

// emptyDefaults returns the keys of the inputs whose default is an
// empty string, quoted or not, in declaration order.
func emptyDefaults(inputs *yaml.Node) []string {
	if inputs == nil {
		return nil
	}
	var out []string
	for j := 0; j+1 < len(inputs.Content); j += 2 {
		input := inputs.Content[j+1]
		if input.Kind != yaml.MappingNode {
			continue
		}
		for k := 0; k+1 < len(input.Content); k += 2 {
			value := input.Content[k+1]
			if input.Content[k].Value == "default" && value.Kind == yaml.ScalarNode && value.Tag == "!!str" && value.Value == "" {
				out = append(out, inputs.Content[j].Value)
			}
		}
	}
	return out
}
