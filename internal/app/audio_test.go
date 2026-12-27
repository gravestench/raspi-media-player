package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/dylanknuth/raspi-media-player/internal/settings"
)

func testAudioDevices(t *testing.T) (http.Handler, []*http.Cookie, string) {
	t.Helper()
	command := filepath.Join(t.TempDir(), "aplay")
	output := `#!/bin/sh
cat <<'EOF'
**** List of PLAYBACK Hardware Devices ****
card 0: vc4hdmi0 [vc4-hdmi-0], device 0: MAI PCM i2s-hifi-0 [MAI PCM i2s-hifi-0]
card 2: Headphones [bcm2835 Headphones], device 0: bcm2835 Headphones [bcm2835 Headphones]
card 3: CODEC [USB Audio CODEC], device 0: USB Audio [USB Audio]
EOF
`
	if err := os.WriteFile(command, []byte(output), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(command)+":"+os.Getenv("PATH"))
	var logs bytes.Buffer
	handler := testHandler(t, &logs, Options{
		SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1,
		Settings: []settings.Definition{{Key: "audio_device", Label: "Audio output", Category: "Playback", Type: "audio_device", Value: "alsa/plughw:CARD=Headphones,DEV=0"}},
	})
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password"}`, nil, "")
	if setup.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", setup.Code, setup.Body.String())
	}
	return handler, sessionCookies(setup), decodeAuth(t, setup).CSRFToken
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
