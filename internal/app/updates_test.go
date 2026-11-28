package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/dylanknuth/raspi-media-player/internal/maintenance"
	"github.com/dylanknuth/raspi-media-player/internal/settings"
)

type fakeMaintenanceService struct {
	checked string
	install int
	err     error
}

func (f *fakeMaintenanceService) Status(context.Context) (maintenance.UpdateStatus, error) {
	if f.err != nil {
		return maintenance.UpdateStatus{}, f.err
	}
	return maintenance.UpdateStatus{Phase: "idle"}, nil
}
func (f *fakeMaintenanceService) Check(_ context.Context, channel string) (maintenance.Candidate, error) {
	f.checked = channel
	if f.err != nil {
		return maintenance.Candidate{}, f.err
	}
	return maintenance.Candidate{Channel: channel, Version: "v1.2.3", Commit: "abc123def456", Newer: true}, nil
}
func (f *fakeMaintenanceService) Install(_ context.Context, _, _, _ string) error {
	f.install++
	return f.err
}

func TestUpdateAdminRequiresAuthenticationAndCSRF(t *testing.T) {
	var logs bytes.Buffer
	service := &fakeMaintenanceService{}
	handler := testHandler(t, &logs, Options{SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1, Maintenance: service, Settings: []settings.Definition{{Key: "update_channel", Value: "stable"}}})
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password","access_mode":"open"}`, nil, "")
	admin := decodeAuth(t, setup)
	cookies := sessionCookies(setup)
	if response := authRequest(t, handler, http.MethodGet, "/api/v1/admin/update", "", nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d", response.Code)
	}
	if response := authRequest(t, handler, http.MethodPost, "/api/v1/admin/update/check", `{"channel":"stable"}`, cookies, ""); response.Code != http.StatusForbidden {
		t.Fatalf("no CSRF status = %d", response.Code)
	}
	checked := authRequest(t, handler, http.MethodPost, "/api/v1/admin/update/check", `{"channel":"edge"}`, cookies, admin.CSRFToken)
	if checked.Code != http.StatusOK || service.checked != "edge" || !bytes.Contains(checked.Body.Bytes(), []byte(`"newer":true`)) {
		t.Fatalf("check failed: %d %s", checked.Code, checked.Body.String())
	}
	status := authRequest(t, handler, http.MethodGet, "/api/v1/admin/update", "", cookies, "")
	if status.Code != http.StatusOK || !bytes.Contains(status.Body.Bytes(), []byte(`"channel":"edge"`)) {
		t.Fatalf("selected channel was not saved: %d %s", status.Code, status.Body.String())
	}
	installed := authRequest(t, handler, http.MethodPost, "/api/v1/admin/update/install", `{"channel":"edge","version":"v1.2.3","commit":"abc123def456"}`, cookies, admin.CSRFToken)
	if installed.Code != http.StatusAccepted || service.install != 1 {
		t.Fatalf("install failed: %d %s", installed.Code, installed.Body.String())
	}
}

func TestUpdateAdminShowsHelperUnavailable(t *testing.T) {
	var logs bytes.Buffer
	handler := testHandler(t, &logs, Options{SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1, Maintenance: &fakeMaintenanceService{err: errors.New("socket offline")}})
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password","access_mode":"open"}`, nil, "")
	response := authRequest(t, handler, http.MethodGet, "/api/v1/admin/update", "", sessionCookies(setup), "")
	if response.Code != http.StatusServiceUnavailable || !bytes.Contains(response.Body.Bytes(), []byte("unavailable")) {
		t.Fatalf("status = %d %s", response.Code, response.Body.String())
	}
}

func TestUpdateChannelPersistsWhenGitHubCheckFails(t *testing.T) {
	var logs bytes.Buffer
	service := &fakeMaintenanceService{}
	handler := testHandler(t, &logs, Options{SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1, Maintenance: service, Settings: []settings.Definition{{Key: "update_channel", Value: "stable"}}})
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password","access_mode":"open"}`, nil, "")
	admin := decodeAuth(t, setup)
	service.err = errors.New("GitHub unavailable")
	checked := authRequest(t, handler, http.MethodPost, "/api/v1/admin/update/check", `{"channel":"edge"}`, sessionCookies(setup), admin.CSRFToken)
	if checked.Code != http.StatusServiceUnavailable {
		t.Fatalf("check status = %d", checked.Code)
	}
	service.err = nil
	status := authRequest(t, handler, http.MethodGet, "/api/v1/admin/update", "", sessionCookies(setup), "")
	if !bytes.Contains(status.Body.Bytes(), []byte(`"channel":"edge"`)) {
		t.Fatalf("channel was lost after a failed check: %s", status.Body.String())
	}
}
