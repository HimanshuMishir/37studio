package gen

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/Shaitrish/37studio/internal/config"
)

// Maya-2-Native speaks natural Hindi on this computer: free, no key, and the script stays here. It runs on Apple's MLX,
// so only on Apple Silicon Macs, and not in Docker there. It is far bigger than Kokoro (about 2.5 GB of memory for every
// voiceover, after maya.py slims it down), so it has to be set up; from then on its first voice is the one for Hindi.

//go:embed maya.py
var mayaScript string

const mayaPackage = "mlx-audio==0.6.13"

// Maya-2 has 20 voices. These are trained on Hindi alone, or Hindi and English (Nivedita); the ones that share up
// to eleven languages can speak Hindi with another language's accent.
var mayaVoices = []struct{ id, name, gender string }{
	{"maya_ritvik", "Ritvik", "male"},
	{"maya_ishwari", "Ishwari", "female"},
	{"maya_vrinda", "Vrinda", "female"},
	{"maya_nivedita", "Nivedita", "female"},
}

// IsMayaVoice reports whether v is one of the Maya voice ids, like maya_ritvik.
func IsMayaVoice(v string) bool { return mayaName(v) != "" }

func mayaName(id string) string {
	for _, v := range mayaVoices {
		if v.id == id {
			return v.name
		}
	}
	return ""
}

// MayaRuns reports whether this computer can run Maya at all.
func MayaRuns() bool { return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" }

// mayaModel is the folder maya.py writes the slimmed model into. Without it (set up by an older version, say) Maya isn't
// ready: the first voiceover would stop to download 4 GB.
const mayaModel = "maya2-slim"

func mayaPython() string {
	py := readyPython("STUDIO37_MAYA_PYTHON", "maya")
	if py != "" && config.Env("STUDIO37_MAYA_PYTHON", "") == "" {
		if _, err := os.Stat(filepath.Join(cacheVenv("maya"), mayaModel)); err != nil {
			return ""
		}
	}
	return py
}

// MayaReady reports whether Maya's Hindi voices are set up on this computer.
func MayaReady() bool { return mayaPython() != "" }

var mayaMu sync.Mutex

// SetUpMaya installs Maya into its own environment and speaks a word, which downloads the model and proves it works.
// Running it again after a failure finishes or repairs the install.
func SetUpMaya() error {
	mayaMu.Lock()
	defer mayaMu.Unlock()
	if MayaReady() {
		return nil
	}
	if !MayaRuns() {
		return errors.New("Maya needs a Mac with Apple Silicon, with 37Studio running outside Docker: use Kokoro or Edge voices for Hindi here")
	}
	sys, err := pythonBetween("Maya", 11, 13)
	if err != nil {
		return err
	}
	venv := cacheVenv("maya")
	if venv == "" {
		return errors.New("can't find this computer's cache folder to install Maya into")
	}
	if err := installPython(sys, venv, []string{mayaPackage}); err != nil {
		return fmt.Errorf("setting up Maya failed: %w", err)
	}
	return proveVoice(venv, func(py, wav string) error {
		_, err := mayaRun(py, "नमस्ते।", mayaVoices[0].id, wav)
		return err
	})
}

func mayaRun(py, text, voice, wav string) ([]segment, error) {
	return speak("Maya", py, speechScript+"\n"+mayaScript, text, voice, wav)
}

func mayaVoice(pid, tenant int64, text, voice, out string) error {
	if !MayaReady() {
		return errors.New("that is a Maya voice, and Maya isn't set up on this computer: set it up in Settings → AI services, or pick another voice")
	}
	dir, err := os.MkdirTemp("", "37studio-maya-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	wav := filepath.Join(dir, "voice.wav")
	segs, err := mayaRun(mayaPython(), text, voice, wav)
	if err != nil {
		return err
	}
	return saveSpeech(pid, tenant, "maya", voice, text, wav, segs, out)
}

func listMayaVoices() []map[string]any {
	out := []map[string]any{}
	for _, v := range mayaVoices {
		out = append(out, map[string]any{"id": v.id, "name": v.name + " (Maya)", "language": "hi", "gender": v.gender, "use": "free, on this computer"})
	}
	return out
}
