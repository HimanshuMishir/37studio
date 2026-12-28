package gen

import (
	"strings"
	"testing"

	"github.com/Shaitrish/37studio/internal/config"
	"github.com/Shaitrish/37studio/internal/store"
)

// Maya is heavy, so nothing may use it until the person picks one of its voices, and then only for Hindi.
func TestMayaIsPicked(t *testing.T) {
	config.DataDir = t.TempDir()
	store.Open()
	t.Setenv("ELEVENLABS_API_KEY", "")
	t.Setenv("STUDIO37_KOKORO_PYTHON", "python3")
	t.Setenv("STUDIO37_MAYA_PYTHON", "")
	for _, k := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} { // not this computer's own install
		t.Setenv(k, t.TempDir())
	}
	const ritvik = "maya_ritvik"
	if err := Voice(1, 1, "नमस्ते", ritvik, t.TempDir()+"/vo.mp3"); err == nil || !strings.Contains(err.Error(), "set it up") {
		t.Errorf("speaking before setup = %v", err)
	}

	t.Setenv("STUDIO37_MAYA_PYTHON", "python3")
	if v := VoiceFor(1, "hi"); v != "hf_alpha" {
		t.Errorf("Hindi voice = %s, want Kokoro's until a Maya voice is picked", v)
	}
	store.DB.Exec("insert into settings(key, value) values('voice_default', ?)", ritvik)
	if v := VoiceFor(1, "hi"); v != ritvik {
		t.Errorf("Hindi voice = %s, want the picked one", v)
	}
	if v := VoiceFor(1, "en"); v != "af_heart" {
		t.Errorf("English voice = %s, want one that speaks English", v)
	}
}
