package gen

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/Shaitrish/37studio/internal/config"
	"github.com/Shaitrish/37studio/internal/costs"
	"github.com/Shaitrish/37studio/internal/proc"
	"github.com/Shaitrish/37studio/internal/textutil"
)

// Kokoro-82M speaks voiceovers on this computer: free, no key, and the script stays here. It needs its own Python
// environment (about 1.5 GB with the model), so it is set up only when the person asks for it in Settings.

//go:embed kokoro.py
var kokoroScript string

// speechScript is the part every local voice shares; an engine's own script runs after it.
//
//go:embed speech.py
var speechScript string

// PyTorch is pinned with it: 2.16 removed torch.jit.script, which one of Kokoro's dependencies still calls. To bump
// either, set Kokoro up from scratch (delete 37studio/kokoro in the user cache) and make a voiceover.
const kokoroPackage, torchPackage = "kokoro==0.9.4", "torch==2.15.0"

// A Kokoro voice id says what it speaks: a language letter, f or m, and a name.
// ponytail: Kokoro also has Japanese and Chinese voices; they need misaki[ja] and misaki[zh] in the environment, and
// the Japanese one a dictionary of its own. Add them here once kokoroSetup installs those.
var kokoroVoices = strings.Fields(`
	af_heart af_alloy af_aoede af_bella af_jessica af_kore af_nicole af_nova af_river af_sarah af_sky
	am_adam am_echo am_eric am_fenrir am_liam am_michael am_onyx am_puck am_santa
	bf_alice bf_emma bf_isabella bf_lily bm_daniel bm_fable bm_george bm_lewis
	ef_dora em_alex em_santa ff_siwis hf_alpha hf_beta hm_omega hm_psi if_sara im_nicola pf_dora pm_alex pm_santa`)

var kokoroLanguages = map[byte]string{'a': "en", 'b': "en", 'e': "es", 'f': "fr", 'h': "hi", 'i': "it", 'p': "pt"}

// IsKokoroVoice reports whether v is one of Kokoro's voice ids, like af_heart.
func IsKokoroVoice(v string) bool { return slices.Contains(kokoroVoices, v) }

// kokoroVoiceFor is the first Kokoro voice that speaks a language, or "" when none does.
func kokoroVoiceFor(lang string) string {
	for _, id := range kokoroVoices {
		if kokoroLanguages[id[0]] == lang {
			return id
		}
	}
	return ""
}

func kokoroVenv() string { return cacheVenv("kokoro") }

// cacheVenv is where a voice engine's own Python environment lives, or "" when this computer has no cache folder.
func cacheVenv(name string) string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cache, "37studio", name)
}

// voiceSpoke is a file proveVoice leaves in an engine's environment once it has spoken there, so an install that stopped
// halfway, or doesn't work, never counts as set up.
const voiceSpoke = "37studio-ready"

// kokoroPython is the Python that has Kokoro, or "" before it is set up.
func kokoroPython() string { return readyPython("STUDIO37_KOKORO_PYTHON", "kokoro") }

// readyPython is the Python of a local voice engine that has spoken, or the one its setting names, or "".
func readyPython(setting, name string) string {
	if p := config.Env(setting, ""); p != "" {
		return p
	}
	venv := cacheVenv(name)
	if _, err := os.Stat(filepath.Join(venv, voiceSpoke)); venv == "" || err != nil {
		return ""
	}
	return venvPython(venv)
}

// proveVoice has a freshly installed engine speak a word, and only then marks its environment as set up.
func proveVoice(venv string, say func(py, wav string) error) error {
	wav := filepath.Join(venv, "ready.wav")
	defer os.Remove(wav)
	if err := say(venvPython(venv), wav); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(venv, voiceSpoke), nil, 0o644)
}

// venvPython is where a virtualenv keeps its Python.
func venvPython(venv string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venv, "Scripts", "python.exe")
	}
	return filepath.Join(venv, "bin", "python")
}

// KokoroReady reports whether free local voiceovers are set up on this computer.
func KokoroReady() bool { return kokoroPython() != "" }

var kokoroMu sync.Mutex

// SetUpKokoro installs Kokoro into its own environment and speaks one word, which downloads the model and proves it
// works. It takes a few minutes the first time; running it again after a failure finishes or repairs the install.
func SetUpKokoro() error {
	kokoroMu.Lock() // a second click waits, then finds it installed
	defer kokoroMu.Unlock()
	if KokoroReady() {
		return nil
	}
	sys, err := pythonBetween("Kokoro", 10, 12)
	if err != nil {
		return err
	}
	venv := kokoroVenv()
	if venv == "" {
		return errors.New("can't find this computer's cache folder to install Kokoro into")
	}
	torch := []string{torchPackage}
	if runtime.GOOS == "linux" {
		// PyPI's Linux torch brings several GB of NVIDIA libraries that a model this small doesn't need.
		torch = append(torch, "--index-url", "https://download.pytorch.org/whl/cpu")
	}
	if err := installPython(sys, venv, torch, []string{torchPackage, kokoroPackage}); err != nil {
		return fmt.Errorf("setting up Kokoro failed: %w", err)
	}
	return proveVoice(venv, func(py, wav string) error {
		_, err := kokoroRun(py, "Ready.", kokoroVoices[0], wav)
		return err
	})
}

// installPython makes a virtualenv, or reuses the one there, and runs pip install in it once per list of arguments.
func installPython(sys, venv string, installs ...[]string) error {
	steps := [][]string{{sys, "-m", "venv", venv}}
	for _, args := range installs {
		steps = append(steps, append([]string{venvPython(venv), "-m", "pip", "install", "--quiet", "--disable-pip-version-check"}, args...))
	}
	for _, s := range steps {
		if out, err := proc.Command(s[0], s[1:]...).CombinedOutput(); err != nil {
			return fmt.Errorf("%s (%w)", textutil.Tail(strings.TrimSpace(string(out)), 600), err)
		}
	}
	return nil
}

// pythonBetween finds a Python that an engine's packages support, 3.lo to 3.hi: often not the newest one here.
func pythonBetween(engine string, lo, hi int) (string, error) {
	names := []string{}
	for v := hi; v >= lo; v-- {
		names = append(names, fmt.Sprintf("python3.%d", v))
	}
	check := fmt.Sprintf("import sys; sys.exit(not (3, %d) <= sys.version_info[:2] <= (3, %d))", lo, hi)
	for _, n := range append(names, "python3", "python") {
		p, err := exec.LookPath(n)
		if err == nil && proc.Command(p, "-c", check).Run() == nil {
			return p, nil
		}
	}
	// Python's Windows installer adds no python3.12: its launcher finds the versions that aren't first on PATH.
	if runtime.GOOS == "windows" {
		for v := hi; v >= lo; v-- {
			out, err := proc.Command("py", fmt.Sprintf("-3.%d", v), "-c", "import sys; print(sys.executable)").Output()
			if p := strings.TrimSpace(string(out)); err == nil && p != "" {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("%s needs Python 3.%d to 3.%d, and none is installed here: install Python 3.12, then try again", engine, lo, hi)
}

// systemPython is any Python 3 on this computer. Windows tries python first: python3 there is usually the Microsoft
// Store stub.
func systemPython() (string, error) {
	for _, n := range []string{"python", "python3"} {
		p, err := exec.LookPath(n)
		if err == nil && proc.Command(p, "-c", "import sys; sys.exit(sys.version_info[0] != 3)").Run() == nil {
			return p, nil
		}
	}
	return "", errors.New("Python 3 isn't installed, or isn't on PATH: install it, then try again")
}

type segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

func kokoroRun(py, text, voice, wav string) ([]segment, error) {
	return speak("Kokoro", py, speechScript+"\n"+kokoroScript, text, voice, wav)
}

// speak runs one of the embedded voice scripts, which write the audio to out and answer with the sentence timings.
func speak(engine, py, script, text, voice, out string) ([]segment, error) {
	in, _ := json.Marshal(map[string]string{"text": text, "voice": voice, "out": out})
	cmd := proc.Command(py, "-I", "-c", script)
	cmd.Env = append(os.Environ(), "HF_HUB_DISABLE_TELEMETRY=1", "PYTHONIOENCODING=utf-8")
	cmd.Stdin = bytes.NewReader(in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s couldn't make the voiceover: %s", engine, textutil.Tail(strings.TrimSpace(stderr.String()+"\n"+err.Error()), 500))
	}
	var res struct {
		Segments []segment `json:"segments"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("%s sent back something unexpected: %.200s", engine, raw)
	}
	return res.Segments, nil
}

func kokoroVoice(pid, tenant int64, text, voice, out string) error {
	if !KokoroReady() {
		return errors.New("that is a Kokoro voice, and Kokoro isn't set up on this computer: set it up in Settings → AI services, or pick another voice")
	}
	dir, err := os.MkdirTemp("", "37studio-kokoro-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	wav := filepath.Join(dir, "voice.wav")
	segs, err := kokoroRun(kokoroPython(), text, voice, wav)
	if err != nil {
		return err
	}
	return saveSpeech(pid, tenant, "kokoro", voice, text, wav, segs, out)
}

// saveSpeech encodes a free voiceover to out, keeps its sentence timings next to it for captions, and books it at $0
// so the project lists it with the rest of its generated media.
func saveSpeech(pid, tenant int64, provider, voice, text, in string, segs []segment, out string) error {
	if msg, err := proc.Command("ffmpeg", "-y", "-v", "error", "-i", in, "-ac", "1", "-ar", "44100", "-b:a", "128k", out).CombinedOutput(); err != nil {
		return fmt.Errorf("couldn't save the voiceover: %s", textutil.Tail(strings.TrimSpace(string(msg)+"\n"+err.Error()), 300))
	}
	raw, _ := json.MarshalIndent(segs, "", "  ")
	if err := os.WriteFile(out+".segments.json", raw, 0o644); err != nil {
		return err
	}
	costs.Record(provider, pid, tenant, "voice "+voice, float64(len([]rune(text))), 0, out)
	return nil
}

func listKokoroVoices() []map[string]any {
	out := []map[string]any{}
	for _, id := range kokoroVoices {
		gender, from := "male", "Kokoro"
		if id[1] == 'f' {
			gender = "female"
		}
		if id[0] == 'b' {
			from = "Kokoro, British"
		}
		out = append(out, map[string]any{"id": id, "name": fmt.Sprintf("%s (%s)", strings.ToUpper(id[3:4])+id[4:], from),
			"language": kokoroLanguages[id[0]], "gender": gender, "use": "free, on this computer"})
	}
	return out
}
