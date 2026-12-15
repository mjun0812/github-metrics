package guest

import (
	"encoding/json"
	"errors"
	"fmt"
)

// errNoNetwork is reported when the host gave no response.
var errNoNetwork = errors.New("guest: the host gave no network response")

// Response is the response to an HTTPGet request.
type Response struct {
	Status int
	Body   []byte
}

// OK reports whether the status is 2xx.
func (r *Response) OK() bool { return r.Status >= 200 && r.Status < 300 }

// HTTPGet sends a GET request for url, with Accept set to accept or,
// when empty, application/json. The host sends it only during Build,
// only over https and only to a host the manifest declares (Hosts);
// otherwise it reports an error. Any status comes back as a Response:
// a 429 or 5xx is the plugin's to handle, as the host does not retry.
func HTTPGet(url, accept string) (*Response, error) {
	request, err := json.Marshal(map[string]string{"url": url, "accept": accept})
	if err != nil {
		return nil, fmt.Errorf("guest: encode request: %w", err)
	}
	raw, err := roundTrip(request)
	if err != nil {
		return nil, err
	}
	var response struct {
		Status int    `json:"status"`
		Body   []byte `json:"body"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("guest: decode response: %w", err)
	}
	if response.Error != "" {
		return nil, fmt.Errorf("guest: GET: %s", response.Error)
	}
	return &Response{Status: response.Status, Body: response.Body}, nil
}
