package gen

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/Shaitrish/37studio/internal/config"
	"github.com/Shaitrish/37studio/internal/store"
)

// How the free voices and ElevenLabs stand in for each other, with only Maya set up.
func TestFreeVoicesNextToElevenLabs(t *testing.T) {
	config.DataDir = t.TempDir()
	store.Open()
	noInstalls(t)
	t.Setenv("STUDIO37_MAYA_PYTHON", "python3")
	t.Setenv("ELEVENLABS_API_KEY", "")
	alice := store.SettingDefault("voice_default")

	// Nothing picked: Maya speaks Hindi, but not in place of an ElevenLabs key.
	if v, err := ResolveVoice(1, "hi", ""); err != nil || v != "maya_ritvik" {
		t.Errorf("nothing picked = %q, %v", v, err)
	}
	t.Setenv("ELEVENLABS_API_KEY", "k")
	if v := VoiceFor(1, "hi"); v != alice {
		t.Errorf("Hindi voice with a key = %q, want ElevenLabs'", v)
	}
	t.Setenv("ELEVENLABS_API_KEY", "")
	if v, err := ResolveVoice(1, "hi", "nivedita"); err != nil || v != "maya_nivedita" {
		t.Errorf("by name = %q, %v", v, err)
	}
	if n := FreeVoiceNames(); n != "hi: Ritvik, Ishwari, Vrinda, Nivedita" {
		t.Errorf("names = %q", n)
	}

	// A picked Hindi voice leaves other languages to ElevenLabs, not to a Kokoro that isn't there.
	store.DB.Exec("insert into settings(key, value) values('voice_default', 'maya_ritvik') on conflict(key) do update set value=excluded.value")
	t.Setenv("ELEVENLABS_API_KEY", "k")
	if v := VoiceFor(1, "en"); v != alice {
		t.Errorf("English voice = %q, want ElevenLabs'", v)
	}
	t.Setenv("STUDIO37_KOKORO_PYTHON", "python3")
	if v := VoiceFor(1, "en"); v != "af_heart" {
		t.Errorf("English voice = %q, want Kokoro's", v)
	}
	if v := VoiceFor(1, "de"); v != alice {
		t.Errorf("German voice = %q, want ElevenLabs'", v)
	}
	if v, _ := ResolveVoice(1, "es", "santa"); v != "em_santa" {
		t.Errorf("Spanish Santa = %q", v)
	}

	// A one-language voice never becomes the default for all of them.
	store.DB.Exec("insert into tenants(id, name) values(1, 'Course37')")
	for _, lang := range []string{"", "en"} {
		v, err := saveBrandVoice(1, "maya_ritvik", false, map[string]any{"name": "Ritvik", "language": lang, "is_default": true})
		if err != nil || v.(map[string]any)["language"] != "hi" {
			t.Errorf("saved for %q = %v, %v", lang, v, err)
		}
	}

	// ElevenLabs down: the free voices stay in the picker. Up: a new take drops the free voice's timings.
	status := 500
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); w.Write([]byte("mp3")) }))
	defer srv.Close()
	old := elevenURL
	elevenURL = srv.URL
	defer func() { elevenURL = old }()
	vs, err := ListVoices(httptest.NewRequest("GET", "/api/voices", nil))
	if err != nil || len(vs.([]map[string]any)) != len(kokoroVoices)+len(mayaVoices) {
		t.Errorf("offline voices = %v, %v", vs, err)
	}
	status = 200
	out := t.TempDir() + "/vo.mp3"
	os.WriteFile(out+".segments.json", []byte("[]"), 0o644)
	if err := Voice(1, 1, "Hello.", alice, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out + ".segments.json"); err == nil {
		t.Error("old timings kept")
	}
}
