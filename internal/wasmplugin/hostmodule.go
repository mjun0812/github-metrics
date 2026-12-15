package wasmplugin

import (
	"context"
	"fmt"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/mjun0812/github-metrics/internal/render/fontmetrics"
)

// HostTextWidth is the host function that measures text as the
// built-in partials do: text_width(ptr i32, len i32, size f64, bold
// i32) f64 returns the width in px of the UTF-8 text at ptr, set at
// size px, in the bold face when bold is non-zero. Viewers' fallback
// fonts can run up to ~14% wider than this measurement.
const HostTextWidth = "text_width"

// instantiateHostModule adds the HostModule functions to rt: text
// measurement and the network functions (network.go).
func instantiateHostModule(ctx context.Context, rt wazero.Runtime) error {
	_, err := rt.NewHostModuleBuilder(HostModule).
		NewFunctionBuilder().
		WithFunc(textWidth).
		Export(HostTextWidth).
		NewFunctionBuilder().
		WithFunc(httpGet).
		Export(HostHTTPGet).
		NewFunctionBuilder().
		WithFunc(httpRead).
		Export(HostHTTPRead).
		Instantiate(ctx)
	if err != nil {
		return fmt.Errorf("wasm: instantiate host module: %w", err)
	}
	return nil
}

// maxMeasuredBytes caps the text text_width measures: far more than a
// card's width holds, so measuring stays quick.
const maxMeasuredBytes = 64 << 10

// textWidth implements HostTextWidth. Text outside the module's memory,
// or longer than maxMeasuredBytes, measures 0.
func textWidth(_ context.Context, module api.Module, ptr, length uint32, size float64, bold uint32) float64 {
	if length > maxMeasuredBytes {
		return 0
	}
	text, ok := module.Memory().Read(ptr, length)
	if !ok {
		return 0
	}
	weight := fontmetrics.Regular
	if bold != 0 {
		weight = fontmetrics.Bold
	}
	return fontmetrics.WidthWeight(string(text), size, weight)
}
