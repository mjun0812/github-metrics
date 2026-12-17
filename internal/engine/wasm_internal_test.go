package engine

import (
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

// WASM plugins reach the network only when the workflow sets
// plugins_wasm_network, and never on mocked data or a mocked token.
func TestWASMNetworkDisabled(t *testing.T) {
	t.Parallel()
	mocked, err := githubapi.NewREST(config.NewToken("MOCKED_TOKEN"), "", httpx.Options{})
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	network := map[string]any{"plugins_wasm_network": "yes"}
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		deps   Deps
		want   string
	}{
		{"unset", map[string]any{}, Deps{}, "plugins_wasm_network is not set"},
		{"off", map[string]any{"plugins_wasm_network": "no"}, Deps{}, "plugins_wasm_network is not set"},
		{"on", network, Deps{}, ""},
		{"mocked data", map[string]any{"plugins_wasm_network": true, "use_mocked_data": "yes"}, Deps{}, "the run uses mocked data"},
		{"mocked token", network, Deps{REST: mocked}, "the run uses mocked data"},
	} {
		if got := wasmNetworkDisabled(tc.inputs, tc.deps); got != tc.want {
			t.Errorf("%s: wasmNetworkDisabled = %q, want %q", tc.name, got, tc.want)
		}
	}
}
