package network

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCaptivePortalDirectsPhoneToWiFiSetup(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "http://example.com/generate_204", nil)
	response := httptest.NewRecorder()
	PortalHandler().ServeHTTP(response, request)
	if response.Code != http.StatusFound {
		t.Fatalf("portal returned %d, want redirect", response.Code)
	}
	if location := response.Header().Get("Location"); location != "http://10.42.0.1:8080/wifi-setup.html" {
		t.Fatalf("portal directed phone to %q", location)
	}
}
