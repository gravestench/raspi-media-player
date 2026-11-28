package app

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/dylanknuth/raspi-media-player/internal/network"
)

type testNetworkService struct {
	savedSSID     string
	savedPassword string
	connectSSID   string
	confirmed     bool
}

func (*testNetworkService) Snapshot(context.Context) (network.Snapshot, error) {
	return network.Snapshot{Status: network.Status{Mode: "hotspot", Hostname: "jukebox-abcde", HotspotSSID: "Jukebox-abcde", Address: "10.42.0.1"}}, nil
}
func (*testNetworkService) Scan(context.Context) ([]network.AvailableNetwork, error) { return nil, nil }
func (s *testNetworkService) Save(_ context.Context, ssid, password string, _ bool) error {
	s.savedSSID, s.savedPassword = ssid, password
	return nil
}
func (*testNetworkService) Forget(context.Context, string) error { return nil }
func (s *testNetworkService) Connect(ssid string) error          { s.connectSSID = ssid; return nil }
func (s *testNetworkService) Confirm(context.Context) error      { s.confirmed = true; return nil }

func TestNetworkAdminRequiresLoginAndCSRFWithoutLeakingPasswords(t *testing.T) {
	var logs bytes.Buffer
	service := &testNetworkService{}
	handler := testHandler(t, &logs, Options{SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1, Network: service})
	setup := authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password","access_mode":"open"}`, nil, "")
	if setup.Code != http.StatusCreated {
		t.Fatalf("setup returned %d: %s", setup.Code, setup.Body.String())
	}
	admin := decodeAuth(t, setup)
	cookies := sessionCookies(setup)
	unauthenticated := authRequest(t, handler, http.MethodGet, "/api/v1/admin/network", "", nil, "")
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous network status returned %d", unauthenticated.Code)
	}
	status := authRequest(t, handler, http.MethodGet, "/api/v1/admin/network", "", cookies, "")
	if status.Code != http.StatusOK || !bytes.Contains(status.Body.Bytes(), []byte(`"hotspot_ssid":"Jukebox-abcde"`)) {
		t.Fatalf("admin status returned %d: %s", status.Code, status.Body.String())
	}
	requestBody := `{"ssid":"Café:Guest ☕","password":"correct horse battery","hidden":false}`
	noCSRF := authRequest(t, handler, http.MethodPut, "/api/v1/admin/network", requestBody, cookies, "")
	if noCSRF.Code != http.StatusForbidden {
		t.Fatalf("network update without CSRF returned %d", noCSRF.Code)
	}
	saved := authRequest(t, handler, http.MethodPut, "/api/v1/admin/network", requestBody, cookies, admin.CSRFToken)
	if saved.Code != http.StatusNoContent || service.savedSSID != "Café:Guest ☕" || service.savedPassword != "correct horse battery" {
		t.Fatalf("network update failed: %d %s", saved.Code, saved.Body.String())
	}
	if bytes.Contains(status.Body.Bytes(), []byte("correct horse battery")) || bytes.Contains(logs.Bytes(), []byte("correct horse battery")) {
		t.Fatal("Wi-Fi password leaked to status or logs")
	}
	shortPassword := authRequest(t, handler, http.MethodPut, "/api/v1/admin/network", `{"ssid":"Cafe","password":"short"}`, cookies, admin.CSRFToken)
	if shortPassword.Code != http.StatusUnprocessableEntity {
		t.Fatalf("short Wi-Fi password returned %d", shortPassword.Code)
	}
	connecting := authRequest(t, handler, http.MethodPost, "/api/v1/admin/network/connect", `{"ssid":"Café:Guest ☕"}`, cookies, admin.CSRFToken)
	if connecting.Code != http.StatusAccepted || service.connectSSID != "Café:Guest ☕" {
		t.Fatalf("connect returned %d with SSID %q", connecting.Code, service.connectSSID)
	}
	confirmed := authRequest(t, handler, http.MethodPost, "/api/v1/admin/network/confirm", `{}`, cookies, admin.CSRFToken)
	if confirmed.Code != http.StatusOK || !service.confirmed {
		t.Fatalf("confirm returned %d", confirmed.Code)
	}
}

func TestNetworkAdminRejectsNonAdmin(t *testing.T) {
	var logs bytes.Buffer
	handler := testHandler(t, &logs, Options{SetupRequired: true, ArgonMemory: 1024, ArgonIterations: 1, Network: &testNetworkService{}})
	_ = authRequest(t, handler, http.MethodPost, "/api/v1/setup/complete", `{"username":"Admin","password":"admin-password","password_confirmation":"admin-password","access_mode":"open"}`, nil, "")
	signup := authRequest(t, handler, http.MethodPost, "/api/v1/auth/signup", `{"username":"Member","password":"member-password","password_confirmation":"member-password"}`, nil, "")
	if signup.Code != http.StatusCreated {
		t.Fatalf("member signup returned %d", signup.Code)
	}
	denied := authRequest(t, handler, http.MethodGet, "/api/v1/admin/network", "", sessionCookies(signup), "")
	if denied.Code != http.StatusForbidden {
		t.Fatalf("member network status returned %d", denied.Code)
	}
}
