package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/dylanknuth/raspi-media-player/internal/audio"
	"github.com/dylanknuth/raspi-media-player/internal/maintenance"
	"github.com/dylanknuth/raspi-media-player/internal/player"
)

type fakeAudioService struct {
	selected  string
	err       error
	status    *audio.Status
	actionErr error
}

func (f *fakeAudioService) Status(context.Context) (audio.Status, error) {
	if f.status != nil {
		return *f.status, nil
	}
	return audio.Status{Preferred: "auto", Active: "auto", Fallback: "auto", LocalDevices: []player.AudioDevice{{Name: "auto", Description: "System default"}}, Bluetooth: maintenance.BluetoothStatus{Error: "Bluetooth adapter unavailable"}}, nil
}
func (f *fakeAudioService) Scan(ctx context.Context) (audio.Status, error) { return f.Status(ctx) }
func (f *fakeAudioService) Select(_ context.Context, name, _ string) error {
	f.selected = name
	return f.err
}
func (f *fakeAudioService) SetLocalFallback(context.Context, string, string) error { return f.err }
func (f *fakeAudioService) Pair(context.Context, string) error                     { return f.err }
func (f *fakeAudioService) Connect(context.Context, string) error                  { return f.err }
func (f *fakeAudioService) Disconnect(context.Context, string) error               { return f.actionErr }
func (f *fakeAudioService) Forget(context.Context, string) error                   { return f.actionErr }

func TestAdminAudioAuthCSRFAndLocalStatus(t *testing.T) {
	var logs bytes.Buffer
	service := &fakeAudioService{}
	handler := testHandler(t, &logs, Options{SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1, Audio: service})
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password","access_mode":"open"}`, nil, "")
	admin := decodeAuth(t, setup)
	cookies := sessionCookies(setup)
	if response := authRequest(t, handler, http.MethodGet, "/api/v1/admin/audio", "", nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous=%d", response.Code)
	}
	if response := authRequest(t, handler, http.MethodPut, "/api/v1/admin/audio/output", `{"name":"auto"}`, cookies, ""); response.Code != http.StatusForbidden {
		t.Fatalf("csrf=%d", response.Code)
	}
	if response := authRequest(t, handler, http.MethodPost, "/api/v1/admin/audio/scan", "", cookies, ""); response.Code != http.StatusForbidden {
		t.Fatalf("scan csrf=%d", response.Code)
	}
	if response := authRequest(t, handler, http.MethodPost, "/api/v1/admin/audio/scan", "", cookies, admin.CSRFToken); response.Code != http.StatusOK {
		t.Fatalf("authorized scan=%d", response.Code)
	}
	status := authRequest(t, handler, http.MethodGet, "/api/v1/admin/audio", "", cookies, "")
	if status.Code != http.StatusOK || !bytes.Contains(status.Body.Bytes(), []byte("Bluetooth adapter unavailable")) || !bytes.Contains(status.Body.Bytes(), []byte("local_devices")) {
		t.Fatalf("status=%d %s", status.Code, status.Body.String())
	}
	service.err = audio.ErrUnknownOutput
	selected := authRequest(t, handler, http.MethodPut, "/api/v1/admin/audio/output", `{"name":"alsa/bluealsa:DEV=AA:BB:CC:DD:EE:01,PROFILE=a2dp"}`, cookies, admin.CSRFToken)
	if selected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown=%d %s", selected.Code, selected.Body.String())
	}
	service.err = nil
	selected = authRequest(t, handler, http.MethodPut, "/api/v1/admin/audio/output", `{"name":"auto"}`, cookies, admin.CSRFToken)
	if selected.Code != http.StatusOK || service.selected != "auto" {
		t.Fatalf("select=%d %s", selected.Code, selected.Body.String())
	}
	service.err = errors.New("offline")
	paired := authRequest(t, handler, http.MethodPost, "/api/v1/admin/audio/pair", `{"address":"AA:BB:CC:DD:EE:01"}`, cookies, admin.CSRFToken)
	if paired.Code != http.StatusConflict || !bytes.Contains(paired.Body.Bytes(), []byte("offline")) {
		t.Fatalf("pair=%d %s", paired.Code, paired.Body.String())
	}
}

func TestAdminAudioFailedForgetKeepsPreferredSpeaker(t *testing.T) {
	var logs bytes.Buffer
	service := &fakeAudioService{status: &audio.Status{Preferred: audio.BluetoothOutput("AA:BB:CC:DD:EE:01"), Fallback: "alsa/default"}, actionErr: errors.New("remove failed")}
	handler := testHandler(t, &logs, Options{SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1, Audio: service})
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password","access_mode":"open"}`, nil, "")
	admin := decodeAuth(t, setup)
	response := authRequest(t, handler, http.MethodDelete, "/api/v1/admin/audio/device", `{"address":"AA:BB:CC:DD:EE:01"}`, sessionCookies(setup), admin.CSRFToken)
	if response.Code != http.StatusConflict || service.selected != "" {
		t.Fatalf("status=%d selected=%q", response.Code, service.selected)
	}
}

func TestAdminAudioForgetUsesAutoWhenSavedFallbackIsGone(t *testing.T) {
	var logs bytes.Buffer
	service := &fakeAudioService{status: &audio.Status{
		Preferred:    audio.BluetoothOutput("AA:BB:CC:DD:EE:01"),
		Fallback:     "alsa/missing",
		LocalDevices: []player.AudioDevice{{Name: "auto", Description: "System default"}},
	}}
	handler := testHandler(t, &logs, Options{SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1, Audio: service})
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password","access_mode":"open"}`, nil, "")
	admin := decodeAuth(t, setup)
	response := authRequest(t, handler, http.MethodDelete, "/api/v1/admin/audio/device", `{"address":"AA:BB:CC:DD:EE:01"}`, sessionCookies(setup), admin.CSRFToken)
	if response.Code != http.StatusOK || service.selected != "auto" {
		t.Fatalf("status=%d selected=%q body=%s", response.Code, service.selected, response.Body.String())
	}
}
