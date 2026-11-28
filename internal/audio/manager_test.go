package audio

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dylanknuth/raspi-media-player/internal/maintenance"
	"github.com/dylanknuth/raspi-media-player/internal/player"
)

type fakeStore map[string]string

func (f fakeStore) Value(_ context.Context, key string) (string, error)  { return f[key], nil }
func (f fakeStore) Set(_ context.Context, key, value, user string) error { f[key] = value; return nil }

type fakeOutput struct {
	active  string
	changes []string
	failFor string
}

func (f *fakeOutput) AudioDevices(context.Context) ([]player.AudioDevice, error) {
	return []player.AudioDevice{{Name: "alsa/default", Description: "Default"}, {Name: "alsa/hw:0,0", Description: "Headphones"}}, nil
}
func (f *fakeOutput) SetAudioDevice(_ context.Context, name string) error {
	if name == f.failFor {
		return errors.New("audio output failed")
	}
	f.active = name
	f.changes = append(f.changes, name)
	return nil
}
func (f *fakeOutput) CurrentAudioDevice(context.Context) (string, error) { return f.active, nil }

type fakeBluetooth struct {
	state      maintenance.BluetoothStatus
	connects   int
	connectErr error
}

func (f *fakeBluetooth) BluetoothStatus(context.Context) (maintenance.BluetoothStatus, error) {
	return f.state, nil
}
func (f *fakeBluetooth) BluetoothScan(context.Context) (maintenance.BluetoothStatus, error) {
	return f.state, nil
}
func (f *fakeBluetooth) BluetoothPair(context.Context, string) error { return nil }
func (f *fakeBluetooth) BluetoothConnect(_ context.Context, _ string) error {
	f.connects++
	if f.connectErr == nil && len(f.state.Devices) > 0 {
		f.state.Devices[0].Connected = true
		f.state.Devices[0].Ready = true
	}
	return f.connectErr
}
func (f *fakeBluetooth) BluetoothDisconnect(context.Context, string) error { return nil }
func (f *fakeBluetooth) BluetoothForget(context.Context, string) error     { return nil }

const speaker = "AA:BB:CC:DD:EE:01"

func TestManagerSelectionPersistsAndValidates(t *testing.T) {
	store := fakeStore{"audio_device": "auto", "local_fallback_audio_device": "alsa/default"}
	output := &fakeOutput{}
	bt := &fakeBluetooth{state: maintenance.BluetoothStatus{Available: true, Devices: []maintenance.BluetoothDevice{{Address: speaker, Name: "Speaker", Paired: true, Audio: true, Connected: true, Ready: true}}}}
	m := &Manager{Settings: store, Output: output, Bluetooth: bt}
	name := BluetoothOutput(speaker)
	if err := m.Select(context.Background(), name, "admin"); err != nil {
		t.Fatal(err)
	}
	if store["audio_device"] != name || output.active != name {
		t.Fatalf("stored=%q active=%q", store["audio_device"], output.active)
	}
	if err := m.Select(context.Background(), BluetoothOutput("AA:BB:CC:DD:EE:02"), "admin"); !errors.Is(err, ErrUnknownOutput) {
		t.Fatalf("unknown=%v", err)
	}
	if err := m.SetLocalFallback(context.Background(), "alsa/hw:0,0", "admin"); err != nil || store["local_fallback_audio_device"] != "alsa/hw:0,0" {
		t.Fatalf("fallback=%q err=%v", store["local_fallback_audio_device"], err)
	}
}

func TestManagerFailedSpeakerSwitchDoesNotSavePreference(t *testing.T) {
	store := fakeStore{"audio_device": "alsa/default", "local_fallback_audio_device": "alsa/default"}
	output := &fakeOutput{active: "alsa/default", failFor: BluetoothOutput(speaker)}
	bt := &fakeBluetooth{state: maintenance.BluetoothStatus{Available: true, Devices: []maintenance.BluetoothDevice{{Address: speaker, Paired: true, Audio: true, Connected: true, Ready: true}}}}
	m := &Manager{Settings: store, Output: output, Bluetooth: bt, InitialActive: "alsa/default"}
	if err := m.Select(context.Background(), BluetoothOutput(speaker), "admin"); err == nil {
		t.Fatal("speaker switch unexpectedly succeeded")
	}
	if store["audio_device"] != "alsa/default" || output.active != "alsa/default" {
		t.Fatalf("saved=%q active=%q", store["audio_device"], output.active)
	}
}

func TestManagerFailedFallbackDoesNotSavePreference(t *testing.T) {
	store := fakeStore{"audio_device": BluetoothOutput(speaker), "local_fallback_audio_device": "alsa/default"}
	output := &fakeOutput{active: "alsa/default", failFor: "alsa/hw:0,0"}
	bt := &fakeBluetooth{state: maintenance.BluetoothStatus{Error: "Bluetooth adapter unavailable"}}
	m := &Manager{Settings: store, Output: output, Bluetooth: bt, InitialActive: "alsa/default"}
	if err := m.SetLocalFallback(context.Background(), "alsa/hw:0,0", "admin"); err == nil {
		t.Fatal("failed fallback unexpectedly succeeded")
	}
	if store["local_fallback_audio_device"] != "alsa/default" {
		t.Fatalf("saved fallback=%q", store["local_fallback_audio_device"])
	}
}

func TestManagerReconnectFallbackAndReturn(t *testing.T) {
	store := fakeStore{"audio_device": BluetoothOutput(speaker), "local_fallback_audio_device": "alsa/default"}
	output := &fakeOutput{active: BluetoothOutput(speaker)}
	bt := &fakeBluetooth{state: maintenance.BluetoothStatus{Available: true, Devices: []maintenance.BluetoothDevice{{Address: speaker, Paired: true, Audio: true}}}, connectErr: errors.New("offline")}
	now := time.Unix(100, 0)
	m := &Manager{Settings: store, Output: output, Bluetooth: bt, Now: func() time.Time { return now }}
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if bt.connects != 1 || output.active != "alsa/default" {
		t.Fatalf("connects=%d active=%q", bt.connects, output.active)
	}
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if bt.connects != 1 {
		t.Fatal("reconnect attempt ignored backoff")
	}
	now = now.Add(6 * time.Second)
	bt.connectErr = nil
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if output.active != BluetoothOutput(speaker) || bt.connects != 2 {
		t.Fatalf("active=%q connects=%d", output.active, bt.connects)
	}
	bt.state.Devices[0].Connected = false
	bt.connectErr = errors.New("offline")
	now = now.Add(time.Second)
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if output.active != "alsa/default" {
		t.Fatalf("repeated disconnect active=%q", output.active)
	}
}

func TestManagerLocalWhenAdapterUnavailable(t *testing.T) {
	m := &Manager{Settings: fakeStore{"audio_device": "auto"}, Output: &fakeOutput{}, Bluetooth: &fakeBluetooth{state: maintenance.BluetoothStatus{Error: "Bluetooth adapter unavailable"}}}
	status, err := m.Status(context.Background())
	if err != nil || len(status.LocalDevices) < 2 || status.Bluetooth.Available {
		t.Fatalf("status=%#v err=%v", status, err)
	}
}

func TestManagerFallsBackWhenBlueALSAStops(t *testing.T) {
	store := fakeStore{"audio_device": BluetoothOutput(speaker), "local_fallback_audio_device": "alsa/default"}
	output := &fakeOutput{active: BluetoothOutput(speaker)}
	bt := &fakeBluetooth{state: maintenance.BluetoothStatus{Available: true, Error: "BlueALSA service unavailable", Devices: []maintenance.BluetoothDevice{{Address: speaker, Audio: true, Paired: true, Connected: true}}}}
	m := &Manager{Settings: store, Output: output, Bluetooth: bt, InitialActive: BluetoothOutput(speaker)}
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if output.active != "alsa/default" || bt.connects != 0 {
		t.Fatalf("active=%q reconnects=%d", output.active, bt.connects)
	}
}

func TestManagerWaitsForBlueALSAPCM(t *testing.T) {
	store := fakeStore{"audio_device": BluetoothOutput(speaker), "local_fallback_audio_device": "alsa/default"}
	output := &fakeOutput{active: "alsa/default"}
	bt := &fakeBluetooth{state: maintenance.BluetoothStatus{Available: true, Devices: []maintenance.BluetoothDevice{{Address: speaker, Audio: true, Paired: true, Connected: true}}}}
	m := &Manager{Settings: store, Output: output, Bluetooth: bt, InitialActive: "alsa/default"}
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if output.active != "alsa/default" {
		t.Fatalf("audio switched before PCM ready: %q", output.active)
	}
	bt.state.Devices[0].Ready = true
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if output.active != BluetoothOutput(speaker) {
		t.Fatalf("audio did not return when PCM became ready: %q", output.active)
	}
}

func TestManagerRestoresSelectionAfterPlayerRestart(t *testing.T) {
	store := fakeStore{"audio_device": BluetoothOutput(speaker), "local_fallback_audio_device": "alsa/default"}
	output := &fakeOutput{active: BluetoothOutput(speaker)}
	bt := &fakeBluetooth{state: maintenance.BluetoothStatus{Available: true, Devices: []maintenance.BluetoothDevice{{Address: speaker, Paired: true, Audio: true, Connected: true, Ready: true}}}}
	m := &Manager{Settings: store, Output: output, Bluetooth: bt, InitialActive: BluetoothOutput(speaker)}
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	output.active = "alsa/default" // mpv process restarted using its original arguments.
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if output.active != BluetoothOutput(speaker) {
		t.Fatalf("restored output=%q", output.active)
	}
}
