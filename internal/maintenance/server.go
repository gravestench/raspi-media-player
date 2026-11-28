package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/dylanknuth/raspi-media-player/internal/network"
)

const SocketPath = "/run/raspi-media-player-maint.sock"

type UpgradeOperations interface {
	Status() UpdateStatus
	Check(ctx context.Context, channel string) (Candidate, error)
	StartInstall(ctx context.Context, candidate Candidate) error
}

type Server struct {
	Upgrades  UpgradeOperations
	Bluetooth BluetoothOperations
}

type BluetoothOperations interface {
	Status(context.Context) (BluetoothStatus, error)
	Scan(context.Context) (BluetoothStatus, error)
	Pair(context.Context, string) error
	Connect(context.Context, string) error
	Disconnect(context.Context, string) error
	Forget(context.Context, string) error
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /bluetooth/status", func(w http.ResponseWriter, r *http.Request) {
		if s.Bluetooth == nil {
			writeHelperError(w, http.StatusServiceUnavailable, "Bluetooth unavailable")
			return
		}
		status, err := s.Bluetooth.Status(r.Context())
		if err != nil {
			writeHelperError(w, http.StatusServiceUnavailable, "Bluetooth status unavailable")
			return
		}
		writeHelperJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("POST /bluetooth/scan", func(w http.ResponseWriter, r *http.Request) {
		if s.Bluetooth == nil {
			writeHelperError(w, http.StatusServiceUnavailable, "Bluetooth unavailable")
			return
		}
		status, err := s.Bluetooth.Scan(r.Context())
		if err != nil {
			writeHelperError(w, http.StatusServiceUnavailable, "Bluetooth scan failed")
			return
		}
		writeHelperJSON(w, http.StatusOK, status)
	})
	for _, operation := range []struct {
		path string
		run  func(context.Context, string) error
	}{
		{"pair", func(ctx context.Context, address string) error { return s.Bluetooth.Pair(ctx, address) }},
		{"connect", func(ctx context.Context, address string) error { return s.Bluetooth.Connect(ctx, address) }},
		{"disconnect", func(ctx context.Context, address string) error { return s.Bluetooth.Disconnect(ctx, address) }},
		{"forget", func(ctx context.Context, address string) error { return s.Bluetooth.Forget(ctx, address) }},
	} {
		mux.HandleFunc("POST /bluetooth/"+operation.path, func(w http.ResponseWriter, r *http.Request) {
			if s.Bluetooth == nil {
				writeHelperError(w, http.StatusServiceUnavailable, "Bluetooth unavailable")
				return
			}
			var request struct {
				Address string `json:"address"`
			}
			if !decodeHelperJSON(w, r, &request) {
				return
			}
			if !validBluetoothAddress(request.Address) {
				writeHelperError(w, http.StatusBadRequest, "invalid Bluetooth address")
				return
			}
			if err := operation.run(r.Context(), request.Address); err != nil {
				writeHelperError(w, http.StatusConflict, err.Error())
				return
			}
			writeHelperJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})
	}
	mux.HandleFunc("GET /update/status", func(w http.ResponseWriter, _ *http.Request) {
		writeHelperJSON(w, http.StatusOK, s.Upgrades.Status())
	})
	mux.HandleFunc("POST /update/check", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Channel string `json:"channel"`
		}
		if !decodeHelperJSON(w, r, &request) {
			return
		}
		if !validChannel(request.Channel) {
			writeHelperError(w, http.StatusBadRequest, "choose stable or edge")
			return
		}
		candidate, err := s.Upgrades.Check(r.Context(), request.Channel)
		if err != nil {
			writeHelperError(w, http.StatusServiceUnavailable, "release check unavailable")
			return
		}
		writeHelperJSON(w, http.StatusOK, candidate)
	})
	mux.HandleFunc("POST /update/install", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Channel string `json:"channel"`
			Version string `json:"version"`
			Commit  string `json:"commit"`
		}
		if !decodeHelperJSON(w, r, &request) {
			return
		}
		if !validChannel(request.Channel) || request.Version == "" || !validCommit(request.Commit) {
			writeHelperError(w, http.StatusBadRequest, "invalid release identity")
			return
		}
		candidate, err := s.Upgrades.Check(r.Context(), request.Channel)
		if err != nil {
			writeHelperError(w, http.StatusServiceUnavailable, "release check unavailable")
			return
		}
		if !candidate.Newer || candidate.Version != request.Version || !strings.EqualFold(candidate.Commit, request.Commit) {
			writeHelperError(w, http.StatusConflict, ErrStaleRelease.Error())
			return
		}
		if err := s.Upgrades.StartInstall(r.Context(), candidate); err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, ErrUpgradeConflict) || errors.Is(err, ErrStaleRelease) {
				status = http.StatusConflict
			}
			writeHelperError(w, status, err.Error())
			return
		}
		writeHelperJSON(w, http.StatusAccepted, map[string]string{"status": "starting"})
	})
	return mux
}

func (s *Server) ServeUnix(ctx context.Context, path string, groupID int) error {
	return network.ServeUnix(ctx, path, groupID, s.Handler())
}

func validChannel(channel string) bool { return channel == "stable" || channel == "edge" }

func decodeHelperJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeHelperError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeHelperError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}

func writeHelperJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeHelperError(w http.ResponseWriter, status int, message string) {
	writeHelperJSON(w, status, map[string]string{"error": message})
}
