package wasmplugin

import "testing"

// A module that declares hosts never gets private repository data; one
// that declares none gets it only when plugins_wasm_private allows it.
func TestModule_PublicOnly(t *testing.T) {
	t.Parallel()
	offline := &Module{}
	networked := &Module{manifest: Manifest{Hosts: []string{"api.example.test"}}}
	for _, tc := range []struct {
		name         string
		module       *Module
		allowPrivate bool
		want         bool
	}{
		{"offline, private not allowed", offline, false, true},
		{"offline, private allowed", offline, true, false},
		{"networked, private not allowed", networked, false, true},
		{"networked, private allowed", networked, true, true},
	} {
		if got := tc.module.PublicOnly(tc.allowPrivate); got != tc.want {
			t.Errorf("%s: PublicOnly = %v, want %v", tc.name, got, tc.want)
		}
	}
}
