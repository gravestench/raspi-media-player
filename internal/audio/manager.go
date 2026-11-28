package audio

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/dylanknuth/raspi-media-player/internal/maintenance"
	"github.com/dylanknuth/raspi-media-player/internal/player"
)

var ErrUnknownOutput = errors.New("audio output is not available or paired")

type Settings interface {
	Value(context.Context, string) (string, error)
	Set(context.Context, string, string, string) error
}
type Bluetooth interface {
	BluetoothStatus(context.Context) (maintenance.BluetoothStatus, error)
	BluetoothScan(context.Context) (maintenance.BluetoothStatus, error)
	BluetoothPair(context.Context, string) error
	BluetoothConnect(context.Context, string) error
	BluetoothDisconnect(context.Context, string) error
	BluetoothForget(context.Context, string) error
}
type Service interface {
	Status(context.Context) (Status, error)
	Scan(context.Context) (Status, error)
	Select(context.Context, string, string) error
	SetLocalFallback(context.Context, string, string) error
	Pair(context.Context, string) error
	Connect(context.Context, string) error
	Disconnect(context.Context, string) error
	Forget(context.Context, string) error
}
type Status struct {
	Preferred    string                      `json:"preferred"`
	Active       string                      `json:"active"`
	Fallback     string                      `json:"fallback"`
	LocalDevices []player.AudioDevice        `json:"local_devices"`
	Bluetooth    maintenance.BluetoothStatus `json:"bluetooth"`
}
type Manager struct {
	Settings      Settings
	Output        player.OutputController
	Bluetooth     Bluetooth
	InitialActive string
	Now           func() time.Time
	mu            sync.Mutex
	active        string
	nextAttempt   time.Time
	failures      int
}

func BluetoothOutput(address string) string { return "alsa/bluealsa:DEV=" + address + ",PROFILE=a2dp" }
func bluetoothAddress(name string) string {
	const prefix = "alsa/bluealsa:DEV="
	const suffix = ",PROFILE=a2dp"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return ""
	}
	address := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
	if len(address) != 17 {
		return ""
	}
	for i, c := range address {
		if i%3 == 2 {
			if c != ':' {
				return ""
			}
			continue
		}
		if !strings.ContainsRune("0123456789ABCDEF", c) {
			return ""
		}
	}
	return address
}
func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}
func (m *Manager) currentActive() string {
	if m.active == "" {
		m.active = m.InitialActive
	}
	if m.active == "" {
		m.active = "auto"
	}
	return m.active
}
func (m *Manager) preferences(ctx context.Context) (string, string, error) {
	preferred, err := m.Settings.Value(ctx, "audio_device")
	if err != nil {
		return "", "", err
	}
	fallback, err := m.Settings.Value(ctx, "local_fallback_audio_device")
	if err != nil {
		return "", "", err
	}
	if preferred == "" {
		preferred = "auto"
	}
	if fallback == "" {
		fallback = "auto"
	}
	return preferred, fallback, nil
}
func (m *Manager) btStatus(ctx context.Context) maintenance.BluetoothStatus {
	if m.Bluetooth == nil {
		return maintenance.BluetoothStatus{Error: "Bluetooth helper unavailable", Devices: []maintenance.BluetoothDevice{}}
	}
	state, err := m.Bluetooth.BluetoothStatus(ctx)
	if err != nil {
		return maintenance.BluetoothStatus{Error: "Bluetooth helper unavailable", Devices: []maintenance.BluetoothDevice{}}
	}
	if state.Devices == nil {
		state.Devices = []maintenance.BluetoothDevice{}
	}
	return state
}
func (m *Manager) Status(ctx context.Context) (Status, error) {
	preferred, fallback, err := m.preferences(ctx)
	if err != nil {
		return Status{}, err
	}
	devices, err := m.Output.AudioDevices(ctx)
	if err != nil {
		return Status{}, err
	}
	local := []player.AudioDevice{{Name: "auto", Description: "System default"}}
	for _, device := range devices {
		if device.Name != "auto" && !strings.HasPrefix(device.Name, "alsa/bluealsa") {
			local = append(local, device)
		}
	}
	m.mu.Lock()
	active := m.currentActive()
	m.mu.Unlock()
	return Status{Preferred: preferred, Active: active, Fallback: fallback, LocalDevices: local, Bluetooth: m.btStatus(ctx)}, nil
}
func (m *Manager) Scan(ctx context.Context) (Status, error) {
	if m.Bluetooth == nil {
		return m.Status(ctx)
	}
	if _, err := m.Bluetooth.BluetoothScan(ctx); err != nil {
		return Status{}, err
	}
	return m.Status(ctx)
}
func (m *Manager) validLocal(ctx context.Context, name string) bool {
	if name == "auto" {
		return true
	}
	devices, err := m.Output.AudioDevices(ctx)
	if err != nil {
		return false
	}
	for _, device := range devices {
		if device.Name == name && !strings.HasPrefix(name, "alsa/bluealsa") {
			return true
		}
	}
	return false
}
func (m *Manager) Select(ctx context.Context, name, userID string) error {
	if address := bluetoothAddress(name); address != "" {
		previous, _, err := m.preferences(ctx)
		if err != nil {
			return err
		}
		state := m.btStatus(ctx)
		valid := false
		for _, device := range state.Devices {
			if device.Address == address && device.Audio && device.Paired {
				valid = true
			}
		}
		if !valid {
			return ErrUnknownOutput
		}
		if err := m.Settings.Set(ctx, "audio_device", name, userID); err != nil {
			return err
		}
		m.mu.Lock()
		m.nextAttempt = time.Time{}
		m.failures = 0
		m.mu.Unlock()
		if err := m.Reconcile(ctx); err != nil {
			if restoreErr := m.Settings.Set(ctx, "audio_device", previous, userID); restoreErr != nil {
				return errors.Join(err, restoreErr)
			}
			return err
		}
		return nil
	}
	if !m.validLocal(ctx, name) {
		return ErrUnknownOutput
	}
	if err := m.Output.SetAudioDevice(ctx, name); err != nil {
		return err
	}
	if err := m.Settings.Set(ctx, "audio_device", name, userID); err != nil {
		return err
	}
	m.mu.Lock()
	m.active = name
	m.failures = 0
	m.nextAttempt = time.Time{}
	m.mu.Unlock()
	return nil
}
func (m *Manager) SetLocalFallback(ctx context.Context, name, userID string) error {
	if !m.validLocal(ctx, name) {
		return ErrUnknownOutput
	}
	_, previous, err := m.preferences(ctx)
	if err != nil {
		return err
	}
	if err := m.Settings.Set(ctx, "local_fallback_audio_device", name, userID); err != nil {
		return err
	}
	if err := m.Reconcile(ctx); err != nil {
		if restoreErr := m.Settings.Set(ctx, "local_fallback_audio_device", previous, userID); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return err
	}
	return nil
}
func (m *Manager) Reconcile(ctx context.Context) error {
	preferred, fallback, err := m.preferences(ctx)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	active := m.currentActive()
	if current, err := m.Output.CurrentAudioDevice(ctx); err == nil && current != "" {
		active = current
		m.active = current
	}
	address := bluetoothAddress(preferred)
	if address == "" {
		if active != preferred {
			if err := m.Output.SetAudioDevice(ctx, preferred); err != nil {
				return err
			}
			m.active = preferred
		}
		return nil
	}
	state := m.btStatus(ctx)
	connected := false
	linkConnected := false
	for _, device := range state.Devices {
		if device.Address == address && device.Audio && device.Paired {
			linkConnected = device.Connected
			connected = device.Connected && device.Ready && state.Error == ""
		}
	}
	if !linkConnected && m.Bluetooth != nil && state.Error == "" && !m.now().Before(m.nextAttempt) {
		if err := m.Bluetooth.BluetoothConnect(ctx, address); err == nil {
			state = m.btStatus(ctx)
			for _, device := range state.Devices {
				if device.Address == address && device.Connected && device.Ready && state.Error == "" {
					connected = true
				}
			}
		}
		if connected {
			m.failures = 0
			m.nextAttempt = time.Time{}
		} else {
			m.failures++
			delay := time.Duration(5<<min(m.failures-1, 3)) * time.Second
			m.nextAttempt = m.now().Add(delay)
		}
	}
	if connected {
		if active != preferred {
			if err := m.Output.SetAudioDevice(ctx, preferred); err != nil {
				return err
			}
			m.active = preferred
		}
		return nil
	}
	if !m.validLocal(ctx, fallback) {
		fallback = "auto"
	}
	if active != fallback {
		if err := m.Output.SetAudioDevice(ctx, fallback); err != nil {
			return err
		}
		m.active = fallback
	}
	return nil
}
func (m *Manager) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = m.Reconcile(ctx)
		}
	}
}
func (m *Manager) Pair(ctx context.Context, address string) error {
	if m.Bluetooth == nil {
		return errors.New("Bluetooth unavailable")
	}
	return m.Bluetooth.BluetoothPair(ctx, address)
}
func (m *Manager) Connect(ctx context.Context, address string) error {
	if m.Bluetooth == nil {
		return errors.New("Bluetooth unavailable")
	}
	return m.Bluetooth.BluetoothConnect(ctx, address)
}
func (m *Manager) Disconnect(ctx context.Context, address string) error {
	if m.Bluetooth == nil {
		return errors.New("Bluetooth unavailable")
	}
	return m.Bluetooth.BluetoothDisconnect(ctx, address)
}
func (m *Manager) Forget(ctx context.Context, address string) error {
	if m.Bluetooth == nil {
		return errors.New("Bluetooth unavailable")
	}
	return m.Bluetooth.BluetoothForget(ctx, address)
}
