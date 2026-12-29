package gen

import (
	"strings"
	"testing"

	"github.com/Shaitrish/37studio/internal/config"
	"github.com/Shaitrish/37studio/internal/store"
)

// Scripts spoken by an Edge voice go to Microsoft, so nothing may use one until the person turns them on and picks one.
func TestEdgeIsOptIn(t *testing.T) {
	config.DataDir = t.TempDir()
	store.Open()
	noInstalls(t)
	t.Setenv("ELEVENLABS_API_KEY", "")
	t.Setenv("STUDIO37_KOKORO_PYTHON", "python3")
	t.Setenv("STUDIO37_EDGE_PYTHON", "python3") // installed, but not turned on
	const swara = "hi-IN-SwaraNeural"
	if EdgeReady() {
		t.Error("Edge voices are on by default")
	}
	if err := Voice(1, 1, "नमस्ते", swara, t.TempDir()+"/vo.mp3"); err == nil || !strings.Contains(err.Error(), "off") {
		t.Errorf("speaking while off = %v", err)
	}

	if err := SetUpEdge(); err != nil || !EdgeReady() {
		t.Fatalf("turned on: %v, ready %v", err, EdgeReady())
	}
	if v := VoiceFor(1, "hi"); v != "hf_alpha" {
		t.Errorf("Hindi voice = %s, want Kokoro's until an Edge voice is picked", v)
	}
	t.Setenv("STUDIO37_KOKORO_PYTHON", "")
	if _, err := ResolveVoice(1, "hi", ""); err == nil || !strings.Contains(err.Error(), "Swara") {
		t.Errorf("only Edge set up and nothing picked = %v, want its voices suggested", err)
	}
	t.Setenv("STUDIO37_KOKORO_PYTHON", "python3")
	store.DB.Exec("insert into settings(key, value) values('voice_default', ?)", swara)
	if v := VoiceFor(1, "hi"); v != swara {
		t.Errorf("Hindi voice = %s, want the picked one", v)
	}
	if v := VoiceFor(1, "en"); v != "af_heart" {
		t.Errorf("English voice = %s, want one that speaks English", v)
	}
}
