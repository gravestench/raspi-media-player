package network

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

type Snapshot struct {
	Status
	Saved       []SavedNetwork `json:"saved"`
	PendingSSID string         `json:"pending_ssid,omitempty"`
}

type Service interface {
	Snapshot(context.Context) (Snapshot, error)
	Scan(context.Context) ([]AvailableNetwork, error)
	Save(context.Context, string, string, bool) error
	Forget(context.Context, string) error
	Connect(string) error
	Confirm(context.Context) error
}

type ControllerService struct {
	Manager  *Manager
	Recovery *Recovery
}

func (s *ControllerService) Snapshot(ctx context.Context) (Snapshot, error) {
	status, err := s.Manager.Status(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	saved, err := s.Manager.Saved(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Status: status, Saved: saved, PendingSSID: s.Recovery.Pending()}, nil
}

func (s *ControllerService) Scan(ctx context.Context) ([]AvailableNetwork, error) {
	return s.Manager.Scan(ctx)
}

func (s *ControllerService) Save(ctx context.Context, ssid, password string, hidden bool) error {
	return s.Manager.Save(ctx, ssid, password, hidden)
}

func (s *ControllerService) Forget(ctx context.Context, ssid string) error {
	return s.Manager.Forget(ctx, ssid)
}

func (s *ControllerService) Connect(ssid string) error {
	if err := validateWiFi(ssid, ""); err != nil {
		return err
	}
	return s.Recovery.BeginConnect(ssid)
}

func (s *ControllerService) Confirm(ctx context.Context) error {
	return s.Recovery.Confirm(ctx)
}

func DaemonHandler(service Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		value, err := service.Snapshot(r.Context())
		writeDaemonResponse(w, value, err)
	})
	mux.HandleFunc("GET /scan", func(w http.ResponseWriter, r *http.Request) {
		value, err := service.Scan(r.Context())
		writeDaemonResponse(w, value, err)
	})
	mux.HandleFunc("POST /save", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SSID     string `json:"ssid"`
			Password string `json:"password"`
			Hidden   bool   `json:"hidden"`
		}
		if !readDaemonBody(w, r, &body) {
			return
		}
		if err := validateWiFi(body.SSID, body.Password); err != nil {
			writeDaemonResponse(w, nil, err)
			return
		}
		writeDaemonResponse(w, nil, service.Save(r.Context(), body.SSID, body.Password, body.Hidden))
	})
	mux.HandleFunc("POST /connect", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SSID string `json:"ssid"`
		}
		if !readDaemonBody(w, r, &body) {
			return
		}
		writeDaemonResponse(w, nil, service.Connect(body.SSID))
	})
	mux.HandleFunc("DELETE /forget", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SSID string `json:"ssid"`
		}
		if !readDaemonBody(w, r, &body) {
			return
		}
		writeDaemonResponse(w, nil, service.Forget(r.Context(), body.SSID))
	})
	mux.HandleFunc("POST /confirm", func(w http.ResponseWriter, r *http.Request) {
		writeDaemonResponse(w, nil, service.Confirm(r.Context()))
	})
	return mux
}

func readDaemonBody(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		http.Error(w, "invalid network request", http.StatusBadRequest)
		return false
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		http.Error(w, "invalid network request", http.StatusBadRequest)
		return false
	}
	return true
}

func writeDaemonResponse(w http.ResponseWriter, value any, err error) {
	if err != nil {
		status := http.StatusServiceUnavailable
		if errors.Is(err, io.EOF) {
			status = http.StatusBadRequest
		}
		http.Error(w, err.Error(), status)
		return
	}
	if value == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
