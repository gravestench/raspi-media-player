package maintenance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeUpgradeOperations struct {
	candidate Candidate
	started   int
	err       error
}

func (f *fakeUpgradeOperations) Status() UpdateStatus { return UpdateStatus{Phase: "idle"} }
func (f *fakeUpgradeOperations) Check(context.Context, string) (Candidate, error) {
	if f.err != nil {
		return Candidate{}, f.err
	}
	return f.candidate, nil
}
func (f *fakeUpgradeOperations) StartInstall(_ context.Context, _ Candidate) error {
	if f.err != nil {
		return f.err
	}
	f.started++
	return nil
}

func TestMaintenanceServerRejectsStaleInstallAndInvalidChannel(t *testing.T) {
	backend := &fakeUpgradeOperations{candidate: Candidate{Channel: "stable", Version: "v1.2.3", Commit: "abc123def456", Newer: true}}
	handler := (&Server{Upgrades: backend}).Handler()
	for _, test := range []struct {
		path string
		body string
		want int
	}{
		{"/update/check", `{"channel":"other"}`, http.StatusBadRequest},
		{"/update/install", `{"channel":"stable","version":"v1.2.2","commit":"abc123def456"}`, http.StatusConflict},
		{"/update/install", `{"channel":"stable","version":"v1.2.3","commit":"abc123def456"}`, http.StatusAccepted},
	} {
		request := httptest.NewRequest(http.MethodPost, test.path, bytes.NewBufferString(test.body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != test.want {
			t.Fatalf("%s %s: got %d want %d: %s", test.path, test.body, response.Code, test.want, response.Body.String())
		}
	}
	if backend.started != 1 {
		t.Fatalf("started %d installs", backend.started)
	}
}

func TestMaintenanceServerReportsCheckFailure(t *testing.T) {
	handler := (&Server{Upgrades: &fakeUpgradeOperations{err: errors.New("GitHub unavailable")}}).Handler()
	request := httptest.NewRequest(http.MethodPost, "/update/check", bytes.NewBufferString(`{"channel":"edge"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}
	var body map[string]string
	if json.Unmarshal(response.Body.Bytes(), &body) != nil || body["error"] == "" {
		t.Fatalf("missing check error: %s", response.Body.String())
	}
}
