package network

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

type fakeController struct {
	mode              string
	ssid              string
	activateCount     int
	connectCount      int
	disabledSSID      string
	connectErr        error
	alternateSSID     string
	alternateCount    int
	alternateOnlyAuto bool
	alternateDelay    time.Duration
}

func (f *fakeController) Status(context.Context) (Status, error) {
	return Status{Mode: f.mode, SSID: f.ssid}, nil
}

func (f *fakeController) ActivateHotspot(context.Context) error {
	f.activateCount++
	f.mode = "hotspot"
	return nil
}

func (f *fakeController) Connect(_ context.Context, _ string) error {
	f.connectCount++
	if f.connectErr != nil {
		return f.connectErr
	}
	f.mode = "client"
	return nil
}

func (f *fakeController) ConnectAlternate(_ context.Context, _ string, onlyAuto bool) (string, error) {
	f.alternateCount++
	f.alternateOnlyAuto = onlyAuto
	if f.alternateDelay > 0 {
		time.Sleep(f.alternateDelay)
	}
	if f.alternateSSID != "" {
		f.mode = "client"
		f.ssid = f.alternateSSID
	}
	return f.alternateSSID, nil
}

func (f *fakeController) DisableAutoconnect(_ context.Context, ssid string) error {
	f.disabledSSID = ssid
	return nil
}

func TestRecoveryStartsHotspotAfterNoSavedWiFiConnects(t *testing.T) {
	controller := &fakeController{mode: "disconnected"}
	recovery := NewRecovery(controller, filepath.Join(t.TempDir(), "pending.json"), 30*time.Second, 2*time.Minute)
	start := time.Now()
	if err := recovery.Step(context.Background(), start); err != nil {
		t.Fatal(err)
	}
	if controller.activateCount != 0 {
		t.Fatal("hotspot started before saved Wi-Fi had time to connect")
	}
	if err := recovery.Step(context.Background(), start.Add(31*time.Second)); err != nil {
		t.Fatal(err)
	}
	if controller.alternateCount != 1 || !controller.alternateOnlyAuto || controller.activateCount != 1 || controller.mode != "hotspot" {
		t.Fatalf("hotspot was not started after timeout: %#v", controller)
	}
}

func TestRecoveryTriesAnotherSavedNetworkBeforeHotspot(t *testing.T) {
	controller := &fakeController{mode: "disconnected", alternateSSID: "Home"}
	recovery := NewRecovery(controller, filepath.Join(t.TempDir(), "pending.json"), 30*time.Second, 2*time.Minute)
	start := time.Now()
	_ = recovery.Step(context.Background(), start)
	if err := recovery.Step(context.Background(), start.Add(31*time.Second)); err != nil {
		t.Fatal(err)
	}
	if controller.alternateCount != 1 || !controller.alternateOnlyAuto || controller.activateCount != 0 || controller.mode != "client" {
		t.Fatalf("another saved network was not tried before hotspot: %#v", controller)
	}
}

func TestRecoveryStartsHotspotAfterConnectedWiFiDrops(t *testing.T) {
	controller := &fakeController{mode: "client"}
	recovery := NewRecovery(controller, filepath.Join(t.TempDir(), "pending.json"), 30*time.Second, 2*time.Minute)
	start := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	_ = recovery.Step(context.Background(), start)
	controller.mode = "disconnected"
	_ = recovery.Step(context.Background(), start.Add(time.Second))
	_ = recovery.Step(context.Background(), start.Add(32*time.Second))
	if controller.activateCount != 1 {
		t.Fatalf("lost Wi-Fi did not start fallback hotspot: %#v", controller)
	}
}

func TestFailedHandoffReturnsToHotspot(t *testing.T) {
	controller := &fakeController{mode: "hotspot", connectErr: errors.New("bad password")}
	recovery := NewRecovery(controller, filepath.Join(t.TempDir(), "pending.json"), 30*time.Second, 2*time.Minute)
	if err := recovery.BeginConnect("Cafe"); err != nil {
		t.Fatal(err)
	}
	if err := recovery.Step(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if controller.connectCount != 1 || controller.activateCount != 1 || controller.disabledSSID != "Cafe" || recovery.Pending() != "" {
		t.Fatalf("failed handoff did not recover: %#v, pending=%q", controller, recovery.Pending())
	}
}

func TestFailedHandoffKeepsWorkingAlternateWithoutConfirmation(t *testing.T) {
	controller := &fakeController{mode: "hotspot", connectErr: errors.New("bad password"), alternateSSID: "Home"}
	recovery := NewRecovery(controller, filepath.Join(t.TempDir(), "pending.json"), 30*time.Second, 2*time.Minute)
	if err := recovery.BeginConnect("Cafe"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := recovery.Step(context.Background(), start); err != nil {
		t.Fatal(err)
	}
	if controller.alternateCount != 1 || controller.alternateOnlyAuto || controller.activateCount != 0 || controller.mode != "client" || recovery.Pending() != "" {
		t.Fatalf("another saved network was not tried before hotspot: %#v, pending=%q", controller, recovery.Pending())
	}
	if err := recovery.Step(context.Background(), start.Add(121*time.Second)); err != nil {
		t.Fatal(err)
	}
	if controller.activateCount != 0 || controller.disabledSSID != "Cafe" || controller.mode != "client" {
		t.Fatalf("working alternate was discarded without confirmation: %#v", controller)
	}
}

func TestSuccessfulHandoffKeepsWiFiWithoutPhoneConfirmation(t *testing.T) {
	controller := &fakeController{mode: "hotspot"}
	recovery := NewRecovery(controller, filepath.Join(t.TempDir(), "pending.json"), 30*time.Second, 2*time.Minute)
	start := time.Now()
	if err := recovery.BeginConnect("Isolated Cafe"); err != nil {
		t.Fatal(err)
	}
	if err := recovery.Step(context.Background(), start); err != nil {
		t.Fatal(err)
	}
	if recovery.Pending() != "" || controller.mode != "client" {
		t.Fatalf("successful handoff still awaits confirmation: %#v, pending=%q", controller, recovery.Pending())
	}
	if err := recovery.Step(context.Background(), start.Add(121*time.Second)); err != nil {
		t.Fatal(err)
	}
	if controller.activateCount != 0 || controller.disabledSSID != "" || controller.mode != "client" {
		t.Fatalf("successful Wi-Fi connection was rolled back: %#v", controller)
	}
}

func TestConfirmAfterSuccessfulHandoffIsHarmless(t *testing.T) {
	controller := &fakeController{mode: "hotspot", ssid: "Home"}
	recovery := NewRecovery(controller, filepath.Join(t.TempDir(), "pending.json"), 30*time.Second, 2*time.Minute)
	_ = recovery.BeginConnect("Home")
	_ = recovery.Step(context.Background(), time.Now())
	if err := recovery.Confirm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if controller.activateCount != 0 || controller.mode != "client" || recovery.Pending() != "" {
		t.Fatalf("confirm changed an automatically kept connection: %#v", controller)
	}
}

func TestConfirmRejectsConnectionStillInProgress(t *testing.T) {
	controller := &fakeController{mode: "hotspot"}
	recovery := NewRecovery(controller, filepath.Join(t.TempDir(), "pending.json"), 30*time.Second, 2*time.Minute)
	if err := recovery.BeginConnect("Home"); err != nil {
		t.Fatal(err)
	}
	if err := recovery.Confirm(context.Background()); err == nil {
		t.Fatal("confirmed a connection before it was attempted")
	}
}

func TestDaemonRestartKeepsWorkingWiFiDuringHandoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pending.json")
	first := NewRecovery(&fakeController{mode: "hotspot"}, path, 30*time.Second, 2*time.Minute)
	if err := first.BeginConnect("Home"); err != nil {
		t.Fatal(err)
	}
	controller := &fakeController{mode: "client", ssid: "Home"}
	restarted := NewRecovery(controller, path, 30*time.Second, 2*time.Minute)
	if err := restarted.Step(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if controller.activateCount != 0 || controller.disabledSSID != "" || controller.mode != "client" || restarted.Pending() != "" {
		t.Fatalf("restart discarded working Wi-Fi: %#v, pending=%q", controller, restarted.Pending())
	}
}

func TestDaemonRestartRestoresHotspotWhenHandoffDidNotConnect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pending.json")
	first := NewRecovery(&fakeController{mode: "hotspot"}, path, 30*time.Second, 2*time.Minute)
	if err := first.BeginConnect("Home"); err != nil {
		t.Fatal(err)
	}
	controller := &fakeController{mode: "disconnected"}
	restarted := NewRecovery(controller, path, 30*time.Second, 2*time.Minute)
	if err := restarted.Step(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if controller.activateCount != 1 || controller.disabledSSID != "Home" || restarted.Pending() != "" {
		t.Fatalf("restart did not recover hotspot: %#v, pending=%q", controller, restarted.Pending())
	}
}
