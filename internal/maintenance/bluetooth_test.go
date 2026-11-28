package maintenance

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type bluetoothCall struct{ args []string }
type fakeBluetoothRunner struct {
	calls  []bluetoothCall
	output map[string]string
	err    map[string]error
}

func (f *fakeBluetoothRunner) Run(_ context.Context, args ...string) (string, error) {
	f.calls = append(f.calls, bluetoothCall{args})
	key := strings.Join(args, " ")
	return f.output[key], f.err[key]
}

func TestBluetoothRejectsMalformedAddress(t *testing.T) {
	f := &fakeBluetoothRunner{}
	m := &BluetoothManager{Runner: f}
	for _, address := range []string{"aa:bb:cc:dd:ee:ff", "AA:BB:CC:DD:EE:FF;reboot", "AA:BB:CC:DD:EE"} {
		if err := m.Connect(context.Background(), address); err == nil {
			t.Errorf("accepted %q", address)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("runner called: %#v", f.calls)
	}
}

func TestBluetoothListsOnlyAudioOutputs(t *testing.T) {
	f := &fakeBluetoothRunner{output: map[string]string{
		"show":                   "Controller 11:22:33:44:55:66 pi\n Powered: yes\n",
		"devices":                "Device AA:BB:CC:DD:EE:01 Kitchen Speaker\nDevice AA:BB:CC:DD:EE:02 Phone\nDevice AA:BB:CC:DD:EE:03 Mouse\n",
		"info AA:BB:CC:DD:EE:01": "Name: Kitchen Speaker\nPaired: yes\nTrusted: yes\nConnected: yes\nUUID: Audio Sink (0000110b-0000-1000-8000-00805f9b34fb)\n",
		"info AA:BB:CC:DD:EE:02": "Name: Phone\nIcon: audio-card\nPaired: yes\nUUID: Audio Source (0000110a-0000-1000-8000-00805f9b34fb)\n",
		"info AA:BB:CC:DD:EE:03": "Name: Mouse\nPaired: yes\nUUID: Human Interface Device (00001124-0000-1000-8000-00805f9b34fb)\n",
	}}
	state, err := (&BluetoothManager{Runner: f, ServiceReady: func(context.Context) bool { return true }, PCMList: func(context.Context) (string, error) {
		return "bluealsa:DEV=AA:BB:CC:DD:EE:01,PROFILE=a2dp\n Kitchen Speaker, playback\nbluealsa:DEV=AA:BB:CC:DD:EE:02,PROFILE=a2dp\n Phone, capture\n", nil
	}}).Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !state.Available || len(state.Devices) != 3 || !state.Devices[0].Audio || !state.Devices[0].Ready || state.Devices[1].Audio || state.Devices[1].Ready || state.Devices[2].Audio {
		t.Fatalf("state: %#v", state)
	}
}

func TestBluetoothPairRunsAgentAndRequiresAudio(t *testing.T) {
	address := "AA:BB:CC:DD:EE:01"
	f := &fakeBluetoothRunner{output: map[string]string{
		"info " + address: "Name: Speaker\nUUID: Audio Sink (0000110b-0000-1000-8000-00805f9b34fb)\n",
		"--agent NoInputNoOutput --timeout 25 pair " + address: "Pairing successful",
		"trust " + address:   "trust succeeded",
		"connect " + address: "Connection successful",
	}}
	m := &BluetoothManager{Runner: f}
	if err := m.Pair(context.Background(), address); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 4 || strings.Join(f.calls[1].args, " ") != "--agent NoInputNoOutput --timeout 25 pair "+address {
		t.Fatalf("calls: %#v", f.calls)
	}
	f.err = map[string]error{"--agent NoInputNoOutput --timeout 25 pair " + address: context.DeadlineExceeded}
	if err := m.Pair(context.Background(), address); err == nil || !strings.Contains(err.Error(), "PIN") {
		t.Fatalf("timeout: %v", err)
	}
	f.output["info "+address] = "Name: Phone\nUUID: Audio Source (0000110a-0000-1000-8000-00805f9b34fb)\n"
	if err := m.Pair(context.Background(), address); !errors.Is(err, ErrNotAudioOutput) {
		t.Fatalf("non audio: %v", err)
	}
}

func TestBluetoothForgetOnlyAddress(t *testing.T) {
	f := &fakeBluetoothRunner{output: map[string]string{"remove AA:BB:CC:DD:EE:01": "Device has been removed"}}
	if err := (&BluetoothManager{Runner: f}).Forget(context.Background(), "AA:BB:CC:DD:EE:01"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || strings.Join(f.calls[0].args, " ") != "remove AA:BB:CC:DD:EE:01" {
		t.Fatalf("calls: %#v", f.calls)
	}
}

type blockingBluetoothRunner struct {
	entered   chan struct{}
	release   chan struct{}
	connected chan struct{}
}

func (b *blockingBluetoothRunner) Run(_ context.Context, args ...string) (string, error) {
	if len(args) > 0 && args[0] == "--timeout" {
		close(b.entered)
		<-b.release
		return "Discovery started", nil
	}
	if len(args) > 0 && args[0] == "connect" {
		close(b.connected)
		return "Connection successful", nil
	}
	if len(args) > 0 && args[0] == "show" {
		return "Controller 11:22:33:44:55:66 pi\n Powered: yes", nil
	}
	return "", nil
}
func TestBluetoothSerializesMutations(t *testing.T) {
	runner := &blockingBluetoothRunner{entered: make(chan struct{}), release: make(chan struct{}), connected: make(chan struct{})}
	m := &BluetoothManager{Runner: runner}
	go func() { _, _ = m.Scan(context.Background()) }()
	select {
	case <-runner.entered:
	case <-time.After(time.Second):
		t.Fatal("scan did not start")
	}
	go func() { _ = m.Connect(context.Background(), "AA:BB:CC:DD:EE:01") }()
	select {
	case <-runner.connected:
		t.Fatal("connect interleaved with scan")
	case <-time.After(30 * time.Millisecond):
	}
	close(runner.release)
	select {
	case <-runner.connected:
	case <-time.After(time.Second):
		t.Fatal("connect did not follow scan")
	}
}
