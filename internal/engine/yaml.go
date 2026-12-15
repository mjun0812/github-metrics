package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// YAMLMIME is the MIME type of the yaml output.
const YAMLMIME = "application/yaml"

// jsonToYAML re-encodes a JSON document as YAML with the same content.
// The YAML nodes are built from the JSON tokens, so strings keep their
// JSON values, numbers their exact text, and objects their key order.
// The encoder writes block style and quotes only the strings that
// would otherwise read as another type, under YAML 1.1 as well as 1.2.
func jsonToYAML(body []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	root, err := jsonNode(decoder)
	if err != nil {
		return nil, fmt.Errorf("engine: decode json for yaml: %w", err)
	}

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}); err != nil {
		return nil, fmt.Errorf("engine: encode yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("engine: encode yaml: %w", err)
	}
	return out.Bytes(), nil
}

// jsonNode reads the next JSON value from decoder as a YAML node.
func jsonNode(decoder *json.Decoder) (*yaml.Node, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch value := token.(type) {
	case json.Delim:
		return jsonCollection(decoder, value)
	case string:
		return stringNode(value), nil
	case json.Number:
		return numberNode(value.String()), nil
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(value)}, nil
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
	}
	return nil, fmt.Errorf("unexpected json token %v", token)
}

// jsonCollection reads the members of the JSON object or array that
// opened with delim, up to its closing delimiter.
func jsonCollection(decoder *json.Decoder, delim json.Delim) (*yaml.Node, error) {
	node := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if delim == '{' {
		node.Kind, node.Tag = yaml.MappingNode, "!!map"
	}
	for decoder.More() {
		if node.Kind == yaml.MappingNode {
			key, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("unexpected json object key %v", key)
			}
			node.Content = append(node.Content, stringNode(name))
		}
		member, err := jsonNode(decoder)
		if err != nil {
			return nil, err
		}
		node.Content = append(node.Content, member)
	}
	// The closing delimiter.
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	return node, nil
}

// yaml11Typed are the plain scalars YAML 1.1 reads as a type other
// than a string: its booleans, and `=`, its value key type, which safe
// loaders cannot construct. yaml.v3 writes them unquoted as YAML 1.2
// strings.
var yaml11Typed = []string{
	"y", "Y", "yes", "Yes", "YES", "n", "N", "no", "No", "NO",
	"on", "On", "ON", "off", "Off", "OFF", "=",
}

// yaml11Base60 matches the plain scalars YAML 1.1 reads as base 60
// numbers, such as 1:20.
var yaml11Base60 = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?$`)

// stringNode is the YAML node of a string. A string YAML 1.1 would read
// as another type is double-quoted, and so is one holding a line break
// YAML has and JSON does not (U+0085, U+2028, U+2029): yaml.v3 writes
// those raw in other styles, where a reader folds them into a space,
// while double quotes escape them.
func stringNode(value string) *yaml.Node {
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
	if slices.Contains(yaml11Typed, value) || yaml11Base60.MatchString(value) ||
		strings.ContainsAny(value, "\u0085\u2028\u2029") {
		node.Style = yaml.DoubleQuotedStyle
	}
	return node
}

// numberNode is the YAML node of a JSON number, keeping its text. A
// float in exponent form without a point, such as 1e-07, gets the point
// YAML 1.1 needs to read it as a float.
func numberNode(text string) *yaml.Node {
	if !strings.ContainsAny(text, ".eE") {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: text}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: withDecimalPoint(text)}
}

// withDecimalPoint inserts ".0" before the exponent of a float written
// without a decimal point, so 1e-07 becomes 1.0e-07. Any other value is
// returned unchanged.
func withDecimalPoint(value string) string {
	exponent := strings.IndexAny(value, "eE")
	if exponent < 0 || strings.Contains(value, ".") {
		return value
	}
	return value[:exponent] + ".0" + value[exponent:]
}
