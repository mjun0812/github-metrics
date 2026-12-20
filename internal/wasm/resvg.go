// RunResvg runs the resvg command-line program, compiled to WebAssembly
// (wasm32-wasip1), inside the current process. It needs no resvg binary,
// no cgo and no Rust toolchain at run time.
//
// The module is built by scripts/build-resvg-wasm.sh (`mise run
// resvg-wasm`) into the gitignored resvg/ directory and embedded from
// there, together with NOTICES.txt, the license texts of the crates
// compiled into the module, so the binary carries them too. A binary
// built without the module (plain `go build`, or `go install` from the
// module proxy) still compiles: ResvgAvailable reports false and callers
// fall back to an external resvg binary.
//
// Each RunResvg call is one resvg invocation, like a subprocess: arguments, stdin
// and stdout behave as they do for the native program, and the program
// sees only the directories it is given as Mounts, read-only.

package wasm

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

// The resvg/* pattern also matches the committed resvg/.gitkeep, so the
// directive compiles before the module has been built.
//
//go:embed resvg/*
var wasmFS embed.FS

const (
	modulePath  = "resvg/resvg.wasm"
	versionPath = "resvg/VERSION"
)

// ErrResvgNotEmbedded is returned by RunResvg when the binary was built
// without the resvg module.
var ErrResvgNotEmbedded = errors.New("wasm: resvg.wasm was not embedded at build time (build with `mise run build`, which runs scripts/build-resvg-wasm.sh first)")

// ResvgAvailable reports whether the resvg module is embedded.
func ResvgAvailable() bool {
	info, err := fs.Stat(wasmFS, modulePath)
	return err == nil && info.Size() > 0
}

// ResvgVersion returns the embedded resvg version, or "" when the module is
// not embedded.
func ResvgVersion() string {
	raw, err := wasmFS.ReadFile(versionPath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// Mount exposes a directory to resvg, read-only, at GuestDir. Set
// exactly one of FS (an in-memory tree such as an embed.FS) or HostDir
// (a directory on the host).
type Mount struct {
	FS       fs.FS
	HostDir  string
	GuestDir string
}

// ExitError reports a resvg run that exited with a non-zero status.
type ExitError struct {
	Code   uint32
	Stderr string
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("resvg exited with status %d: %s", e.Code, e.Stderr)
}

// engine holds the wazero runtime and the compiled module. Compiling
// takes on the order of a second, so it happens once per process and
// every Run instantiates the compiled module afresh: runs share no
// memory and may proceed concurrently.
type engine struct {
	runtime  wazero.Runtime
	compiled wazero.CompiledModule
}

var (
	engineOnce   sync.Once
	sharedEngine *engine
	engineErr    error
)

func loadEngine() (*engine, error) {
	engineOnce.Do(func() {
		wasmBytes, err := wasmFS.ReadFile(modulePath)
		if err != nil || len(wasmBytes) == 0 {
			engineErr = ErrResvgNotEmbedded
			return
		}
		// The runtime outlives any one caller's context, so it is
		// built on a background context. CloseOnContextDone makes a
		// Run stop when the context passed to that Run is done.
		ctx := context.Background()
		runtime := wazero.NewRuntimeWithConfig(ctx,
			wazero.NewRuntimeConfig().
				WithCloseOnContextDone(true).
				WithCompilationCache(CompilationCache()))
		if _, wasiErr := wasi_snapshot_preview1.Instantiate(ctx, runtime); wasiErr != nil {
			_ = runtime.Close(ctx)
			engineErr = fmt.Errorf("wasm: instantiate WASI: %w", wasiErr)
			return
		}
		compiled, err := runtime.CompileModule(ctx, wasmBytes)
		if err != nil {
			_ = runtime.Close(ctx)
			engineErr = fmt.Errorf("wasm: compile resvg.wasm: %w", err)
			return
		}
		sharedEngine = &engine{runtime: runtime, compiled: compiled}
	})
	return sharedEngine, engineErr
}

// RunResvg executes resvg once with args (not including the program name),
// feeding stdin and returning what it wrote to stdout. A non-zero exit
// status is returned as *ExitError carrying resvg's stderr.
func RunResvg(ctx context.Context, args []string, stdin []byte, mounts []Mount) ([]byte, error) {
	eng, err := loadEngine()
	if err != nil {
		return nil, err
	}

	fsConfig := wazero.NewFSConfig()
	for _, mount := range mounts {
		switch {
		case mount.FS != nil:
			fsConfig = fsConfig.WithFSMount(mount.FS, mount.GuestDir)
		case mount.HostDir != "":
			fsConfig = fsConfig.WithReadOnlyDirMount(mount.HostDir, mount.GuestDir)
		}
	}

	var stdout, stderr bytes.Buffer
	config := wazero.NewModuleConfig().
		// An empty name lets concurrent runs coexist in one runtime.
		WithName("").
		WithArgs(append([]string{"resvg"}, args...)...).
		WithStdin(bytes.NewReader(stdin)).
		WithStdout(&stdout).
		WithStderr(&stderr).
		WithFSConfig(fsConfig)

	mod, err := eng.runtime.InstantiateModule(ctx, eng.compiled, config)
	if mod != nil {
		_ = mod.Close(ctx)
	}
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("wasm: run resvg: %w", ctxErr)
		}
		var exitErr *sys.ExitError
		if !errors.As(err, &exitErr) {
			return nil, fmt.Errorf("wasm: run resvg: %w", err)
		}
		if exitErr.ExitCode() != 0 {
			return nil, &ExitError{Code: exitErr.ExitCode(), Stderr: strings.TrimSpace(stderr.String())}
		}
	}
	return stdout.Bytes(), nil
}
