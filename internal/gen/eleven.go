// Package gen calls the media generators: Gemini for images and video, ElevenLabs for voice, sound effects and music,
// and Kokoro for free voiceovers on this computer.
package gen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/Shaitrish/37studio/internal/costs"
	"github.com/Shaitrish/37studio/internal/files"
	"github.com/Shaitrish/37studio/internal/httpapi"
	"github.com/Shaitrish/37studio/internal/store"
	"github.com/Shaitrish/37studio/internal/textutil"
)

// ElevenLabs: voiceover (TTS), sound effects and music. All three return MP3 bytes.
var elevenURL = "https://api.elevenlabs.io"

func eleven(method, path string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, elevenURL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	return elevenSend(req)
}

// elevenSend signs one request with the ElevenLabs key and returns the reply, or ElevenLabs' own error.
func elevenSend(req *http.Request) ([]byte, error) {
	key := os.Getenv("ELEVENLABS_API_KEY")
	if key == "" {
		return nil, errors.New("ELEVENLABS_API_KEY is not set: add your ElevenLabs key in Settings → AI services")
	}
	req.Header.Set("xi-api-key", key)
	res, err := geminiClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err == nil && res.StatusCode >= 300 {
		err = fmt.Errorf("elevenlabs %d: %s", res.StatusCode, textutil.Tail(string(raw), 400))
	}
	return raw, err
}

// Voice speaks a script: a Kokoro or Maya voice on this computer, an Edge voice at Microsoft, any other at ElevenLabs.
func Voice(pid, tenant int64, text, voice, out string) error {
	if IsKokoroVoice(voice) {
		return kokoroVoice(pid, tenant, text, voice, out)
	}
	if IsMayaVoice(voice) {
		return mayaVoice(pid, tenant, text, voice, out)
	}
	if IsEdgeVoice(voice) {
		return edgeVoice(pid, tenant, text, voice, out)
	}
	if voice == "" {
		return errors.New("no voice configured: pick one in Settings → AI services")
	}
	audio, err := eleven("POST", "/v1/text-to-speech/"+voice+"?output_format=mp3_44100_128",
		map[string]any{"text": text, "model_id": store.Setting("voice_model")})
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, audio, 0o644); err != nil {
		return err
	}
	os.Remove(out + ".segments.json") // a free voice's timings, if it spoke this file before
	chars := float64(len([]rune(text)))
	costs.Record("elevenlabs", pid, tenant, "voice "+store.Setting("voice_model"), chars, chars/1000*store.SettingF("voice_price_per_1k"), out)
	return nil
}

func SFX(pid, tenant int64, prompt string, seconds float64, out string) error {
	body := map[string]any{"text": prompt}
	if seconds > 0 {
		body["duration_seconds"] = seconds
	}
	audio, err := eleven("POST", "/v1/sound-generation", body)
	if err == nil {
		err = os.WriteFile(out, audio, 0o644)
	}
	if err != nil {
		return err
	}
	sec := files.MediaSeconds(out)
	costs.Record("elevenlabs", pid, tenant, "sound effect", sec, sec*store.SettingF("sfx_price_per_sec"), out)
	return nil
}

func Music(pid, tenant int64, prompt string, seconds float64, out string) error {
	ms := int(max(seconds, 3) * 1000) // the API's minimum is 3 s
	audio, err := eleven("POST", "/v1/music", map[string]any{"prompt": prompt, "music_length_ms": ms})
	if err == nil {
		err = os.WriteFile(out, audio, 0o644)
	}
	if err != nil {
		return err
	}
	sec := files.MediaSeconds(out)
	costs.Record("elevenlabs", pid, tenant, "music", sec, sec/60*store.SettingF("music_price_per_min"), out)
	return nil
}

// ListVoices feeds the voice pickers: Kokoro's, Maya's and Edge's voices once they are set up, then the ElevenLabs account's.
func ListVoices(r *http.Request) (any, error) {
	out := freeVoices()
	if len(out) > 0 && os.Getenv("ELEVENLABS_API_KEY") == "" {
		return out, nil
	}
	raw, err := eleven("GET", "/v2/voices?page_size=100", nil)
	if err != nil && len(out) > 0 {
		log.Print("listing ElevenLabs voices: ", err) // offline, or a bad key: the free ones still work
		return out, nil
	}
	if err != nil {
		return nil, httpapi.Bad(err.Error())
	}
	var res struct {
		Voices []struct {
			ID      string            `json:"voice_id"`
			Name    string            `json:"name"`
			Labels  map[string]string `json:"labels"`
			Preview string            `json:"preview_url"`
		} `json:"voices"`
	}
	json.Unmarshal(raw, &res)
	for _, v := range res.Voices {
		out = append(out, map[string]any{"id": v.ID, "name": v.Name, "language": v.Labels["language"],
			"gender": v.Labels["gender"], "use": v.Labels["use_case"], "preview": v.Preview})
	}
	return out, nil
}
