package maintenance

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var ErrNotAudioOutput = errors.New("device does not offer Bluetooth audio output")
var bluetoothAddress = regexp.MustCompile(`^[0-9A-F]{2}(:[0-9A-F]{2}){5}$`)

type BluetoothDevice struct {
	Address   string `json:"address"`
	Name      string `json:"name"`
	Paired    bool   `json:"paired"`
	Trusted   bool   `json:"trusted"`
	Connected bool   `json:"connected"`
	Audio     bool   `json:"audio"`
}
type BluetoothStatus struct {
	Available bool              `json:"available"`
	Error     string            `json:"error,omitempty"`
	Devices   []BluetoothDevice `json:"devices"`
}
type BluetoothRunner interface {
	Run(context.Context, ...string) (string, error)
}
type BluetoothManager struct{ Runner BluetoothRunner }
type commandBluetoothRunner struct{}

func (commandBluetoothRunner) Run(ctx context.Context, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "bluetoothctl", args...)
	output, err := command.CombinedOutput()
	if err != nil {
		return "", err
	}
	return string(output), nil
}
func (m *BluetoothManager) run(ctx context.Context, args ...string) (string, error) {
	runner := m.Runner
	if runner == nil {
		runner = commandBluetoothRunner{}
	}
	return runner.Run(ctx, args...)
}
func validBluetoothAddress(address string) bool { return bluetoothAddress.MatchString(address) }

func (m *BluetoothManager) Status(ctx context.Context) (BluetoothStatus, error) {
	state := BluetoothStatus{Devices: []BluetoothDevice{}}
	show, err := m.run(ctx, "show")
	if err != nil || !strings.Contains(show, "Controller ") {
		state.Error = "Bluetooth adapter unavailable"
		return state, nil
	}
	state.Available = true
	serviceCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	service := exec.CommandContext(serviceCtx, "systemctl", "is-active", "--quiet", "bluealsa.service")
	if err := service.Run(); err != nil {
		state.Error = "BlueALSA service unavailable; Bluetooth audio playback is disabled"
	}
	listed, err := m.run(ctx, "devices")
	if err != nil {
		return state, errors.New("bluetooth device list unavailable")
	}
	for _, line := range strings.Split(listed, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), " ", 3)
		if len(parts) < 3 || parts[0] != "Device" || !validBluetoothAddress(parts[1]) {
			continue
		}
		device, err := m.device(ctx, parts[1])
		if err != nil {
			continue
		}
		if device.Name == "" {
			device.Name = parts[2]
		}
		state.Devices = append(state.Devices, device)
	}
	return state, nil
}

func (m *BluetoothManager) Scan(ctx context.Context) (BluetoothStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// BlueZ scans for the requested duration, then stops discovery on command exit.
	_, err := m.run(ctx, "--timeout", "10", "scan", "on")
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return BluetoothStatus{}, errors.New("bluetooth scan failed")
	}
	return m.Status(ctx)
}

func (m *BluetoothManager) device(ctx context.Context, address string) (BluetoothDevice, error) {
	if !validBluetoothAddress(address) {
		return BluetoothDevice{}, errors.New("invalid Bluetooth address")
	}
	output, err := m.run(ctx, "info", address)
	if err != nil {
		return BluetoothDevice{}, errors.New("bluetooth device unavailable")
	}
	device := BluetoothDevice{Address: address}
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "Name:"):
			device.Name = strings.TrimSpace(strings.TrimPrefix(line, "Name:"))
		case strings.HasPrefix(line, "Alias:") && device.Name == "":
			device.Name = strings.TrimSpace(strings.TrimPrefix(line, "Alias:"))
		case line == "Paired: yes":
			device.Paired = true
		case line == "Trusted: yes":
			device.Trusted = true
		case line == "Connected: yes":
			device.Connected = true
		case strings.HasPrefix(line, "Icon:") && (strings.Contains(strings.ToLower(line), "audio-card") || strings.Contains(strings.ToLower(line), "audio-headset") || strings.Contains(strings.ToLower(line), "audio-headphones")):
			device.Audio = true
		case strings.HasPrefix(line, "UUID:") && (strings.Contains(strings.ToLower(line), "0000110b-") || strings.Contains(strings.ToLower(line), "audio sink")):
			device.Audio = true
		}
	}
	return device, nil
}

func (m *BluetoothManager) Pair(ctx context.Context, address string) error {
	device, err := m.device(ctx, address)
	if err != nil {
		return err
	}
	if !device.Audio {
		return ErrNotAudioOutput
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result, err := m.run(ctx, "--agent", "NoInputNoOutput", "--timeout", "25", "pair", address)
	if err != nil {
		return errors.New("pairing failed or requires a PIN/confirmation; use a speaker with button pairing")
	}
	if !strings.Contains(strings.ToLower(result), "pairing successful") && !strings.Contains(strings.ToLower(result), "already paired") {
		return errors.New("pairing did not complete; put the speaker in pairing mode and retry")
	}
	if err := m.Trust(ctx, address); err != nil {
		return err
	}
	return m.Connect(ctx, address)
}
func (m *BluetoothManager) Trust(ctx context.Context, address string) error {
	return m.mutate(ctx, address, "trust", "trust succeeded")
}
func (m *BluetoothManager) Connect(ctx context.Context, address string) error {
	return m.mutate(ctx, address, "connect", "connection successful")
}
func (m *BluetoothManager) Disconnect(ctx context.Context, address string) error {
	return m.mutate(ctx, address, "disconnect", "successful")
}
func (m *BluetoothManager) Forget(ctx context.Context, address string) error {
	return m.mutate(ctx, address, "remove", "removed")
}
func (m *BluetoothManager) mutate(ctx context.Context, address, command, success string) error {
	if !validBluetoothAddress(address) {
		return errors.New("invalid Bluetooth address")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	output, err := m.run(ctx, command, address)
	if err != nil {
		return fmt.Errorf("bluetooth %s failed", command)
	}
	if !strings.Contains(strings.ToLower(output), success) {
		return fmt.Errorf("bluetooth %s did not complete", command)
	}
	return nil
}
