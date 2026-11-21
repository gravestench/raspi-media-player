package network

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeService struct {
	snapshot      Snapshot
	savedSSID     string
	savedPassword string
}

func (f *fakeService) Snapshot(context.Context) (Snapshot, error)       { return f.snapshot, nil }
func (f *fakeService) Scan(context.Context) ([]AvailableNetwork, error) { return nil, nil }
func (f *fakeService) Save(_ context.Context, ssid, password string, _ bool) error {
	f.savedSSID, f.savedPassword = ssid, password
	return nil
}
func (f *fakeService) Forget(context.Context, string) error { return nil }
func (f *fakeService) Connect(string) error                 { return nil }
func (f *fakeService) Confirm(context.Context) error        { return nil }

func TestDaemonStatusReturnsNetworkStateWithoutPasswords(t *testing.T) {
	service := &fakeService{snapshot: Snapshot{
		Status: Status{Mode: "hotspot", Hostname: "jukebox-abcde", HotspotSSID: "Jukebox-abcde", Address: "10.42.0.1"},
		Saved:  []SavedNetwork{{UUID: "123", SSID: "Home"}},
	}}
	response := httptest.NewRecorder()
	DaemonHandler(service).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/status", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status returned %d: %s", response.Code, response.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["mode"] != "hotspot" || got["hotspot_ssid"] != "Jukebox-abcde" || bytes.Contains(response.Body.Bytes(), []byte("password")) {
		t.Fatalf("status leaked credentials or lost hotspot state: %s", response.Body.String())
	}
}

func TestDaemonSaveAcceptsExactSSIDAndPassword(t *testing.T) {
	service := &fakeService{}
	request := httptest.NewRequest(http.MethodPost, "/save", bytes.NewBufferString(`{"ssid":"Café:Guest ☕","password":"correct horse battery","hidden":false}`))
	response := httptest.NewRecorder()
	DaemonHandler(service).ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || service.savedSSID != "Café:Guest ☕" || service.savedPassword != "correct horse battery" {
		t.Fatalf("save failed: status=%d ssid=%q", response.Code, service.savedSSID)
	}
}
