// Package wasmplugin loads and runs WASM plugins: WebAssembly modules,
// listed by the plugins_wasm input, that build a plugin result from the
// envelope the json output writes and render it as a card section and,
// optionally, as markdown. docs/wasm-plugins.md documents the
// interface a module implements.
//
// Modules run under wazero with WASI preview 1, without a filesystem,
// environment, arguments or network. Each call instantiates the module
// afresh, so a call sees no state left by another.
package wasmplugin

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"

	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/wasm"
)

// InputKey is the input that lists the WASM plugin modules to load.
const InputKey = "plugins_wasm"

// NetworkInputKey is the input that allows the modules' requests to the
// hosts their manifests declare. Without it every request is refused.
const NetworkInputKey = "plugins_wasm_network"

// PrivateInputKey is the input that gives the modules that declare no
// hosts the data of private repositories. Without it every module gets
// the public-only envelope and only its own inputs.
const PrivateInputKey = "plugins_wasm_private"

// Exports a module provides. ExportRenderMarkdown is optional; the
// others are required.
const (
	ExportManifest       = "manifest"
	ExportAlloc          = "alloc"
	ExportBuild          = "build"
	ExportRenderSVG      = "render_svg"
	ExportRenderMarkdown = "render_markdown"
	// exportInitialize is the WASI reactor initializer, run when the
	// module is instantiated.
	exportInitialize = "_initialize"
	// exportMemory is the linear memory the host reads and writes, as
	// WASI requires a module to export it.
	exportMemory = "memory"
)

// HostModule is the import module of the functions the host gives a
// WASM plugin besides WASI.
const HostModule = "metrics"

const (
	// maxModuleBytes caps the size of a module file.
	maxModuleBytes = 64 << 20
	// memoryLimitPages caps a module's linear memory at 256 MiB.
	memoryLimitPages = 4096
	// callTimeout bounds one call into a module, instantiation included.
	callTimeout = 30 * time.Second
	// networkBuildTimeout bounds the build of a module that declares
	// hosts, as its requests take time.
	networkBuildTimeout = 120 * time.Second
	// maxOutputBytes caps what one call may return.
	maxOutputBytes = 8 << 20
	// maxStderrBytes caps how much of a module's stderr is logged.
	maxStderrBytes = 64 << 10
)

var (
	// slugPattern is the form a WASM plugin's slug must have.
	slugPattern = regexp.MustCompile(`^[a-z]+$`)
	// digestPattern is the form of a pinned SHA-256 digest.
	digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// pinPrefix starts the optional suffix of a plugins_wasm entry that
// pins the module's SHA-256 digest: path#sha256=<64 hex digits>.
const pinPrefix = "#sha256="

// Paths returns the module entries the plugins_wasm input lists: a
// path, optionally followed by a #sha256= pin.
func Paths(inputs map[string]any) []string {
	return pluginutil.ReadCSV(inputs, InputKey)
}

// splitEntry splits a plugins_wasm entry into its path and its pinned
// SHA-256 digest, which is empty when the entry has no pin.
func splitEntry(entry string) (path, digest string, err error) {
	path, fragment, found := strings.Cut(entry, "#")
	if !found {
		return entry, "", nil
	}
	digest, ok := strings.CutPrefix("#"+fragment, pinPrefix)
	if !ok || !digestPattern.MatchString(digest) {
		return "", "", fmt.Errorf("wasm plugin %s: a pin must be %s followed by 64 lowercase hex digits", entry, pinPrefix)
	}
	return path, digest, nil
}

// SlugFromPath returns the slug of the module of a plugins_wasm entry:
// its file name without the .wasm extension, which must be lowercase
// ASCII letters.
func SlugFromPath(entry string) (string, error) {
	path, _, err := splitEntry(entry)
	if err != nil {
		return "", err
	}
	base := filepath.Base(path)
	slug, ok := strings.CutSuffix(base, ".wasm")
	if !ok {
		return "", fmt.Errorf("wasm plugin %s: file name must end in .wasm", path)
	}
	if !slugPattern.MatchString(slug) {
		return "", fmt.Errorf("wasm plugin %s: slug %q must be lowercase letters a-z only", path, slug)
	}
	return slug, nil
}

// runtime is the process-wide wazero runtime every module is compiled
// in. It is never closed: results keep their modules for rendering
// after the plugin stage, until the process exits.
var runtime = sync.OnceValues(func() (wazero.Runtime, error) {
	ctx := context.Background()
	cfg := wazero.NewRuntimeConfig().
		WithCloseOnContextDone(true).
		WithMemoryLimitPages(memoryLimitPages).
		WithCompilationCache(wasm.CompilationCache())
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return nil, fmt.Errorf("wasm: instantiate WASI: %w", err)
	}
	if err := instantiateHostModule(ctx, rt); err != nil {
		return nil, err
	}
	return rt, nil
})

// Module is a compiled WASM plugin.
type Module struct {
	// Slug is the plugin's name: plugin_<Slug> enables it and its
	// result is stored under it.
	Slug     string
	compiled wazero.CompiledModule
	manifest Manifest
	digest   string
	markdown bool
	logger   *slog.Logger
}

// Manifest is what a module's manifest export declares.
type Manifest struct {
	// Description is a one-line summary of the plugin.
	Description string `json:"description"`
	// Hosts are the hostnames the module's build may send HTTPS GET
	// requests to. Enabling the plugin grants access to exactly these.
	Hosts []string `json:"hosts"`
}

// PublicOnly reports whether the module gets no private repository
// data: the public-only envelope and only its own inputs. A module that
// declares hosts always does, as it could send the data to them; one
// that declares none does unless allowPrivate is set.
func (m *Module) PublicOnly(allowPrivate bool) bool {
	return len(m.manifest.Hosts) > 0 || !allowPrivate
}

// Manifest returns a copy of what the module's manifest declared.
func (m *Module) Manifest() Manifest {
	return Manifest{Description: m.manifest.Description, Hosts: slices.Clone(m.manifest.Hosts)}
}

// Load reads and compiles the module of a plugins_wasm entry, checking
// that it has the exports the interface requires with the signatures
// it requires. When the entry pins a SHA-256 digest, a file with any
// other digest is refused before it is compiled.
func Load(ctx context.Context, entry string, logger *slog.Logger) (*Module, error) {
	slug, err := SlugFromPath(entry)
	if err != nil {
		return nil, err
	}
	path, pinned, err := splitEntry(entry)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("wasm plugin %s: %w", slug, err)
	}
	if info.Size() > maxModuleBytes {
		return nil, fmt.Errorf("wasm plugin %s: %s is %d bytes, over the %d byte limit", slug, path, info.Size(), maxModuleBytes)
	}
	code, err := os.ReadFile(path) // #nosec G304 -- the path is a plugins_wasm input the workflow chose.
	if err != nil {
		return nil, fmt.Errorf("wasm plugin %s: %w", slug, err)
	}
	if pinned != "" {
		if actual := digestOf(code); actual != pinned {
			return nil, fmt.Errorf("wasm plugin %s: %s has SHA-256 %s, not the pinned %s", slug, path, actual, pinned)
		}
	}
	return Compile(ctx, slug, code, logger)
}

// digestOf is the lowercase hex SHA-256 digest of code.
func digestOf(code []byte) string {
	sum := sha256.Sum256(code)
	return hex.EncodeToString(sum[:])
}

// Compile compiles code as the module of the plugin slug, as Load does
// for the contents of a file.
func Compile(ctx context.Context, slug string, code []byte, logger *slog.Logger) (*Module, error) {
	if !slugPattern.MatchString(slug) {
		return nil, fmt.Errorf("wasm plugin: slug %q must be lowercase letters a-z only", slug)
	}
	if logger == nil {
		logger = slog.Default()
	}
	rt, err := runtime()
	if err != nil {
		return nil, err
	}
	compiled, err := rt.CompileModule(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("wasm plugin %s: compile: %w", slug, err)
	}
	if err := checkImports(compiled); err != nil {
		_ = compiled.Close(ctx)
		return nil, fmt.Errorf("wasm plugin %s: %w", slug, err)
	}
	if _, ok := compiled.ExportedMemories()[exportMemory]; !ok {
		_ = compiled.Close(ctx)
		return nil, fmt.Errorf("wasm plugin %s: missing exported memory %q", slug, exportMemory)
	}
	exports := compiled.ExportedFunctions()
	required := map[string]signature{
		ExportManifest:  {results: []api.ValueType{api.ValueTypeI64}},
		ExportAlloc:     {params: []api.ValueType{api.ValueTypeI32}, results: []api.ValueType{api.ValueTypeI32}},
		ExportBuild:     callSignature,
		ExportRenderSVG: callSignature,
	}
	for name, want := range required {
		if err := want.check(exports, name); err != nil {
			_ = compiled.Close(ctx)
			return nil, fmt.Errorf("wasm plugin %s: %w", slug, err)
		}
	}
	module := &Module{Slug: slug, compiled: compiled, digest: digestOf(code), logger: logger}
	if _, ok := exports[ExportRenderMarkdown]; ok {
		if err := callSignature.check(exports, ExportRenderMarkdown); err != nil {
			_ = compiled.Close(ctx)
			return nil, fmt.Errorf("wasm plugin %s: %w", slug, err)
		}
		module.markdown = true
	}
	if err := module.readManifest(ctx); err != nil {
		_ = compiled.Close(ctx)
		return nil, err
	}
	return module, nil
}

// readManifest calls the manifest export and checks what it declares.
func (m *Module) readManifest(ctx context.Context) error {
	raw, err := m.call(ctx, ExportManifest, nil, newSession(m, nil))
	if err != nil {
		return fmt.Errorf("wasm plugin %s: %w", m.Slug, err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("wasm plugin %s: manifest is not JSON: %w", m.Slug, err)
	}
	if len(manifest.Hosts) > maxHosts {
		return fmt.Errorf("wasm plugin %s: manifest declares %d hosts, over the limit of %d", m.Slug, len(manifest.Hosts), maxHosts)
	}
	for _, host := range manifest.Hosts {
		if !validHost(host) {
			return fmt.Errorf("wasm plugin %s: manifest host %q is not a lowercase DNS hostname", m.Slug, host)
		}
	}
	slices.Sort(manifest.Hosts)
	manifest.Hosts = slices.Compact(manifest.Hosts)
	m.manifest = manifest
	return nil
}

// signature is the parameter and result types an export must have.
type signature struct {
	params  []api.ValueType
	results []api.ValueType
}

// callSignature is the signature of build, render_svg and
// render_markdown: an input pointer and length, and the output pointer
// and length packed into one i64.
var callSignature = signature{
	params:  []api.ValueType{api.ValueTypeI32, api.ValueTypeI32},
	results: []api.ValueType{api.ValueTypeI64},
}

// check reports an error unless exports has a function name of this
// signature.
func (want signature) check(exports map[string]api.FunctionDefinition, name string) error {
	def, ok := exports[name]
	if !ok {
		return fmt.Errorf("missing export %q", name)
	}
	if !bytes.Equal(def.ParamTypes(), want.params) || !bytes.Equal(def.ResultTypes(), want.results) {
		return fmt.Errorf("export %q has signature %v -> %v, want %v -> %v",
			name, typeNames(def.ParamTypes()), typeNames(def.ResultTypes()), typeNames(want.params), typeNames(want.results))
	}
	return nil
}

// typeNames spells value types as the WebAssembly text format does.
func typeNames(types []api.ValueType) []string {
	names := make([]string, len(types))
	for i, valueType := range types {
		names[i] = api.ValueTypeName(valueType)
	}
	return names
}

// HasMarkdown reports whether the module exports render_markdown.
func (m *Module) HasMarkdown() bool { return m.markdown }

// Info is what a module declares and exports, for inspecting a module
// before enabling it.
type Info struct {
	Slug     string   `json:"slug"`
	Manifest Manifest `json:"manifest"`
	Markdown bool     `json:"markdown"`
	// SHA256 is the module's digest, as a plugins_wasm pin gives it.
	SHA256 string `json:"sha256"`
}

// Info returns what the module declares and exports.
func (m *Module) Info() Info {
	return Info{Slug: m.Slug, Manifest: m.Manifest(), Markdown: m.markdown, SHA256: m.digest}
}

// call instantiates the module, copies input into its memory through
// alloc, calls export and returns a copy of the output it points at.
// The manifest export takes no input. session holds the call's network
// access and responses for the host functions. The module's stderr is
// logged at Debug.
func (m *Module) call(ctx context.Context, export string, input []byte, session *callSession) ([]byte, error) {
	rt, err := runtime()
	if err != nil {
		return nil, err
	}
	timeout := callTimeout
	if session.network != nil && len(m.manifest.Hosts) > 0 {
		timeout = networkBuildTimeout
	}
	ctx, cancel := context.WithTimeout(withSession(ctx, session), timeout)
	defer cancel()

	stderr := &limitedBuffer{limit: maxStderrBytes}
	cfg := wazero.NewModuleConfig().
		WithName("").
		WithStartFunctions(exportInitialize).
		WithRandSource(rand.Reader).
		WithSysWalltime().
		WithSysNanotime().
		WithSysNanosleep().
		WithStdout(stderr).
		WithStderr(stderr)
	instance, err := rt.InstantiateModule(ctx, m.compiled, cfg)
	defer func() {
		if stderr.Len() > 0 {
			m.logger.Debug("wasm plugin output", "plugin", m.Slug, "export", export, "output", stderr.String())
		}
	}()
	if err != nil {
		return nil, fmt.Errorf("instantiate: %w", err)
	}
	defer func() { _ = instance.Close(context.Background()) }()

	var returned []uint64
	if export == ExportManifest {
		returned, err = instance.ExportedFunction(export).Call(ctx)
	} else {
		returned, err = m.callWithInput(ctx, instance, export, input)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", export, err)
	}
	outputPtr, outputLen := uint32(returned[0]>>32), uint32(returned[0]) // #nosec G115 -- unpacking two u32 halves.
	if outputLen > maxOutputBytes {
		return nil, fmt.Errorf("%s returned %d bytes, over the %d byte limit", export, outputLen, maxOutputBytes)
	}
	output, ok := instance.Memory().Read(outputPtr, outputLen)
	if !ok {
		return nil, fmt.Errorf("%s returned %d bytes at %d, outside its memory", export, outputLen, outputPtr)
	}
	return bytes.Clone(output), nil
}

// callWithInput copies input into instance's memory through alloc and
// calls export with its address and length.
func (m *Module) callWithInput(ctx context.Context, instance api.Module, export string, input []byte) ([]uint64, error) {
	inputPtr := uint32(0)
	if len(input) > 0 {
		allocated, allocErr := instance.ExportedFunction(ExportAlloc).Call(ctx, uint64(len(input)))
		if allocErr != nil {
			return nil, fmt.Errorf("%s: %w", ExportAlloc, allocErr)
		}
		inputPtr = uint32(allocated[0]) // #nosec G115 -- alloc returns an i32.
		if !instance.Memory().Write(inputPtr, input) {
			return nil, fmt.Errorf("%s returned %d, which cannot hold %d bytes", ExportAlloc, inputPtr, len(input))
		}
	}
	return instance.ExportedFunction(export).Call(ctx, uint64(inputPtr), uint64(len(input)))
}

// callJSON marshals input, calls export with it and unmarshals its
// output into output, which must have an Error field the guest sets on
// failure.
func (m *Module) callJSON(
	ctx context.Context, export string, input any, output interface{ guestError() string }, session *callSession,
) error {
	encoded, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("wasm plugin %s: encode %s input: %w", m.Slug, export, err)
	}
	raw, err := m.call(ctx, export, encoded, session)
	if err != nil {
		return fmt.Errorf("wasm plugin %s: %w", m.Slug, err)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return fmt.Errorf("wasm plugin %s: %s output is not JSON: %w", m.Slug, export, err)
	}
	if msg := output.guestError(); msg != "" {
		return fmt.Errorf("wasm plugin %s: %s: %w", m.Slug, export, errors.New(msg))
	}
	return nil
}

// limitedBuffer keeps the first limit bytes written to it and drops
// the rest.
type limitedBuffer struct {
	bytes.Buffer
	limit int
}

// Write implements io.Writer. It reports every byte written so the
// module never sees a short write.
func (lb *limitedBuffer) Write(chunk []byte) (int, error) {
	if room := lb.limit - lb.Len(); room > 0 {
		lb.Buffer.Write(chunk[:min(room, len(chunk))])
	}
	return len(chunk), nil
}

// hostFunctions are the functions of HostModule a module may import.
var hostFunctions = []string{HostTextWidth, HostHTTPGet, HostHTTPRead}

// checkImports reports an error naming a HostModule function the module
// imports that this version does not provide, as a module built for a
// newer version would. WASI imports are left to instantiation.
func checkImports(compiled wazero.CompiledModule) error {
	for _, def := range compiled.ImportedFunctions() {
		moduleName, name, _ := def.Import()
		if moduleName == HostModule && !slices.Contains(hostFunctions, name) {
			return fmt.Errorf("imports %s.%s, which this version of github-metrics does not provide; upgrade it to use this module",
				moduleName, name)
		}
	}
	return nil
}
