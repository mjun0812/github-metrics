package render

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/mjun0812/github-metrics/internal/render/fontmetrics"
	"github.com/mjun0812/github-metrics/internal/wasm"
)

// embeddedFontsDir is where the embedded module sees the fonts embedded
// in this binary (Liberation Sans, Serif and Mono, see
// fontmetrics.Files).
// They are always present, so the generic-family mapping resolves even
// on a host with no fonts installed.
const embeddedFontsDir = "/fonts/embedded"

// systemFontsDir prefixes where the embedded module sees each host font
// directory, numbered in systemFontDirs order.
const systemFontsDir = "/fonts/system/"

// needsHostFonts reports whether svg may contain characters the
// embedded Liberation fonts lack. Liberation covers ASCII, so an SVG of
// ASCII bytes with no numeric character references (which can encode
// any character) renders with the embedded fonts alone. Anything else,
// such as CJK, emoji or accented names, needs the host font
// directories.
func needsHostFonts(svg string) bool {
	return !isASCII(svg) || strings.Contains(svg, "&#")
}

func isASCII(text string) bool {
	for index := range len(text) {
		if text[index] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// fontDirMounts returns the font directories for the embedded module:
// the embedded fonts first, then, when withHost is set, every host font
// directory that exists, read-only. The host directories carry the
// fonts the embedded fonts lack, such as CJK and emoji (the Docker
// image installs Noto for these). resvg reads every font in the
// mounted directories on each run, which can take hundreds of
// milliseconds on a desktop with large font collections, so callers
// leave the host directories out when the embedded fonts suffice.
func fontDirMounts(withHost bool) []wasm.Mount {
	var hostDirs []string
	if withHost {
		hostDirs = systemFontDirs()
	}
	mounts := make([]wasm.Mount, 0, len(hostDirs)+1)
	mounts = append(mounts, wasm.Mount{FS: fontmetrics.Files(), GuestDir: embeddedFontsDir})
	for index, dir := range hostDirs {
		mounts = append(mounts, wasm.Mount{
			HostDir:  dir,
			GuestDir: systemFontsDir + strconv.Itoa(index),
		})
	}
	return mounts
}

// systemFontDirs lists the existing host directories among those the
// native resvg searches by default (fontdb's load_system_fonts) for the
// current OS. The list is computed once per process.
var systemFontDirs = sync.OnceValue(listSystemFontDirs)

func listSystemFontDirs() []string {
	home, _ := os.UserHomeDir()
	var candidates []string
	switch runtime.GOOS {
	case "windows":
		candidates = []string{
			filepath.Join(os.Getenv("SYSTEMROOT"), "Fonts"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Windows", "Fonts"),
		}
	case "darwin":
		candidates = []string{
			"/Library/Fonts",
			"/System/Library/Fonts",
			"/Network/Library/Fonts",
			filepath.Join(home, "Library", "Fonts"),
		}
	default:
		dataHome := os.Getenv("XDG_DATA_HOME")
		if dataHome == "" && home != "" {
			dataHome = filepath.Join(home, ".local", "share")
		}
		candidates = []string{
			"/usr/share/fonts",
			"/usr/local/share/fonts",
			filepath.Join(home, ".fonts"),
			filepath.Join(dataHome, "fonts"),
		}
	}

	seen := make(map[string]bool, len(candidates))
	var dirs []string
	for _, dir := range candidates {
		if !filepath.IsAbs(dir) || seen[dir] {
			continue
		}
		seen[dir] = true
		// #nosec G703 -- dir is a fixed OS font location or one derived
		// from the user's own home / XDG environment, and is only stat'ed.
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}
