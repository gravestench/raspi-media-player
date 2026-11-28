package app

import (
	"errors"
	"net/http"

	"github.com/dylanknuth/raspi-media-player/internal/audio"
)

func (a *application) audioReady(w http.ResponseWriter, r *http.Request) *Identity {
	identity := a.requireAdmin(w, r)
	if identity == nil {
		return nil
	}
	if a.audio == nil {
		writeError(w, http.StatusServiceUnavailable, "audio_unavailable", "audio control requires the Pi player")
		return nil
	}
	return identity
}
func (a *application) audioStatus(w http.ResponseWriter, r *http.Request) {
	if a.audioReady(w, r) == nil {
		return
	}
	status, err := a.audio.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "audio_status_failed", "audio output status unavailable")
		return
	}
	writeJSON(w, http.StatusOK, status)
}
func (a *application) audioScan(w http.ResponseWriter, r *http.Request) {
	if a.audioReady(w, r) == nil {
		return
	}
	status, err := a.audio.Scan(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "audio_scan_failed", "Bluetooth scan failed; check adapter and pairing mode")
		return
	}
	writeJSON(w, http.StatusOK, status)
}
func (a *application) audioSelect(w http.ResponseWriter, r *http.Request) {
	identity := a.audioReady(w, r)
	if identity == nil {
		return
	}
	var request struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := a.audio.Select(r.Context(), request.Name, identity.Session.User.ID); err != nil {
		a.audioMutationError(w, err)
		return
	}
	a.audioStatus(w, r)
}
func (a *application) audioFallback(w http.ResponseWriter, r *http.Request) {
	identity := a.audioReady(w, r)
	if identity == nil {
		return
	}
	var request struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if err := a.audio.SetLocalFallback(r.Context(), request.Name, identity.Session.User.ID); err != nil {
		a.audioMutationError(w, err)
		return
	}
	a.audioStatus(w, r)
}
func (a *application) audioPair(w http.ResponseWriter, r *http.Request) {
	a.audioDeviceAction(w, r, a.audioPairOperation)
}
func (a *application) audioConnect(w http.ResponseWriter, r *http.Request) {
	a.audioDeviceAction(w, r, a.audioConnectOperation)
}
func (a *application) audioDisconnect(w http.ResponseWriter, r *http.Request) {
	a.audioDeviceAction(w, r, a.audioDisconnectOperation)
}
func (a *application) audioForget(w http.ResponseWriter, r *http.Request) {
	a.audioDeviceAction(w, r, a.audioForgetOperation)
}
func (a *application) audioPairOperation(r *http.Request, address string) error {
	return a.audio.Pair(r.Context(), address)
}
func (a *application) audioConnectOperation(r *http.Request, address string) error {
	return a.audio.Connect(r.Context(), address)
}
func (a *application) audioDisconnectOperation(r *http.Request, address string) error {
	return a.audio.Disconnect(r.Context(), address)
}
func (a *application) audioForgetOperation(r *http.Request, address string) error {
	return a.audio.Forget(r.Context(), address)
}
func (a *application) audioDeviceAction(w http.ResponseWriter, r *http.Request, operation func(*http.Request, string) error) {
	identity := a.audioReady(w, r)
	if identity == nil {
		return
	}
	var request struct {
		Address string `json:"address"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	changePreferred := false
	fallback := "auto"
	if r.URL.Path == "/api/v1/admin/audio/disconnect" || r.URL.Path == "/api/v1/admin/audio/device" {
		status, err := a.audio.Status(r.Context())
		if err != nil {
			a.audioMutationError(w, err)
			return
		}
		if status.Preferred == audio.BluetoothOutput(request.Address) {
			changePreferred = true
			for _, device := range status.LocalDevices {
				if device.Name == status.Fallback {
					fallback = status.Fallback
					break
				}
			}
		}
	}
	if err := operation(r, request.Address); err != nil {
		a.audioMutationError(w, err)
		return
	}
	if changePreferred {
		if err := a.audio.Select(r.Context(), fallback, identity.Session.User.ID); err != nil {
			a.audioMutationError(w, err)
			return
		}
	}
	a.audioStatus(w, r)
}
func (a *application) audioMutationError(w http.ResponseWriter, err error) {
	if errors.Is(err, audio.ErrUnknownOutput) {
		writeError(w, http.StatusUnprocessableEntity, "unknown_output", err.Error())
		return
	}
	writeError(w, http.StatusConflict, "audio_operation_failed", err.Error())
}
