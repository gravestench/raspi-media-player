package app

import (
	"net/http"

	"github.com/dylanknuth/raspi-media-player/internal/network"
)

func (a *application) networkReady(w http.ResponseWriter, r *http.Request) bool {
	if a.requireAdmin(w, r) == nil {
		return false
	}
	if a.network == nil {
		writeError(w, http.StatusServiceUnavailable, "network_unavailable", "Wi-Fi management is available on supported Pi installations")
		return false
	}
	return true
}

func (a *application) networkStatus(w http.ResponseWriter, r *http.Request) {
	if !a.networkReady(w, r) {
		return
	}
	value, err := a.network.Snapshot(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "network_unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (a *application) networkScan(w http.ResponseWriter, r *http.Request) {
	if !a.networkReady(w, r) {
		return
	}
	value, err := a.network.Scan(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "network_scan_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"networks": value})
}

func (a *application) networkSave(w http.ResponseWriter, r *http.Request) {
	if !a.networkReady(w, r) {
		return
	}
	var request struct {
		SSID     string `json:"ssid"`
		Password string `json:"password"`
		Hidden   bool   `json:"hidden"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := network.ValidateWiFi(request.SSID, request.Password); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_wifi", err.Error())
		return
	}
	if err := a.network.Save(r.Context(), request.SSID, request.Password, request.Hidden); err != nil {
		writeError(w, http.StatusServiceUnavailable, "network_save_failed", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *application) networkForget(w http.ResponseWriter, r *http.Request) {
	if !a.networkReady(w, r) {
		return
	}
	var request struct {
		SSID string `json:"ssid"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := network.ValidateWiFi(request.SSID, ""); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_wifi", err.Error())
		return
	}
	if err := a.network.Forget(r.Context(), request.SSID); err != nil {
		writeError(w, http.StatusServiceUnavailable, "network_forget_failed", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *application) networkConnect(w http.ResponseWriter, r *http.Request) {
	if !a.networkReady(w, r) {
		return
	}
	var request struct {
		SSID string `json:"ssid"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := network.ValidateWiFi(request.SSID, ""); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_wifi", err.Error())
		return
	}
	if err := a.network.Connect(request.SSID); err != nil {
		writeError(w, http.StatusConflict, "network_connect_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "connecting"})
}

func (a *application) networkConfirm(w http.ResponseWriter, r *http.Request) {
	if !a.networkReady(w, r) {
		return
	}
	if err := a.network.Confirm(r.Context()); err != nil {
		writeError(w, http.StatusConflict, "network_confirm_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "connected"})
}
