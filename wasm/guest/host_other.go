//go:build !wasip1

package guest

import (
	"encoding/json"
	"unicode/utf8"
)

// averageAdvance approximates a character's width as a fraction of the
// font size, as no host measures text outside a module.
const averageAdvance = 0.55

// textWidth approximates the width of text, for tests of plugin code
// built for the host platform.
func textWidth(text string, size float64, bold bool) float64 {
	width := float64(utf8.RuneCountInString(text)) * size * averageAdvance
	if bold {
		width *= 1.1
	}
	return width
}

// StubHTTP answers HTTPGet outside a module, for tests of plugin code
// built for the host platform: fn gets the URL and returns the status
// and body, or an error. A nil fn makes HTTPGet fail.
func StubHTTP(fn func(url string) (int, string, error)) {
	stubHTTP = fn
}

// stubHTTP is what StubHTTP set.
var stubHTTP func(url string) (int, string, error)

// roundTrip answers request through stubHTTP.
func roundTrip(request []byte) ([]byte, error) {
	if stubHTTP == nil {
		return nil, errNoNetwork
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(request, &req); err != nil {
		return nil, err
	}
	status, body, err := stubHTTP(req.URL)
	response := map[string]any{"status": status, "body": []byte(body)}
	if err != nil {
		response["error"] = err.Error()
	}
	return json.Marshal(response)
}
