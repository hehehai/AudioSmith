// Package neutts manages the standalone audiosmith-neutts helper process
// for Neuphonic's NeuTTS Mini 1 model: binary & data-directory discovery,
// lazy long-lived daemon management with mandatory zero-telemetry
// enforcement, idle reclamation, and a jobs.Executor for tts.synthesize
// with streaming PCM chunks and native word-level timestamps.
package neutts

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// EnvBin overrides the path to the audiosmith-neutts helper binary.
	EnvBin = "AUDIOSMITH_NEUTTS_BIN"
	// BinName is the helper executable's file name.
	BinName = "audiosmith-neutts"
	// DataDirName is the sibling data directory (e.g. OpenJTalk / G2P assets).
	DataDirName = "neutts-data"
)

// Location holds the resolved helper binary and its sibling data directory.
type Location struct {
	Bin     string
	DataDir string
}

// Locate finds the audiosmith-neutts helper binary and its sibling neutts-data
// directory (if present). Search priority for the binary:
//  1. $AUDIOSMITH_NEUTTS_BIN
//  2. <resources>/neutts/audiosmith-neutts (packaged Contents/Resources/neutts/)
//  3. <resources>/<goos>-<goarch>/neutts/audiosmith-neutts (dev resources/darwin-arm64/neutts/)
//  4. App bundle fallback via os.Executable() (../Resources/neutts/audiosmith-neutts)
//  5. Working-directory dev fallback (resources/<goos>-<goarch>/neutts/audiosmith-neutts)
func Locate(resources string) Location {
	bin := Find(resources)
	if bin == "" {
		return Location{}
	}
	return Location{Bin: bin, DataDir: FindDataDir(bin)}
}

// Available reports whether the audiosmith-neutts helper binary can be found.
func Available(resources string) bool {
	return Find(resources) != ""
}

// Find locates the audiosmith-neutts executable and returns its absolute path,
// or "" when no usable file is found.
func Find(resources string) string {
	if p := strings.TrimSpace(os.Getenv(EnvBin)); p != "" {
		return existingFile(p)
	}
	var candidates []string
	plat := runtime.GOOS + "-" + runtime.GOARCH
	if resources != "" {
		candidates = append(candidates,
			filepath.Join(resources, "neutts", BinName),
			filepath.Join(resources, plat, "neutts", BinName),
		)
	}
	inBundle := false
	if exe, err := os.Executable(); err == nil && exe != "" {
		// macOS app bundle: <App>.app/Contents/MacOS/<exe> -> ../Resources/neutts/
		inBundle = isBundleExecutable(exe)
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "Resources", "neutts", BinName),
			filepath.Join(exeDir, "neutts", BinName),
		)
	}
	if !inBundle {
		// Development checkouts run from the repository root or ./app.
		candidates = append(candidates,
			filepath.Join("resources", plat, "neutts", BinName),
			filepath.Join("..", "resources", plat, "neutts", BinName),
		)
	}
	for _, p := range candidates {
		if abs := existingFile(p); abs != "" {
			return abs
		}
	}
	return ""
}

// FindDataDir returns the absolute path to the neutts-data directory beside
// binPath, or "" when no such directory exists.
func FindDataDir(binPath string) string {
	if binPath == "" {
		return ""
	}
	dir := filepath.Join(filepath.Dir(binPath), DataDirName)
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

func isBundleExecutable(exe string) bool {
	if exe == "" {
		return false
	}
	dir := filepath.ToSlash(filepath.Dir(exe))
	return strings.HasSuffix(dir, ".app/Contents/MacOS") || strings.Contains(dir, ".app/Contents/MacOS/")
}

func existingFile(p string) string {
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
