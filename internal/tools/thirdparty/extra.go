package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// extraComponents is the rest of what the app carries: the native
// libraries of MyGo's plugins (SQLite), RapiDoc and the libraries in its
// bundle, the Solar icons, the two Hugeicons, the voice previews, the
// dictation sounds of official builds, and the standalone audiosmith-neutts
// helper, in that order (each group sorted). Each is listed when the package
// that embeds or invokes it is linked.
func extraComponents(root string, linked map[string]bool) ([]component, error) {
	var out []component
	add := func(cs []component, err error) error {
		out = append(out, cs...)
		return err
	}
	for _, step := range []func() ([]component, error){
		func() ([]component, error) { return pluginLibraries(root, linked) },
		func() ([]component, error) { return rapiDoc(root, linked) },
		func() ([]component, error) { return solarIcons(root, linked) },
		func() ([]component, error) { return hugeicons(root, linked) },
		func() ([]component, error) { return voicePreviews(root, linked) },
		func() ([]component, error) { return galleryVoices(root) },
		func() ([]component, error) { return familySounds(root, linked) },
		func() ([]component, error) { return neuttsHelper(root, linked) },
	} {
		if err := add(step()); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// pluginLibraries are the native libraries MyGo plugins ship in the app's
// resources (their mygo-plugin.json): today SQLite, in the native module
// of MyGo's SQLite plugin (plugins/sqlite/internal/sqlitecore, MyGo 0.9 and
// later), which `mygo build` downloads as MyGo published it.
func pluginLibraries(root string, linked map[string]bool) ([]component, error) {
	const mygo = "github.com/egoist/mygo/"
	var dir string
	var out []component
	for _, pkg := range sortedKeys(linked) {
		rel, ok := strings.CutPrefix(pkg, mygo)
		if !ok {
			continue
		}
		if dir == "" {
			var err error
			if dir, err = moduleDir(root, strings.TrimSuffix(mygo, "/")); err != nil {
				return nil, err
			}
		}
		pkgDir := filepath.Join(dir, filepath.FromSlash(rel))
		data, err := os.ReadFile(filepath.Join(pkgDir, "mygo-plugin.json"))
		if err != nil {
			continue // not a plugin with native libraries
		}
		var plugin struct {
			Libraries []struct {
				Name string `json:"name"`
			} `json:"libraries"`
		}
		if err := json.Unmarshal(data, &plugin); err != nil {
			return nil, fmt.Errorf("%s/mygo-plugin.json: %v", pkg, err)
		}
		for _, lib := range plugin.Libraries {
			if lib.Name != "Sqlitecore" {
				return nil, fmt.Errorf("%s ships the native library %s, which the generator does not know: add it to pluginLibraries (internal/tools/thirdparty/extra.go)", pkg, lib.Name)
			}
			// The amalgamation the library is built from (its Zig build).
			zon, err := os.ReadFile(filepath.Join(pkgDir, "zig", "build.zig.zon"))
			if err != nil {
				return nil, fmt.Errorf("%s: %v", pkg, err)
			}
			m := regexp.MustCompile(`sqlite-amalgamation-(\d)(\d\d)(\d\d)\d\d\.zip`).FindSubmatch(zon)
			if m == nil {
				return nil, fmt.Errorf("%s: no SQLite version in zig/build.zig.zon", pkg)
			}
			minor, _ := strconv.Atoi(string(m[2]))
			patch, _ := strconv.Atoi(string(m[3]))
			body, err := readFile(root, "third_party/licenses/texts/SQLite-blessing.txt")
			if err != nil {
				return nil, err
			}
			out = append(out, component{
				name: "SQLite", version: fmt.Sprintf("%s.%d.%d", m[1], minor, patch), url: "https://sqlite.org/copyright.html", spdx: "blessing",
				notes: []string{"In lib" + lib.Name + ".dylib, which MyGo's SQLite plugin (" + pkg + ", MIT) builds from SQLite's amalgamation and a shim of its own and the app carries in its resources."},
				texts: []text{{name: "Public domain dedication", body: body}},
			})
		}
	}
	return out, nil
}

// moduleDir is where the module path is, as the app's build has it (the
// module cache; a replace's module for MyGo).
func moduleDir(root, path string) (string, error) {
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", path)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), goEnv...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go list -m %s: %v\n%s", path, err, stderr.String())
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		return "", fmt.Errorf("go list -m %s: no directory (go mod download)", path)
	}
	return dir, nil
}

// rapiDoc is the Local API's reference page (internal/api/docs): RapiDoc
// and the libraries its bundle includes (third_party/licenses/rapidoc).
func rapiDoc(root string, linked map[string]bool) ([]component, error) {
	if !linked[mainModule+"/internal/api"] {
		return nil, nil
	}
	js, err := readFile(root, "internal/api/docs/rapidoc-min.js")
	if err != nil {
		return nil, err
	}
	m := regexp.MustCompile(`rapidoc v(\S+)`).FindStringSubmatch(js[:min(len(js), 400)])
	if m == nil {
		return nil, fmt.Errorf("internal/api/docs/rapidoc-min.js: no version in its banner")
	}
	dir := "third_party/licenses/rapidoc"
	pinned, err := readFile(root, dir+"/RAPIDOC-VERSION")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(pinned) != m[1] {
		return nil, fmt.Errorf("RapiDoc is %s but %s has the licences of the libraries in RapiDoc %s's bundle: refresh them (third_party/licenses/README.md)", m[1], dir, strings.TrimSpace(pinned))
	}
	lic, err := readFile(root, "internal/api/docs/RAPIDOC-LICENSE.txt")
	if err != nil {
		return nil, err
	}
	out := []component{{
		name: "RapiDoc", version: m[1], url: "https://github.com/rapi-doc/RapiDoc", spdx: "MIT",
		notes: []string{"The Local API's reference page (internal/api/docs/rapidoc-min.js, unmodified). Its bundle includes the libraries listed right after it."},
		texts: []text{{name: "LICENSE", body: lic}},
	}}
	entries, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		c, err := describedComponent(root, path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		c.notes = append(c.notes, "In RapiDoc's bundle: a dependency of RapiDoc "+m[1]+"; the version is the newest in RapiDoc's range when it was published, as the bundle does not record it.")
		out = append(out, c)
	}
	return out, nil
}

// describedComponent reads a directory of third_party/licenses with a
// COMPONENT file (name, version, url, spdx, note lines) and its licence
// files.
func describedComponent(root, dir string) (component, error) {
	f, err := os.Open(filepath.Join(root, dir, "COMPONENT"))
	if err != nil {
		return component{}, err
	}
	defer f.Close()
	var c component
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), " ")
		switch k {
		case "name":
			c.name = v
		case "version":
			c.version = v
		case "url":
			c.url = v
		case "spdx":
			c.spdx = v
		case "note":
			c.notes = append(c.notes, v)
		}
	}
	files, err := licenceFiles(filepath.Join(root, dir))
	if err != nil {
		return c, err
	}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			return c, err
		}
		c.texts = append(c.texts, text{name: filepath.Base(file), body: string(body)})
	}
	return c, sc.Err()
}

// solarIcons are the icons of internal/icons (CC BY 4.0, which asks for
// attribution and the licence's URI).
func solarIcons(root string, linked map[string]bool) ([]component, error) {
	if !linked[mainModule+"/internal/icons"] {
		return nil, nil
	}
	src, err := readFile(root, "internal/icons/solar_gen.go")
	if err != nil {
		return nil, err
	}
	m := regexp.MustCompile(`const SolarVersion = "([^"]+)"`).FindStringSubmatch(src)
	if m == nil {
		return nil, fmt.Errorf("internal/icons/solar_gen.go: no SolarVersion")
	}
	return []component{{
		name: "Solar icon set", version: "@iconify-json/solar " + m[1], url: "https://icon-sets.iconify.design/solar/", spdx: "CC-BY-4.0",
		notes: []string{"Only the icons AudioSmith uses, converted to Go source (internal/icons/solar_gen.go, by internal/icons/gen); their shapes are unchanged."},
		texts: []text{{name: "Attribution", body: "Solar icon set by 480 Design\n(https://www.figma.com/community/file/1166831539721848736),\nlicensed under the Creative Commons Attribution 4.0 International\nlicence (CC BY 4.0): https://creativecommons.org/licenses/by/4.0/\n(the full licence: https://creativecommons.org/licenses/by/4.0/legalcode).\nTaken from the npm package @iconify-json/solar " + m[1] + " (Iconify).\n"}},
	}}, nil
}

// hugeicons are internal/icons' Play and Pause (hugeicons.go), from
// @iconify-json/hugeicons under the MIT licence.
func hugeicons(root string, linked map[string]bool) ([]component, error) {
	if !linked[mainModule+"/internal/icons"] {
		return nil, nil
	}
	src, err := readFile(root, "internal/icons/hugeicons.go")
	if err != nil {
		return nil, err
	}
	m := regexp.MustCompile(`const HugeiconsVersion = "([^"]+)"`).FindStringSubmatch(src)
	if m == nil {
		return nil, fmt.Errorf("internal/icons/hugeicons.go: no HugeiconsVersion")
	}
	lic, err := readFile(root, "third_party/licenses/texts/MIT-Hugeicons.txt")
	if err != nil {
		return nil, err
	}
	return []component{{
		name: "Hugeicons", version: "@iconify-json/hugeicons " + m[1], url: "https://icon-sets.iconify.design/hugeicons/", spdx: "MIT",
		notes: []string{"Only the icons play and pause (stroke-rounded), copied into Go source (internal/icons/hugeicons.go); the Linear variant is unchanged, the Bold one fills the same shape."},
		texts: []text{{name: "LICENSE", body: lic}},
	}}, nil
}

// voiceModels are the models whose speakers the voice previews are, by
// the prefix of their file names (assets/voice-previews/README.md).
var voiceModels = map[string]struct{ name, url string }{
	"kokoro":    {"Kokoro 82M", "https://huggingface.co/hexgrad/Kokoro-82M"},
	"qwen3_tts": {"Qwen3-TTS 12Hz 0.6B CustomVoice", "https://huggingface.co/Qwen/Qwen3-TTS-12Hz-0.6B-CustomVoice"},
}

// voicePreviews are the clips of assets/voice-previews: the models' own
// synthetic speakers, Apache-2.0 like the models.
func voicePreviews(root string, linked map[string]bool) ([]component, error) {
	files, err := filepath.Glob(filepath.Join(root, "assets", "voice-previews", "*.ogg"))
	if err != nil || len(files) == 0 {
		return nil, err
	}
	count := map[string]int{}
	for _, f := range files {
		prefix, _, _ := strings.Cut(filepath.Base(f), "-")
		if _, ok := voiceModels[prefix]; !ok {
			return nil, fmt.Errorf("assets/voice-previews/%s: the model %q is not in voiceModels (internal/tools/thirdparty/extra.go): add it with its licence", filepath.Base(f), prefix)
		}
		count[prefix]++
	}
	apache, err := readFile(root, "third_party/licenses/texts/Apache-2.0.txt")
	if err != nil {
		return nil, err
	}
	var out []component
	for _, prefix := range sortedKeys(count) {
		m := voiceModels[prefix]
		out = append(out, component{
			name: "Voice previews: " + m.name, version: fmt.Sprintf("%d clips", count[prefix]), url: m.url, spdx: "Apache-2.0",
			notes: []string{"Short clips of the model's built-in synthetic speakers (assets/voice-previews/" + prefix + "-*.ogg), made with AudioSmith's engine by scripts/make-voice-previews.sh. They are not recordings of people."},
			texts: []text{{name: "The model's licence", body: apache}},
		})
	}
	return out, nil
}

// recordedVoiceSource describes a commercially-licensed open-source human
// speech corpus used for Track-B curated voice references (<id>.ref.ogg).
type recordedVoiceSource struct {
	name    string
	url     string
	spdx    string
	licFile string
	licName string
	note    string
}

var recordedVoiceSources = map[string]recordedVoiceSource{
	"cml-tts": {
		name:    "Discover voices' references: CML-TTS",
		url:     "https://openslr.org/146/",
		spdx:    "CC-BY-4.0",
		licFile: "third_party/licenses/texts/CC-BY-4.0.txt",
		licName: "Creative Commons Attribution 4.0 International",
		note:    "Cleaned 10–13 s human speech reference clips (assets/gallery-voices/<id>.ref.ogg for voices with source \"cml-tts\" in internal/gallery/data/curated.json), derived from CML-TTS (Oliveira et al., OpenSLR SLR146 / huggingface.co/datasets/ylacombe/cml-tts, CC BY 4.0): high-pass filtered at 80 Hz, outer silence trimmed, loudness-normalised to -18 LUFS and encoded to 24 kHz mono Ogg Vorbis. Speakers are referenced only by anonymous dataset ids; no attempt is made to identify speakers. Previews (<id>.preview.ogg) are cloned from these references with Qwen3-TTS 1.7B Base.",
	},
	"css10": {
		name:    "Discover voices' references: CSS10",
		url:     "https://github.com/Kyubyong/css10",
		spdx:    "Apache-2.0",
		licFile: "third_party/licenses/texts/Apache-2.0.txt",
		licName: "Apache License 2.0",
		note:    "Cleaned human speech reference clips (assets/gallery-voices/<id>.ref.ogg for voices with source \"css10\" in internal/gallery/data/curated.json), derived from CSS10 (Park & Mulc, Apache-2.0): high-pass filtered, trimmed, loudness-normalised to -18 LUFS and encoded to 24 kHz mono Ogg Vorbis.",
	},
	"zeroth-korean": {
		name:    "Discover voices' references: Zeroth-Korean",
		url:     "https://openslr.org/40/",
		spdx:    "CC-BY-4.0",
		licFile: "third_party/licenses/texts/CC-BY-4.0.txt",
		licName: "Creative Commons Attribution 4.0 International",
		note:    "Cleaned 9–14 s human speech reference clips (assets/gallery-voices/<id>.ref.ogg for voices with source \"zeroth-korean\" in internal/gallery/data/curated.json), derived from Zeroth-Korean (Zeroth Project, Atlas Guide Inc. & Gridspace Inc., OpenSLR SLR40 / github.com/goodatlas/zeroth, CC BY 4.0): high-pass filtered at 80 Hz, outer silence trimmed, lightly denoised, loudness-normalised to -18 LUFS and encoded to 24 kHz mono Ogg Vorbis. Speakers are referenced only by anonymous dataset ids. Previews (<id>.preview.ogg) are cloned from these references with Qwen3-TTS 1.7B Base.",
	},
	"thorsten-voice": {
		name:    "Discover voices' references: Thorsten-Voice",
		url:     "https://www.thorsten-voice.de/",
		spdx:    "CC0-1.0",
		licFile: "third_party/licenses/texts/CC0-1.0.txt",
		licName: "Creative Commons Zero v1.0 Universal",
		note:    "Cleaned 9–13 s studio German human speech reference clips (assets/gallery-voices/<id>.ref.ogg for voices with source \"thorsten-voice\" in internal/gallery/data/curated.json), derived from Thorsten-Voice (Thorsten Müller, thorsten-voice.de / huggingface.co/datasets/Thorsten-Voice/TV-44kHz-Full, CC0 1.0): high-pass filtered at 80 Hz, outer silence trimmed, loudness-normalised to -18 LUFS and encoded to 24 kHz mono Ogg Vorbis. Previews (<id>.preview.ogg) are cloned from these references with Qwen3-TTS 1.7B Base.",
	},
}

// galleryVoices are the curated voices' clips of assets/gallery-voices
// (threads #94, #172, #261): synthetic references and previews generated
// with Qwen3-TTS VoiceDesign/Base (Apache-2.0) or Irodori-TTS (MIT), plus
// cleaned open-source human speech references (curated.json's source).
func galleryVoices(root string) ([]component, error) {
	files, err := filepath.Glob(filepath.Join(root, "assets", "gallery-voices", "*.ogg"))
	if err != nil || len(files) == 0 {
		return nil, err
	}
	meta, err := curatedVoiceMeta(root)
	if err != nil {
		return nil, err
	}
	var qwen, iro int
	srcCount := map[string]int{}
	for _, f := range files {
		id, rest, _ := strings.Cut(filepath.Base(f), ".")
		m := meta[id]
		if m.Source != "" && rest == "ref.ogg" {
			if _, ok := recordedVoiceSources[m.Source]; !ok {
				return nil, fmt.Errorf("assets/gallery-voices/%s: unknown recorded source %q (add it to recordedVoiceSources in internal/tools/thirdparty/extra.go)", filepath.Base(f), m.Source)
			}
			srcCount[m.Source]++
		} else if strings.HasPrefix(m.DesignModel, "irodori-") {
			iro++
		} else {
			qwen++
		}
	}
	apache, err := readFile(root, "third_party/licenses/texts/Apache-2.0.txt")
	if err != nil {
		return nil, err
	}
	var out []component
	if iro > 0 {
		mit, err := readFile(root, "third_party/licenses/texts/MIT-Irodori-TTS.txt")
		if err != nil {
			return nil, err
		}
		out = append(out, component{
			name: "Discover voices' clips: Irodori-TTS v4.1 Small MF", version: fmt.Sprintf("%d clips", iro),
			url: "https://huggingface.co/Aratako/Irodori-TTS-v4.1-Small-MF", spdx: "MIT",
			notes: []string{"The Japanese curated voices' references and previews (assets/gallery-voices: the voices whose designModel in internal/gallery/data/curated.json is Irodori-TTS): voices designed from Japanese captions and previews cloned from them with Aratako's Irodori-TTS v4.1 Small MF (mlx-community's 8-bit conversion), made with AudioSmith's engine by scripts/make-curated-voices.sh. The author's terms on top of MIT: no cloning or impersonating anyone without their consent, no deepfakes or misleading speech. They are synthetic voices, not recordings of people."},
			texts: []text{{name: "The model's licence (its code repository's, github.com/Aratako/Irodori-TTS; the model card states MIT)", body: mit}},
		})
	}
	for _, src := range sortedKeys(srcCount) {
		info := recordedVoiceSources[src]
		body, err := readFile(root, info.licFile)
		if err != nil {
			return nil, err
		}
		out = append(out, component{
			name: info.name, version: fmt.Sprintf("%d clips", srcCount[src]),
			url: info.url, spdx: info.spdx,
			notes: []string{info.note},
			texts: []text{{name: info.licName, body: body}},
		})
	}
	if qwen == 0 {
		return out, nil
	}
	return append([]component{{
		name: "Discover voices' clips: Qwen3-TTS 12Hz 1.7B VoiceDesign and Base", version: fmt.Sprintf("%d clips", qwen),
		url: "https://huggingface.co/Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign", spdx: "Apache-2.0",
		notes: []string{"The curated voices' synthetic references and cloned previews (assets/gallery-voices/*.ogg): voices designed from written descriptions with Qwen3-TTS 1.7B VoiceDesign, and previews cloned from synthetic or open-source references with Qwen3-TTS 1.7B Base (https://huggingface.co/Qwen/Qwen3-TTS-12Hz-1.7B-Base), made with AudioSmith's engine by scripts/make-curated-voices.sh."},
		texts: []text{{name: "The models' licence", body: apache}},
	}}, out...), nil
}

type curatedMeta struct {
	DesignModel string
	Source      string
}

// curatedVoiceMeta maps each curated voice id to its designModel and recorded source.
func curatedVoiceMeta(root string) (map[string]curatedMeta, error) {
	b, err := os.ReadFile(filepath.Join(root, "internal", "gallery", "data", "curated.json"))
	if err != nil {
		return nil, err
	}
	var specs []struct {
		ID          string `json:"id"`
		DesignModel string `json:"designModel"`
		Source      string `json:"source"`
	}
	if err := json.Unmarshal(b, &specs); err != nil {
		return nil, err
	}
	out := make(map[string]curatedMeta, len(specs))
	for _, s := range specs {
		out[s.ID] = curatedMeta{DesignModel: s.DesignModel, Source: s.Source}
	}
	return out, nil
}

// familySounds are the dictation's sounds of official builds: React Bits
// Sound Lab's, from the ActNow family's private library
// (scripts/sync-sounds.sh), listed when actnowkit's sounds package (their
// player) is linked. They are not in the repository.
func familySounds(root string, linked map[string]bool) ([]component, error) {
	if !linked["github.com/hehehai/actnowkit/sounds"] {
		return nil, nil
	}
	body, err := readFile(root, "third_party/licenses/texts/React-Bits.md")
	if err != nil {
		return nil, err
	}
	return []component{{
		name: "React Bits Sound Lab", version: "sounds exported 2026-10-20", url: "https://reactbits.dev/tools/sound-lab", spdx: "MIT WITH Commons-Clause",
		notes: []string{"The sounds of dictation in official builds (Contents/Resources/sounds), from the ActNow family's private sound library: used inside the app, not redistributed on their own, and not in AudioSmith's source or under its licence. A build from source plays system sounds."},
		texts: []text{{name: "LICENSE.md", body: body}},
	}}, nil
}

// neuttsHelper is the standalone, zero-telemetry audiosmith-neutts helper
// executable built from Neuphonic Limited's NeuTTS Mini 1 runtime by
// scripts/build-neutts.sh, listed when internal/neutts is linked.
func neuttsHelper(root string, linked map[string]bool) ([]component, error) {
	if !linked[mainModule+"/internal/neutts"] {
		return nil, nil
	}
	script, err := readFile(root, "scripts/build-neutts.sh")
	if err != nil {
		return nil, err
	}
	m := regexp.MustCompile(`NEUTTS_COMMIT="([0-9a-f]+)"`).FindStringSubmatch(script)
	if m == nil {
		return nil, fmt.Errorf("scripts/build-neutts.sh: no NEUTTS_COMMIT")
	}
	rev := m[1]
	if len(rev) > 12 {
		rev = rev[:12]
	}
	body, err := readFile(root, "third_party/licenses/texts/NeuTTS-Open-License-1.1.txt")
	if err != nil {
		return nil, err
	}
	return []component{{
		name:    "audiosmith-neutts (NeuTTS runtime)",
		version: "revision " + rev,
		url:     "https://github.com/neuphonic/neutts",
		spdx:    "LicenseRef-NeuTTS-Open-License-1.1",
		notes: []string{
			"Standalone zero-telemetry helper executable bundled in official macOS builds (Contents/Resources/neutts/audiosmith-neutts, built by scripts/build-neutts.sh from neuphonic/neutts @ " + m[1] + " with telemetry permanently disabled at compile time and Apple's telemetry uploader excluded). Invoked strictly as an independent process over stdin/stdout JSON lines, never linked into AudioSmith's AGPL-3.0 Go binary or Swift audiosmith-engine (see NOTICE for the AGPL-3.0 section 7 additional permission). Embedded third-party components of the helper keep their own licences in Contents/Resources/neutts/THIRD_PARTY_NOTICES.md.",
		},
		texts: []text{{name: "NeuTTS-Open-License-1.1.txt", body: body}},
	}}, nil
}
