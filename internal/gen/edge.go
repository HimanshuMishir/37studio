package gen

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Shaitrish/37studio/internal/config"
	"github.com/Shaitrish/37studio/internal/store"
)

// Edge voices are Microsoft's online neural voices, reached through edge-tts, an unofficial client. They are free and
// need no key, but every script goes to Microsoft, so they are off until the person turns them on in Settings, and
// VoiceFor never falls back to one: it has to be picked.

//go:embed edge.py
var edgeScript string

const edgePackage = "edge-tts==7.4.2"

// ponytail: Microsoft has hundreds of voices; these cover what Kokoro does weakly, Hindi and Indian English. If people
// ask for more, list them from edge-tts instead.
var edgeVoices = []struct{ id, name, gender string }{
	{"hi-IN-SwaraNeural", "Swara (Edge)", "female"},
	{"hi-IN-MadhurNeural", "Madhur (Edge)", "male"},
	{"en-IN-NeerjaExpressiveNeural", "Neerja Expressive (Edge, Indian)", "female"},
	{"en-IN-NeerjaNeural", "Neerja (Edge, Indian)", "female"},
	{"en-IN-PrabhatNeural", "Prabhat (Edge, Indian)", "male"},
}

// IsEdgeVoice reports whether v is one of the Edge voice ids, like hi-IN-SwaraNeural.
func IsEdgeVoice(v string) bool { return edgeName(v) != "" }

func edgeName(id string) string {
	for _, v := range edgeVoices {
		if v.id == id {
			return v.name
		}
	}
	return ""
}

func edgePython() string {
	if p := config.Env("STUDIO37_EDGE_PYTHON", ""); p != "" {
		return p
	}
	py := venvPython(cacheVenv("edgetts"))
	if _, err := os.Stat(py); err != nil {
		return ""
	}
	return py
}

// EdgeReady reports whether the person turned Edge voices on, and they are installed.
func EdgeReady() bool {
	return store.DB != nil && store.Setting("edge_voices") == "true" && edgePython() != ""
}

var edgeMu sync.Mutex

// SetUpEdge installs edge-tts and turns Edge voices on. Only call it for a person who asked for them.
func SetUpEdge() error {
	edgeMu.Lock()
	defer edgeMu.Unlock()
	if config.Env("STUDIO37_EDGE_PYTHON", "") == "" { // running it again repairs an install that stopped halfway
		sys, err := systemPython()
		if err != nil {
			return err
		}
		venv := cacheVenv("edgetts")
		if venv == "" {
			return errors.New("can't find this computer's cache folder to install Edge voices into")
		}
		if err := installPython(sys, venv, []string{edgePackage}); err != nil {
			return fmt.Errorf("setting up Edge voices failed: %w", err)
		}
	}
	_, err := store.DB.Exec("insert into settings(key, value) values('edge_voices', 'true') on conflict(key) do update set value=excluded.value")
	return err
}

func edgeVoice(pid, tenant int64, text, voice, out string) error {
	if !EdgeReady() {
		return errors.New("that is an Edge voice, and Edge voices are off: turn them on in Settings → AI services (scripts then go to Microsoft), or pick another voice")
	}
	dir, err := os.MkdirTemp("", "37studio-edge-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	mp3 := filepath.Join(dir, "voice.mp3")
	segs, err := speak("Edge", edgePython(), edgeScript, text, voice, mp3)
	if err != nil {
		return err
	}
	return saveSpeech(pid, tenant, "edge", voice, text, mp3, segs, out)
}

func listEdgeVoices() []map[string]any {
	out := []map[string]any{}
	for _, v := range edgeVoices {
		lang, _, _ := strings.Cut(v.id, "-")
		out = append(out, map[string]any{"id": v.id, "name": v.name, "language": lang, "gender": v.gender, "use": "free, script goes to Microsoft"})
	}
	return out
}
