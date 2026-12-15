//go:build wasip1

package guest

import "unsafe"

// inputBuffer holds the input alloc handed out until the call that
// reads it, and outputBuffer the output of the last call until the
// host has copied it.
var inputBuffer, outputBuffer []byte

// alloc returns the address of size bytes the host writes a call's
// input into.
//
//go:wasmexport alloc
func alloc(size uint32) uint32 {
	inputBuffer = make([]byte, size)
	if size == 0 {
		return 0
	}
	return address(inputBuffer)
}

//go:wasmexport manifest
func manifestExport() uint64 {
	return respond(HandleManifest())
}

//go:wasmexport build
func build(ptr, length uint32) uint64 {
	return respond(HandleBuild(input(ptr, length)))
}

//go:wasmexport render_svg
func renderSVG(ptr, length uint32) uint64 {
	return respond(HandleRenderSVG(input(ptr, length)))
}

//go:wasmexport render_markdown
func renderMarkdown(ptr, length uint32) uint64 {
	return respond(HandleRenderMarkdown(input(ptr, length)))
}

// input returns the length bytes at ptr: the buffer alloc handed out,
// or nil when ptr and length do not describe it.
func input(ptr, length uint32) []byte {
	if length == 0 || uint64(length) > uint64(len(inputBuffer)) || ptr != address(inputBuffer) {
		return nil
	}
	return inputBuffer[:length]
}

// respond keeps output alive and packs its address and length into the
// i64 a call returns: the address in the high 32 bits.
func respond(output []byte) uint64 {
	outputBuffer = output
	if len(output) == 0 {
		return 0
	}
	return uint64(address(outputBuffer))<<32 | uint64(len(output))
}

// address returns the linear-memory address of buf's first byte, which
// must exist. wasm32 addresses fit in 32 bits.
func address(buf []byte) uint32 {
	return uint32(uintptr(unsafe.Pointer(&buf[0]))) // #nosec G103 G115 -- the host reads and writes the module's 32-bit memory by address.
}

//go:wasmimport metrics text_width
func hostTextWidth(ptr, length uint32, size float64, bold uint32) float64

// textWidth asks the host to measure text.
func textWidth(text string, size float64, bold bool) float64 {
	data := []byte(text)
	weight := uint32(0)
	if bold {
		weight = 1
	}
	return hostTextWidth(address(data), uint32(len(data)), size, weight) // #nosec G115 -- a wasm32 slice is under 4 GiB.
}

//go:wasmimport metrics http_get
func hostHTTPGet(reqPtr, reqLen uint32) uint64

//go:wasmimport metrics http_read
func hostHTTPRead(handle, dstPtr, dstLen uint32) int32

// roundTrip passes request to the host and returns its response.
func roundTrip(request []byte) ([]byte, error) {
	packed := hostHTTPGet(address(request), uint32(len(request))) // #nosec G115 -- a wasm32 slice is under 4 GiB.
	handle, length := uint32(packed>>32), uint32(packed)
	if handle == 0 {
		return nil, errNoNetwork
	}
	response := make([]byte, max(length, 1))
	if read := hostHTTPRead(handle, address(response), length); read < 0 {
		return nil, errNoNetwork
	}
	return response[:length], nil
}
