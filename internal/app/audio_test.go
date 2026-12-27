package app

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/dylanknuth/raspi-media-player/internal/playback"
	"github.com/dylanknuth/raspi-media-player/internal/player"
	"github.com/dylanknuth/raspi-media-player/internal/settings"
)

type audioSwitchPlayer struct {
	*player.Fake
	selected string
}

func (p *audioSwitchPlayer) SetAudioDevice(_ context.Context, value string) error {
	p.selected = value
	return nil
}

func testAudioDevices(t *testing.T, output ...*audioSwitchPlayer) (http.Handler, []*http.Cookie, string) {
	t.Helper()
	command := filepath.Join(t.TempDir(), "aplay")
	script := `#!/bin/sh
cat <<'EOF'
**** List of PLAYBACK Hardware Devices ****
card 0: vc4hdmi0 [vc4-hdmi-0], device 0: MAI PCM i2s-hifi-0 [MAI PCM i2s-hifi-0]
card 2: Headphones [bcm2835 Headphones], device 0: bcm2835 Headphones [bcm2835 Headphones]
card 3: CODEC [USB Audio CODEC], device 0: USB Audio [USB Audio]
EOF
`
	if err := os.WriteFile(command, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(command)+":"+os.Getenv("PATH"))
	var logs bytes.Buffer
	options := Options{
		SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1,
		Settings: []settings.Definition{{Key: "audio_device", Label: "Audio output", Category: "Playback", Type: "audio_device", Value: "alsa/plughw:CARD=Headphones,DEV=0"}},
	}
	if len(output) > 0 {
		options.Playback = playback.New(slog.Default(), nil, output[0])
	}
	handler := testHandler(t, &logs, options)
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password"}`, nil, "")
	if setup.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", setup.Code, setup.Body.String())
	}
	return handler, sessionCookies(setup), decodeAuth(t, setup).CSRFToken
}

func TestAdminAudioSelectionAppliesWithoutServiceRestart(t *testing.T) {
	output := &audioSwitchPlayer{Fake: player.NewFake()}
	handler, cookies, csrf := testAudioDevices(t, output)
	response := authRequest(t, handler, http.MethodPut, "/api/v1/admin/settings/audio_device", `{"value":"alsa/plughw:CARD=CODEC,DEV=0"}`, cookies, csrf)
	if response.Code != http.StatusOK {
		t.Fatalf("save: %d %s", response.Code, response.Body.String())
	}
	if output.selected != "alsa/plughw:CARD=CODEC,DEV=0" || !bytes.Contains(response.Body.Bytes(), []byte(`"restart_required":false`)) {
		t.Fatalf("output=%q response=%s", output.selected, response.Body.String())
	}
}

func TestAdminAudioDevicesListsReadableAvailableOutputs(t *testing.T) {
	handler, cookies, _ := testAudioDevices(t)
	unauthorized := authRequest(t, handler, http.MethodGet, "/api/v1/admin/audio-devices", "", nil, "")
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", unauthorized.Code)
	}
	response := authRequest(t, handler, http.MethodGet, "/api/v1/admin/audio-devices", "", cookies, "")
	if response.Code != http.StatusOK {
		t.Fatalf("list: %d %s", response.Code, response.Body.String())
	}
	var body struct {
		Devices []struct{ Value, Name string } `json:"devices"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := []struct{ Value, Name string }{
		{"auto", "System default"},
		{"alsa/plughw:CARD=vc4hdmi0,DEV=0", "HDMI port 1"},
		{"alsa/plughw:CARD=Headphones,DEV=0", "Headphone jack"},
		{"alsa/plughw:CARD=CODEC,DEV=0", "USB audio (USB Audio CODEC)"},
	}
	if len(body.Devices) != len(want) {
		t.Fatalf("devices = %+v", body.Devices)
	}
	for index, device := range body.Devices {
		if device.Value != want[index].Value || device.Name != want[index].Name {
			t.Errorf("device %d = %+v, want %+v", index, device, want[index])
		}
	}
}

func TestAdminRejectsAudioOutputNotCurrentlyAvailable(t *testing.T) {
	handler, cookies, csrf := testAudioDevices(t)
	response := authRequest(t, handler, http.MethodPut, "/api/v1/admin/settings/audio_device", `{"value":"alsa/plughw:CARD=Missing,DEV=0"}`, cookies, csrf)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown audio output: %d %s", response.Code, response.Body.String())
	}
	selected := authRequest(t, handler, http.MethodPut, "/api/v1/admin/settings/audio_device", `{"value":"alsa/plughw:CARD=CODEC,DEV=0"}`, cookies, csrf)
	if selected.Code != http.StatusOK {
		t.Fatalf("USB audio output: %d %s", selected.Code, selected.Body.String())
	}
}
