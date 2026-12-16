package action

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

// sourceNames names each input layer in a type error.
var sourceNames = map[string]string{
	"env":         "workflow input",
	"inputs_json": "INPUTS JSON",
	"config":      "config file",
	"flag":        "CLI flag",
}

// sourceName names the input layer source in an error.
func sourceName(source string) string {
	if name, ok := sourceNames[source]; ok {
		return name
	}
	return "input"
}

// CheckInputTypes reports every input whose value does not fit the type
// its metadata.yml declares, as one *ConfigError each, naming the layer
// in sources it came from.
// Workflow inputs and CLI flags are always text, so text is checked by
// whether it reads as the type; INPUTS JSON and the config file carry
// their own types, which must match:
//
//   - string, token: text.
//   - boolean: a boolean, or text metadata.ParseBool reads.
//   - number: a number, or text that reads as one (a duration input
//     also takes a unit, such as 5m).
//   - array: text, split by the input's format; a list of text items,
//     none holding the format's separator; or a boolean or number whose
//     text is one of the input's values. Text or an item may hold a
//     line break only where the format splits items at line breaks.
//   - json: a mapping or list, or text holding JSON.
//
// An input metadata.yml does not declare is left to WarnInputs.
func CheckInputTypes(inputs map[string]any, sources map[string]string, decl map[string]metadata.Input) error {
	keys := make([]string, 0, len(inputs))
	for key := range inputs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var errs []error
	for _, key := range keys {
		in, ok := decl[key]
		if !ok {
			continue
		}
		if problem := typeProblem(inputs, key, in); problem != "" {
			errs = append(errs, &ConfigError{
				Key:   key,
				Value: fmt.Sprint(inputs[key]),
				Msg:   fmt.Sprintf("input %s (from %s): %s", key, sourceName(sources[key]), problem),
			})
		}
	}
	return errors.Join(errs...)
}

// typeProblem describes how inputs[key] does not fit in's type, or
// returns "" when it does.
func typeProblem(inputs map[string]any, key string, in metadata.Input) string {
	value := inputs[key]
	if value == nil {
		return "has no value; remove it to use the default"
	}
	text, isText := value.(string)
	switch in.Type {
	case "string", "token":
		if !isText {
			return fmt.Sprintf("want text, got %s; quote it", describe(value))
		}
	case "boolean":
		if _, isBool := value.(bool); isBool {
			return ""
		}
		if _, ok := metadata.ParseBool(text); !isText || !ok {
			return fmt.Sprintf("want a boolean such as yes or no, got %s", describe(value))
		}
	case "number":
		if _, ok := numberValue(inputs, key); !ok {
			return fmt.Sprintf("want a number, got %s", describe(value))
		}
	case "array":
		return arrayProblem(value, in)
	case "json":
		switch value.(type) {
		case map[string]any, []any:
			return ""
		}
		if !isText || !json.Valid([]byte(text)) {
			return fmt.Sprintf("want JSON, got %s", describe(value))
		}
	}
	return ""
}

// arrayProblem describes how value does not fit an array input, or
// returns "" when it does.
func arrayProblem(value any, in metadata.Input) string {
	var list []any
	switch typed := value.(type) {
	case string:
		return lineBreakProblem(typed, in)
	case []string:
		for _, item := range typed {
			list = append(list, item)
		}
	case []any:
		list = typed
	case bool, int, int64, uint64, float64:
		if len(in.Values) > 0 {
			if _, ok := in.Allows(fmt.Sprint(typed)); ok {
				return ""
			}
		}
		return fmt.Sprintf("want a list or text, got %s; quote it", describe(value))
	default:
		return fmt.Sprintf("want a list or text, got %s", describe(value))
	}
	for index, element := range list {
		item, ok := element.(string)
		if !ok {
			return fmt.Sprintf("item %d: want text, got %s; quote it", index+1, describe(element))
		}
		if len(in.Items(item)) > 1 {
			return fmt.Sprintf("item %d: %q holds more than one item; list each one separately", index+1, item)
		}
		if problem := lineBreakProblem(item, in); problem != "" {
			return fmt.Sprintf("item %d: %s", index+1, problem)
		}
	}
	return ""
}

// lineBreakProblem reports text holding a line break when in's format
// does not split items at line breaks, as a YAML block gives a list
// written one item to a line; "" otherwise.
func lineBreakProblem(text string, in metadata.Input) string {
	if !strings.ContainsAny(strings.TrimSpace(text), "\r\n") || len(in.Items("a\nb")) == 2 {
		return ""
	}
	return fmt.Sprintf("%q holds a line break; separate items with commas", text)
}

// describe names a value's YAML or JSON type, with the value when it
// is short.
func describe(value any) string {
	switch typed := value.(type) {
	case string:
		return fmt.Sprintf("text %q", typed)
	case bool:
		return fmt.Sprintf("boolean %t", typed)
	case int, int64, uint64, float64:
		return fmt.Sprintf("number %v", typed)
	case []any, []string:
		return "a list"
	case map[string]any:
		return "a mapping"
	}
	return strings.TrimPrefix(fmt.Sprintf("%T", value), "*")
}
