// Package wasm runs WebAssembly modules in-process with wazero: the
// embedded resvg rasterizer (RunResvg), and the compilation cache shared
// by every wazero runtime in the process, this package's and the WASM
// plugins' (internal/wasmplugin).
//
// CompilationCache holds the machine code wazero compiles from a
// module, keyed by the module's bytes, so a module compiled by one
// runtime is reused by every other runtime in the process. It is held
// in memory only: nothing compiled is written to or loaded from disk,
// so compiled code never outlives the process and a cache directory
// cannot inject code. It only saves compile time; a module compiles
// the same way without it.
package wasm

import (
	"sync"

	"github.com/tetratelabs/wazero"
)

// CompilationCache returns the process-wide in-memory compilation
// cache. It is never closed.
var CompilationCache = sync.OnceValue(wazero.NewCompilationCache)
