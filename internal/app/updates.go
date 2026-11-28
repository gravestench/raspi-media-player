package app

import (
	"errors"
	"net/http"

	"github.com/dylanknuth/raspi-media-player/internal/maintenance"
)

func (a *application) updateReady(w http.ResponseWriter, r *http.Request) bool {
	if a.requireAdmin(w, r) == nil {
		return false
	}
	if a.maintenance == nil {
		writeError(w, http.StatusServiceUnavailable, "updates_unavailable", "software updates are unavailable on this installation")
		return false
	}
	return true
}

func (a *application) updateStatus(w http.ResponseWriter, r *http.Request) {
	if !a.updateReady(w, r) {
		return
	}
	status, err := a.maintenance.Status(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "updates_unavailable", "software updates are unavailable on this installation")
		return
	}
	channel, err := a.settings.Value(r.Context(), "update_channel")
	if err != nil || (channel != "stable" && channel != "edge") {
		channel = "stable"
	}
	writeJSON(w, http.StatusOK, map[string]any{"installed": a.build, "status": status, "channel": channel})
}

func (a *application) updateCheck(w http.ResponseWriter, r *http.Request) {
	if !a.updateReady(w, r) {
		return
	}
	identity := identityFromContext(r.Context())
	var request struct {
		Channel string `json:"channel"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if request.Channel != "stable" && request.Channel != "edge" {
		writeError(w, http.StatusBadRequest, "invalid_channel", "choose stable or edge")
		return
	}
	if err := a.settings.Set(r.Context(), "update_channel", request.Channel, identity.Session.User.ID); err != nil {
		a.internalError(w, r, "save update channel", err)
		return
	}
	candidate, err := a.maintenance.Check(r.Context(), request.Channel)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "update_check_failed", "GitHub release check is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, candidate)
}

func (a *application) updateInstall(w http.ResponseWriter, r *http.Request) {
	if !a.updateReady(w, r) {
		return
	}
	var request struct {
		Channel string `json:"channel"`
		Version string `json:"version"`
		Commit  string `json:"commit"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if request.Channel != "stable" && request.Channel != "edge" {
		writeError(w, http.StatusBadRequest, "invalid_channel", "choose stable or edge")
		return
	}
	if err := a.maintenance.Install(r.Context(), request.Channel, request.Version, request.Commit); err != nil {
		var httpError *maintenance.HTTPError
		if errors.As(err, &httpError) && httpError.Status == http.StatusConflict {
			writeError(w, http.StatusConflict, "update_conflict", "release changed or an upgrade is already running; check again")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "update_install_failed", "software upgrade could not start")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "starting"})
}
