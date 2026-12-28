package gen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Shaitrish/37studio/internal/config"
	"github.com/Shaitrish/37studio/internal/store"
)

// Once Maya is set up it speaks Hindi, and only Hindi, unless another voice is picked.
func TestMayaSpeaksHindi(t *testing.T) {
	config.DataDir = t.TempDir()
	store.Open()
	noInstalls(t)
	t.Setenv("ELEVENLABS_API_KEY", "")
	t.Setenv("STUDIO37_KOKORO_PYTHON", "python3")
	const ritvik = "maya_ritvik"
	if v := VoiceFor(1, "hi"); v != "hf_alpha" {
		t.Errorf("Hindi voice before setup = %s, want Kokoro's", v)
	}
	if err := Voice(1, 1, "नमस्ते", ritvik, t.TempDir()+"/vo.mp3"); err == nil || !strings.Contains(err.Error(), "set it up") {
		t.Errorf("speaking before setup = %v", err)
	}

	t.Setenv("STUDIO37_MAYA_PYTHON", "python3")
	for _, picked := range []string{"", "af_bella", ritvik, "maya_vrinda", "hf_beta"} { // "" is the app's own default
		want := picked
		if picked != "" {
			store.DB.Exec("insert into settings(key, value) values('voice_default', ?) on conflict(key) do update set value=excluded.value", picked)
		}
		if freeVoiceLanguage(picked) != "hi" {
			want = ritvik
		}
		if v := VoiceFor(1, "hi"); v != want {
			t.Errorf("Hindi voice with %q picked = %s, want %s", picked, v, want)
		}
		if v := VoiceFor(1, "en"); v != "af_heart" && v != "af_bella" {
			t.Errorf("English voice with %q picked = %s, want one that speaks English", picked, v)
		}
	}
}

// An install from before the model was slimmed has no slim copy: Settings offers the setup again.
func TestMayaReady(t *testing.T) {
	noInstalls(t)
	venv := cacheVenv("maya")
	os.MkdirAll(venv, 0o755)
	os.WriteFile(filepath.Join(venv, voiceSpoke), nil, 0o644)
	if MayaReady() {
		t.Error("ready without its model")
	}
	os.Mkdir(filepath.Join(venv, mayaModel), 0o755)
	if !MayaReady() {
		t.Error("not ready with its model")
	}
}

// speechPy runs an expression on speech.py's functions and answers with its JSON.
func speechPy(t *testing.T, expr string) string {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	cmd := exec.Command(py, "-c", "import json\nfrom speech import *\nprint(json.dumps("+expr+"))")
	cmd.Env = append(os.Environ(), "PYTHONPATH=.", "PYTHONDONTWRITEBYTECODE=1")
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %s", expr, raw)
	}
	return strings.TrimSpace(string(raw))
}

// Maya garbles a two-word sentence on its own, so it is spoken with its neighbour; a tag doesn't count as words. No
// group gets longer than the model can speak, and every sentence keeps a time of its own.
func TestShortSentencesAreJoined(t *testing.T) {
	for expr, want := range map[string]string{
		`join_short(["[excited] Wow!", "This one is long enough alone.", "Bye."], 20)`: `[["[excited] Wow!", "This one is long enough alone.", "Bye."]]`,
		`join_short(["Wow!"], 20)`:        `[["Wow!"]]`,
		`join_short([], 20)`:              `[]`,
		`join_short(["Bye.", "Bye."], 0)`: `[["Bye."], ["Bye."]]`,
		`[[len(s) for s in g] for g in join_short(["a" * 25, "b" * 396], 30)]`:           `[[25], [396]]`,
		`[[len(s) for s in g] for g in join_short(["a" * 90, "b" * 25, "c" * 396], 30)]`: `[[90, 25], [396]]`,

		`cuts([10], [1] * 100)`:                          `[]`,
		`cuts([10, 10], [1] * 60 + [0] * 21 + [1] * 60)`: `[70]`, // the pause, near its half of the letters
		`cuts([1, 1, 1], [])`:                            `[0, 0]`,
	} {
		if got := speechPy(t, expr); got != want {
			t.Errorf("%s = %s, want %s", expr, got, want)
		}
	}
}
