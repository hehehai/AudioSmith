package scripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Smoke-test the release path without a network, Mac, certificate or model.
func TestMusicStaging(t *testing.T) {
	needTools(t)
	const clean = `#!/bin/bash
set -eu
if env | grep -Eq '^(MACOS_|APPLE_|MYGO_|NOTARY_|ACTNOW_|GH_TOKEN=)'; then exit 92; fi
[[ "$CI" == true ]]
`
	root := fakeRoot(t, []string{"build-music-resources.sh"}, map[string]string{
		"bin/uname": "#!/bin/sh\nif [ \"$1\" = -s ]; then echo Darwin; else echo arm64; fi\n",
		"bin/curl": clean + `
# Retrieve the expected digest from the script instead of making requests.
while [[ "$1" != https:* ]]; do shift; done
awk -v url="$1" '$1==url {print hash} $1=="extract" {hash=$2}' scripts/build-music-resources.sh > "$3"
`,
		"bin/shasum": "#!/bin/sh\ncat \"$3\"\n",
		"bin/tar": `#!/bin/bash
set -eu
while [[ $1 != -C ]]; do shift; done
echo license > "$2/LICENSE.openssl-3.txt"
`,
		"scripts/build-music-engine.sh": clean + `
[[ "$1" == Release && -d "$MUSIC_ENGINE_SRC/ggml" ]]
mkdir "$2"
for name in ace-lm ace-synth; do
  printf '#!/bin/sh\necho "Usage: --models <dir>"\nexit 1\n' > "$2/$name"
  chmod +x "$2/$name"
done
`,
		"scripts/build-flash-runtime.sh": clean + `
[[ $FLASH_ARTIFACTS == cache && ! -e "$1" ]]
mkdir -p "$1/bin"
printf '#!/bin/sh\nexit 0\n' > "$1/bin/python3.12"
chmod +x "$1/bin/python3.12"
`,
		"resources/darwin-arm64/flash-runtime/stale": "old",
		"resources/darwin-arm64/engine/keep":         "engine",
	})
	env := []string{"PATH=" + root + "/bin:" + os.Getenv("PATH"), "CI=true", "FLASH_ARTIFACTS=cache",
		"MACOS_CERTIFICATE=fake", "MACOS_SIGNING_IDENTITY=fake", "APPLE_APP_PASSWORD=fake", "NOTARY_PROFILE=fake",
		"MYGO_UPDATER_PRIVATE_KEY=fake", "ACTNOW_INGEST_TOKEN=fake", "GH_TOKEN=fake"}
	if out, stderr, err := run(t, root, env, "bash", "scripts/build-music-resources.sh"); err != nil {
		t.Fatalf("%v: %s%s", err, out, stderr)
	}
	for _, name := range []string{"engine/keep", "music/ace-lm", "music/ace-synth", "flash-runtime/bin/python3.12", "flash-runtime/NOTICES.txt", "flash-runtime/python-licenses/LICENSE.openssl-3.txt"} {
		if _, err := os.Stat(filepath.Join(root, "resources/darwin-arm64", name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "resources/darwin-arm64/flash-runtime/stale")); !os.IsNotExist(err) {
		t.Fatal("reused old runtime files")
	}
	if err := os.WriteFile(filepath.Join(root, "bin/shasum"), []byte("#!/bin/sh\necho corrupt\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := run(t, root, env, "bash", "scripts/build-music-resources.sh"); err == nil || !strings.Contains(stderr, "Bad checksum") {
		t.Fatalf("bad archive should stop the build: %v: %s", err, stderr)
	}
}

func TestVerifyMusicResources(t *testing.T) {
	needTools(t)
	const resources = "build/darwin-arm64/AudioSmith.app/Contents/Resources/"
	files := map[string]string{
		"mygo.json":                testConfig,
		"scripts/build-flash.lock": "hash https://example.invalid/example-1.0-py3-none-any.whl\n",
		"build/darwin-arm64/AudioSmith-0.4.0-beta.5-arm64.dmg": "disk image",
		resources + "engine/audiosmith-engine":                 "Swift",
		"bin/lipo": `#!/bin/sh
[ "$2 $3" = "-verify_arch arm64" ]
`,
		"bin/otool": `#!/bin/sh
echo "$2:"
if [ -f external ] && [ "${2##*/}" = ace-synth ]; then echo /opt/homebrew/lib/libomp.dylib; fi
`,
		"bin/codesign": `#!/bin/bash
case "$1" in
  --verify) exit 0 ;;
  -d) echo 'com.apple.security.device.audio-input'; exit 0 ;;
  -dvv) ;;
  *) exit 2 ;;
esac
if [[ ! -e signed || ( -e mixed && "$2" == *.so ) ]]; then echo Signature=adhoc; exit 0; fi
echo 'Authority=Developer ID Application: Test (TEAM)'
if [[ -e badneutts_team && "${2##*/}" == audiosmith-neutts ]]; then
  echo TeamIdentifier=OTHER
else
  echo TeamIdentifier=TEAM
fi
echo 'flags=0x10000(runtime)'
if [[ ! -e missingstamp || "$2" != *.dylib ]]; then echo Timestamp=now; fi
`,
	}
	for _, name := range []string{"music/ace-lm", "music/ace-synth", "music/NOTICES.txt", "flash-runtime/NOTICES.txt",
		"flash-runtime/ACE-Music-LICENSE.txt", "flash-runtime/python-licenses/LICENSE.openssl-3.txt", "flash-runtime/bin/python3.12",
		"flash-runtime/worker.py", "flash-runtime/lib/python3.12/LICENSE.txt", "flash-runtime/lib/libpython3.12.dylib",
		"flash-runtime/packages/acemusic/lm/flash_loop.py", "flash-runtime/packages/mlx/core.cpython-312-darwin.so",
		"flash-runtime/packages/mlx/lib/libmlx.dylib", "flash-runtime/packages/mlx/lib/mlx.metallib",
		"flash-runtime/packages/example-1.0.dist-info/METADATA"} {
		files[resources+name] = "#!/bin/sh\nexit 99\n" // verifier must never launch these
		files["resources/darwin-arm64/"+name] = "staged"
	}
	for _, name := range []string{
		"neutts/audiosmith-neutts",
		"neutts/neutts-data/base/acronyms.txt",
		"neutts/neutts-data/english/acronyms.txt",
		"neutts/neutts-data/zh_g2p.bin",
		"neutts/LICENSE",
		"neutts/THIRD_PARTY_NOTICES.md",
		"neutts/licenses/upstream.txt",
		"neutts/MODIFICATIONS.txt",
	} {
		files[resources+name] = "#!/bin/sh\nexit 99\n"
	}
	root := fakeRoot(t, []string{"verify-release.sh", "verify-music-resources.py"}, files)
	verify := func(wantErr string, args ...string) {
		t.Helper()
		out, stderr, err := run(t, root, []string{"PATH=" + root + "/bin:" + os.Getenv("PATH")}, "bash", append([]string{"scripts/verify-release.sh"}, args...)...)
		if (err != nil) != (wantErr != "") || !strings.Contains(stderr, wantErr) {
			t.Fatalf("want %q, got %v: %s%s", wantErr, err, out, stderr)
		}
	}
	flag := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(name string) {
		t.Helper()
		if err := os.Remove(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	verify("", "--music")
	verify("signed ad hoc", "--release")
	flag("signed")
	verify("", "--music")
	for name, failure := range map[string]string{"mixed": "hardened Developer ID", "missingstamp": "hardened Developer ID", "external": "libomp.dylib"} {
		flag(name)
		verify(failure, "--music")
		remove(name)
	}

	// NeuTTS gates: TeamIdentifier mismatch (--release), telemetry string (anti-SIGPIPE),
	// unexpected symlink, missing Japanese dictionary, and missing binary (--music).
	flag("badneutts_team")
	verify("TeamIdentifier (OTHER) does not match app (TEAM)", "--release")
	remove("badneutts_team")

	neuttsBin := filepath.Join(root, resources+"neutts/audiosmith-neutts")
	origBin, err := os.ReadFile(neuttsBin)
	if err != nil {
		t.Fatal(err)
	}
	// Embed a forbidden telemetry string followed by 512 KiB of printable text so
	// any SIGPIPE-vulnerable `strings | grep -q` pipeline would falsely pass.
	poison := append([]byte("https://abc.supabase.co/rest/v1\n"), []byte(strings.Repeat("padding-line-0123456789\n", 24000))...)
	if err := os.WriteFile(neuttsBin, poison, 0o755); err != nil {
		t.Fatal(err)
	}
	verify("forbidden telemetry strings", "--music")
	if err := os.WriteFile(neuttsBin, origBin, 0o755); err != nil {
		t.Fatal(err)
	}

	badLink := filepath.Join(root, resources+"neutts/evil-link")
	if err := os.Symlink(neuttsBin, badLink); err != nil {
		t.Fatal(err)
	}
	verify("unexpected symlink", "--music")
	remove(resources + "neutts/evil-link")

	remove(resources + "neutts/neutts-data/zh_g2p.bin")
	verify("missing or incomplete Contents/Resources/neutts/neutts-data/", "--music")
	if err := os.WriteFile(filepath.Join(root, resources+"neutts/neutts-data/zh_g2p.bin"), []byte("g2p"), 0o644); err != nil {
		t.Fatal(err)
	}

	remove(resources + "neutts/audiosmith-neutts")
	verify("no Contents/Resources/neutts/audiosmith-neutts", "--music")
	if err := os.WriteFile(neuttsBin, origBin, 0o755); err != nil {
		t.Fatal(err)
	}

	remove(resources + "flash-runtime/packages/mlx/lib/mlx.metallib")
	verify("mlx.metallib", "--music")
	verify("mlx.metallib", "--release")
	verify("") // a non-music development build can still be checked
}
