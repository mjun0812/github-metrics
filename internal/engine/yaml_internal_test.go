package engine

import (
	"encoding/json"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestJSONToYAML_SameContent asserts the YAML holds the values of the
// JSON document, in block style, keeps the key order and quotes the
// strings that would otherwise read as another type.
func TestJSONToYAML_SameContent(t *testing.T) {
	t.Parallel()
	body := []byte(`{"zeta":1,"alpha":{"text":"a\nb\n","empty":"","list":[true,null,2.5],"none":[]},` +
		`"looksNumeric":"123","looksBool":"yes","base60":"1:20","valueKey":"=","nel":"a\u0085b","lineSeparator":"c\u2028d","big":12345678901234567890,"small":1e-07,"large":1.5e+21,"html":"<b>"}`)

	got, err := jsonToYAML(body)
	if err != nil {
		t.Fatalf("jsonToYAML: %v", err)
	}
	want := `zeta: 1
alpha:
  text: |
    a
    b
  empty: ""
  list:
    - true
    - null
    - 2.5
  none: []
looksNumeric: "123"
looksBool: "yes"
base60: "1:20"
valueKey: "="
nel: "a\Nb"
lineSeparator: "c\Ld"
big: 12345678901234567890
small: 1.0e-07
large: 1.5e+21
html: <b>
`
	if string(got) != want {
		t.Fatalf("yaml =\n%s\nwant\n%s", got, want)
	}

	var fromJSON, fromYAML any
	if err := json.Unmarshal(body, &fromJSON); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if err := yaml.Unmarshal(got, &fromYAML); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}
	if !reflect.DeepEqual(normalizeNumbers(fromJSON), normalizeNumbers(fromYAML)) {
		t.Fatalf("decoded yaml %#v != decoded json %#v", fromYAML, fromJSON)
	}
}

// normalizeNumbers turns every number into a float64, as encoding/json
// decodes them, so values decoded by yaml.v3 compare equal.
func normalizeNumbers(value any) any {
	switch typed := value.(type) {
	case int:
		return float64(typed)
	case uint64:
		return float64(typed)
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizeNumbers(item)
		}
	case []any:
		for index, item := range typed {
			typed[index] = normalizeNumbers(item)
		}
	}
	return value
}
