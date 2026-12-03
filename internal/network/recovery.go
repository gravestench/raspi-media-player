package network

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type WiFiController interface {
	Status(context.Context) (Status, error)
	ActivateHotspot(context.Context) error
	Connect(context.Context, string) error
	ConnectAlternate(context.Context, string, bool) (string, error)
	DisableAutoconnect(context.Context, string) error
}

type pendingHandoff struct {
	SSID     string    `json:"ssid"`
	Phase    string    `json:"phase"`
	Deadline time.Time `json:"deadline,omitempty"`
}

type Recovery struct {
	mu                sync.Mutex
	controller        WiFiController
	statePath         string
	reconnectAfter    time.Duration
	confirmWithin     time.Duration
	disconnectedSince time.Time
	pending           *pendingHandoff
	restartPending    bool
}

func NewRecovery(controller WiFiController, statePath string, reconnectAfter, confirmWithin time.Duration) *Recovery {
	r := &Recovery{controller: controller, statePath: statePath, reconnectAfter: reconnectAfter, confirmWithin: confirmWithin}
	if data, err := os.ReadFile(statePath); err == nil {
		r.restartPending = true
		var pending pendingHandoff
		if json.Unmarshal(data, &pending) == nil {
			r.pending = &pending
		}
	}
	return r
}

func (r *Recovery) Pending() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending == nil {
		return ""
	}
	return r.pending.SSID
}

func (r *Recovery) BeginConnect(ssid string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending != nil {
		return errors.New("a Wi-Fi connection attempt is already in progress")
	}
	if ssid == "" {
		return errors.New("Wi-Fi name is required")
	}
	r.pending = &pendingHandoff{SSID: ssid, Phase: "queued"}
	if err := r.writePending(); err != nil {
		r.pending = nil
		return err
	}
	return nil
}

func (r *Recovery) Confirm(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending == nil || r.pending.Phase != "awaiting_confirmation" {
		return errors.New("no Wi-Fi connection is awaiting confirmation")
	}
	status, err := r.controller.Status(ctx)
	if err != nil {
		return err
	}
	if status.Mode != "client" || status.SSID != r.pending.SSID {
		return errors.New("Pi is not connected to the target Wi-Fi")
	}
	if !time.Now().Before(r.pending.Deadline) {
		return errors.New("Wi-Fi confirmation window expired")
	}
	return r.clearPending()
}

func (r *Recovery) Step(ctx context.Context, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.restartPending {
		if err := r.restoreHotspot(ctx); err != nil {
			return err
		}
		r.restartPending = false
		return r.clearPending()
	}
	if r.pending != nil {
		switch r.pending.Phase {
		case "queued":
			if err := r.controller.Connect(ctx, r.pending.SSID); err != nil {
				if disableErr := r.controller.DisableAutoconnect(ctx, r.pending.SSID); disableErr != nil {
					log.Printf("disable failed Wi-Fi autoconnect: %v", disableErr)
				}
				alternateSSID, alternateErr := r.controller.ConnectAlternate(ctx, r.pending.SSID, false)
				if alternateErr != nil {
					log.Printf("connect to another saved Wi-Fi: %v", alternateErr)
				}
				if alternateSSID != "" {
					r.pending.SSID = alternateSSID
					r.pending.Phase = "awaiting_confirmation"
					r.pending.Deadline = time.Now().Add(r.confirmWithin)
					return r.writePending()
				}
				if fallbackErr := r.controller.ActivateHotspot(ctx); fallbackErr != nil {
					return fmt.Errorf("connect failed: %v; fallback failed: %w", err, fallbackErr)
				}
				return r.clearPending()
			}
			r.pending.Phase = "awaiting_confirmation"
			r.pending.Deadline = time.Now().Add(r.confirmWithin)
			return r.writePending()
		case "awaiting_confirmation":
			if now.Before(r.pending.Deadline) {
				return nil
			}
			if err := r.restoreHotspot(ctx); err != nil {
				return err
			}
			return r.clearPending()
		}
	}
	status, err := r.controller.Status(ctx)
	if err != nil {
		return err
	}
	if status.Mode == "client" || status.Mode == "hotspot" {
		r.disconnectedSince = time.Time{}
		return nil
	}
	if r.disconnectedSince.IsZero() {
		r.disconnectedSince = now
		return nil
	}
	if now.Sub(r.disconnectedSince) >= r.reconnectAfter {
		alternateSSID, alternateErr := r.controller.ConnectAlternate(ctx, "", true)
		if alternateErr != nil {
			log.Printf("retry saved Wi-Fi before hotspot: %v", alternateErr)
		}
		if alternateSSID != "" {
			r.disconnectedSince = time.Time{}
			return nil
		}
		if err := r.controller.ActivateHotspot(ctx); err != nil {
			return err
		}
		r.disconnectedSince = time.Time{}
	}
	return nil
}

func (r *Recovery) restoreHotspot(ctx context.Context) error {
	if r.pending != nil {
		if err := r.controller.DisableAutoconnect(ctx, r.pending.SSID); err != nil {
			// An unsaved or already-deleted profile cannot be disabled, but the
			// fallback hotspot must still be restored.
			log.Printf("disable Wi-Fi autoconnect during fallback: %v", err)
		}
	}
	return r.controller.ActivateHotspot(ctx)
}

func (r *Recovery) Run(ctx context.Context) error {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if err := r.Step(ctx, time.Now()); err != nil && ctx.Err() == nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r *Recovery) writePending() error {
	if err := os.MkdirAll(filepath.Dir(r.statePath), 0750); err != nil {
		return err
	}
	data, err := json.Marshal(r.pending)
	if err != nil {
		return err
	}
	temporary := r.statePath + ".tmp"
	if err := os.WriteFile(temporary, data, 0600); err != nil {
		return err
	}
	return os.Rename(temporary, r.statePath)
}

func (r *Recovery) clearPending() error {
	if err := os.Remove(r.statePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r.pending = nil
	return nil
}
