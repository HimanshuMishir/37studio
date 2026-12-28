package gen

import (
	"encoding/json"
	"os"
	"os/exec"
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

// Maya garbles a two-word sentence on its own, so it is spoken with its neighbour; a tag doesn't count as words.
func TestShortSentencesAreJoined(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	for in, want := range map[string]string{
		`["[excited] Wow!", "This one is long enough alone.", "Bye."]`: `["[excited] Wow! This one is long enough alone. Bye."]`,
		`["Wow!"]`: `["Wow!"]`,
		`[]`:       `[]`,
	} {
		cmd := exec.Command(py, "-c", "import json, sys, speech\nprint(json.dumps(speech.join_short(json.loads(sys.argv[1]), 20)))", in)
		cmd.Env = append(os.Environ(), "PYTHONPATH=.", "PYTHONDONTWRITEBYTECODE=1")
		raw, err := cmd.Output()
		if got := strings.TrimSpace(string(raw)); err != nil || !json.Valid(raw) || got != want {
			t.Errorf("%s = %s, %v, want %s", in, got, err, want)
		}
	}
}
