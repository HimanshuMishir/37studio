package gen

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Shaitrish/37studio/internal/config"
	"github.com/Shaitrish/37studio/internal/store"
)

// noInstalls hides the voice engines set up on this computer, so a test sees only the ones it sets.
func noInstalls(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(k, t.TempDir())
	}
	for _, k := range []string{"STUDIO37_KOKORO_PYTHON", "STUDIO37_MAYA_PYTHON"} {
		t.Setenv(k, "")
	}
}

// Without an ElevenLabs key, Kokoro stands in where it speaks the language; a voice picked in Settings always wins.
func TestKokoroVoiceFor(t *testing.T) {
	config.DataDir = t.TempDir()
	store.Open()
	noInstalls(t)
	t.Setenv("ELEVENLABS_API_KEY", "")
	t.Setenv("STUDIO37_KOKORO_PYTHON", "python3")
	eleven := store.Setting("voice_default")
	want := func(lang, voice string) {
		t.Helper()
		if v := VoiceFor(1, lang); v != voice {
			t.Errorf("%s voice = %q, want %q", lang, v, voice)
		}
	}
	want("en", "af_heart")
	want("hi", "hf_alpha")
	want("de", eleven)                    // Kokoro has no German: the error should ask for a key, not read German in an American voice
	want("bn", store.Setting("voice_bn")) // nor Bangla

	store.DB.Exec("insert into settings(key, value) values('voice_default', 'bm_george')")
	want("en", "bm_george")
	want("hi", "hf_alpha")
	want("de", "")

	t.Setenv("ELEVENLABS_API_KEY", "k")
	want("en", "bm_george")
	store.DB.Exec("delete from settings where key='voice_default'")
	want("en", eleven)
}

// One voiceover end to end with a fake Python: the file, its sentence timings and a $0 line in the ledger.
func TestKokoroVoice(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || runtime.GOOS == "windows" {
		t.Skip("needs ffmpeg and a shell script as the fake Python")
	}
	dir := t.TempDir()
	config.DataDir = dir
	store.Open()
	noInstalls(t)
	store.DB.Exec("insert into tenants(id, name) values(1, 'Course37')")
	os.WriteFile(filepath.Join(dir, "silence.wav"), wav(), 0o644)
	fake := filepath.Join(dir, "python")
	os.WriteFile(fake, []byte(`#!/bin/sh
req=$(cat)
case "$req" in *fail*) echo "no such luck" >&2; exit 1;; esac
cp "`+dir+`/silence.wav" "$(echo "$req" | sed 's/.*"out":"\([^"]*\)".*/\1/')"
echo '{"segments": [{"start": 0, "end": 1, "text": "Hello."}]}'
`), 0o755)
	t.Setenv("STUDIO37_KOKORO_PYTHON", fake)
	t.Setenv("ELEVENLABS_API_KEY", "")

	out := filepath.Join(dir, "vo.mp3")
	if err := Voice(1, 1, "Hello.", "af_heart", out); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		t.Errorf("voiceover: %v", err)
	}
	var segs []segment
	raw, _ := os.ReadFile(out + ".segments.json")
	if json.Unmarshal(raw, &segs); len(segs) != 1 || segs[0].End != 1 {
		t.Errorf("timings = %s", raw)
	}
	if u, err := store.Row("select * from usage"); err != nil || u["provider"] != "kokoro" || store.Num(u["cost"]) != 0 {
		t.Errorf("ledger = %v, %v", u, err)
	}
	if err := Voice(1, 1, "fail", "af_heart", out); err == nil || !strings.Contains(err.Error(), "no such luck") {
		t.Errorf("failed run = %v, want Kokoro's own message", err)
	}
	if err := Revoice(1, 1, out, "af_heart", out); err == nil || !strings.Contains(err.Error(), "can't re-speak") {
		t.Errorf("revoice = %v", err)
	}

	// The picker works without a key, and a picked voice is saved with its own name and language.
	if vs, err := ListVoices(httptest.NewRequest("GET", "/api/voices", nil)); err != nil || len(vs.([]map[string]any)) != len(kokoroVoices) {
		t.Errorf("voices = %v, %v", vs, err)
	}
	r := httptest.NewRequest("POST", "/api/tenants/1/voices", bytes.NewReader([]byte(`{"voice_id":"hf_alpha"}`)))
	r.SetPathValue("id", "1")
	v, err := AddBrandVoice(r)
	if err != nil {
		t.Fatal(err)
	}
	if m := v.(map[string]any); m["name"] != "Alpha" || m["language"] != "hi" {
		t.Errorf("saved voice = %v", m)
	}
}

// Sentences split where a speaker pauses, not after "Dr." or a list number, and long ones stay under Kokoro's limit.
func TestKokoroSentences(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	text := "Ask Dr. Smith. 1. Open it! यह पहला है। यह दूसरा है।\n\nNo stop here\n\n" + strings.Repeat("word ", 100)
	cmd := exec.Command(py, "-c", "import json, sys, speech\nprint(json.dumps(speech.sentences(sys.argv[1])))", text)
	cmd.Env = append(os.Environ(), "PYTHONPATH=.", "PYTHONDONTWRITEBYTECODE=1")
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	json.Unmarshal(raw, &got)
	want := []string{"Ask Dr. Smith.", "1. Open it!", "यह पहला है।", "यह दूसरा है।", "No stop here"}
	if len(got) != 7 || strings.Join(got[:5], "|") != strings.Join(want, "|") || len(got[5]) > 400 {
		t.Errorf("sentences = %q", got)
	}
}

// An environment counts as set up only once Kokoro has spoken in it: a package that installs can still not work.
func TestKokoroReady(t *testing.T) {
	home := t.TempDir()
	for _, k := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} { // where each system's cache folder comes from
		t.Setenv(k, home)
	}
	t.Setenv("STUDIO37_KOKORO_PYTHON", "")
	venv := kokoroVenv()
	os.MkdirAll(filepath.Dir(venvPython(venv)), 0o755)
	os.WriteFile(venvPython(venv), nil, 0o755)
	if KokoroReady() {
		t.Error("ready before it has spoken")
	}
	os.WriteFile(filepath.Join(venv, voiceSpoke), nil, 0o644)
	if !KokoroReady() {
		t.Error("not ready after it has spoken")
	}
}
