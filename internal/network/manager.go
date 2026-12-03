package network

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const HotspotProfile = "raspi-media-player-hotspot"

type Manager struct {
	Device string
	ID     string
	Runner Runner
}

type SavedNetwork struct {
	UUID string `json:"uuid"`
	SSID string `json:"ssid"`
}

type Status struct {
	Mode        string `json:"mode"`
	SSID        string `json:"ssid,omitempty"`
	Address     string `json:"address,omitempty"`
	Hostname    string `json:"hostname"`
	HotspotSSID string `json:"hotspot_ssid"`
}

type AvailableNetwork struct {
	SSID     string `json:"ssid"`
	Signal   int    `json:"signal"`
	Security string `json:"security"`
}

func NewManager(device, id string, runner Runner) *Manager {
	return &Manager{Device: device, ID: id, Runner: runner}
}

func (m *Manager) Status(ctx context.Context) (Status, error) {
	result := Status{Mode: "disconnected", Hostname: Hostname(m.ID), HotspotSSID: HotspotSSID(m.ID)}
	output, err := m.Runner.Run(ctx, "-e", "no", "-g", "GENERAL.STATE,GENERAL.CONNECTION,IP4.ADDRESS", "device", "show", m.Device)
	if err != nil {
		return result, err
	}
	fields := strings.Split(output, "\n")
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "100") {
		return result, nil
	}
	if len(fields) > 1 {
		connection := fields[1]
		if connection == HotspotProfile {
			result.Mode = "hotspot"
			result.SSID = HotspotSSID(m.ID)
		} else {
			ssid, err := m.Runner.Run(ctx, "-e", "no", "-g", "802-11-wireless.ssid", "connection", "show", "id", connection)
			if err != nil {
				return result, err
			}
			result.Mode = "client"
			result.SSID = trimLineEnding(ssid)
		}
	}
	if len(fields) > 2 {
		result.Address = strings.SplitN(strings.TrimSpace(fields[2]), "/", 2)[0]
	}
	return result, nil
}

func (m *Manager) Scan(ctx context.Context) ([]AvailableNetwork, error) {
	output, err := m.Runner.Run(ctx, "-t", "-f", "SSID,SIGNAL,SECURITY", "device", "wifi", "list", "ifname", m.Device, "--rescan", "auto")
	if err != nil {
		return nil, err
	}
	var networks []AvailableNetwork
	index := map[string]int{}
	for _, line := range strings.Split(trimLineEnding(output), "\n") {
		if line == "" {
			continue
		}
		fields := ParseTerseLine(line)
		if len(fields) != 3 || fields[0] == "" {
			continue
		}
		signal, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		if previous, exists := index[fields[0]]; exists {
			if signal > networks[previous].Signal {
				networks[previous].Signal = signal
			}
			continue
		}
		index[fields[0]] = len(networks)
		networks = append(networks, AvailableNetwork{SSID: fields[0], Signal: signal, Security: fields[2]})
	}
	return networks, nil
}

func (m *Manager) Connect(ctx context.Context, ssid string) error {
	profiles, err := m.Saved(ctx)
	if err != nil {
		return err
	}
	for _, profile := range profiles {
		if profile.SSID == ssid {
			if _, err := m.Runner.Run(ctx, "connection", "modify", "uuid", profile.UUID, "connection.autoconnect", "yes"); err != nil {
				return err
			}
			_, err := m.Runner.Run(ctx, "-w", "45", "connection", "up", "uuid", profile.UUID, "ifname", m.Device)
			return err
		}
	}
	return fmt.Errorf("Wi-Fi network %q is not saved", ssid)
}

func (m *Manager) ConnectAlternate(ctx context.Context, failedSSID string, onlyAuto bool) (string, error) {
	profiles, err := m.Saved(ctx)
	if err != nil {
		return "", err
	}
	var lastErr error
	for _, profile := range profiles {
		if profile.SSID == failedSSID {
			continue
		}
		if onlyAuto {
			value, err := m.Runner.Run(ctx, "-g", "connection.autoconnect", "connection", "show", "uuid", profile.UUID)
			if err != nil {
				lastErr = err
				continue
			}
			if strings.TrimSpace(value) != "yes" {
				continue
			}
		}
		if _, err := m.Runner.Run(ctx, "-w", "45", "connection", "up", "uuid", profile.UUID, "ifname", m.Device); err != nil {
			lastErr = err
			continue
		}
		if !onlyAuto {
			if _, err := m.Runner.Run(ctx, "connection", "modify", "uuid", profile.UUID, "connection.autoconnect", "yes"); err != nil {
				lastErr = err
				continue
			}
		}
		return profile.SSID, nil
	}
	return "", lastErr
}

func (m *Manager) Forget(ctx context.Context, ssid string) error {
	profiles, err := m.Saved(ctx)
	if err != nil {
		return err
	}
	for _, profile := range profiles {
		if profile.SSID == ssid {
			_, err := m.Runner.Run(ctx, "connection", "delete", "uuid", profile.UUID)
			return err
		}
	}
	return fmt.Errorf("Wi-Fi network %q is not saved", ssid)
}

func (m *Manager) DisableAutoconnect(ctx context.Context, ssid string) error {
	profiles, err := m.Saved(ctx)
	if err != nil {
		return err
	}
	for _, profile := range profiles {
		if profile.SSID == ssid {
			_, err := m.Runner.Run(ctx, "connection", "modify", "uuid", profile.UUID, "connection.autoconnect", "no")
			return err
		}
	}
	return fmt.Errorf("Wi-Fi network %q is not saved", ssid)
}

func (m *Manager) ActivateHotspot(ctx context.Context) error {
	if _, err := m.Runner.Run(ctx, "connection", "show", HotspotProfile); err != nil {
		if _, err := m.Runner.Run(ctx, "connection", "add", "type", "wifi", "ifname", m.Device,
			"con-name", HotspotProfile, "802-11-wireless.mode", "ap",
			"802-11-wireless.ssid", HotspotSSID(m.ID), "connection.autoconnect", "no",
			"ipv4.method", "manual", "ipv4.addresses", "10.42.0.1/24",
			"ipv6.method", "disabled"); err != nil {
			return err
		}
	}
	_, err := m.Runner.Run(ctx, "connection", "up", HotspotProfile, "ifname", m.Device)
	return err
}

func (m *Manager) Saved(ctx context.Context) ([]SavedNetwork, error) {
	output, err := m.Runner.Run(ctx, "-t", "-f", "UUID,TYPE", "connection", "show")
	if err != nil {
		return nil, err
	}
	var networks []SavedNetwork
	for _, line := range strings.Split(trimLineEnding(output), "\n") {
		if line == "" {
			continue
		}
		fields := ParseTerseLine(line)
		if len(fields) != 2 || (fields[1] != "802-11-wireless" && fields[1] != "wifi") {
			continue
		}
		ssid, err := m.Runner.Run(ctx, "-e", "no", "-g", "802-11-wireless.ssid", "connection", "show", "uuid", fields[0])
		if err != nil {
			return nil, err
		}
		name := trimLineEnding(ssid)
		if name == "" || name == HotspotSSID(m.ID) {
			continue
		}
		networks = append(networks, SavedNetwork{UUID: fields[0], SSID: name})
	}
	return networks, nil
}

func trimLineEnding(value string) string {
	return strings.TrimSuffix(strings.TrimSuffix(value, "\n"), "\r")
}

func (m *Manager) Save(ctx context.Context, ssid, password string, hidden bool) error {
	if err := ValidateWiFi(ssid, password); err != nil {
		return err
	}
	profiles, err := m.Saved(ctx)
	if err != nil {
		return err
	}
	for _, profile := range profiles {
		if profile.SSID != ssid {
			continue
		}
		args := []string{"connection", "modify", "uuid", profile.UUID,
			"802-11-wireless.hidden", fmt.Sprint(hidden)}
		if password != "" {
			args = append(args, "wifi-sec.key-mgmt", "wpa-psk", "wifi-sec.psk", password)
		} else {
			args = append(args, "wifi-sec.key-mgmt", "", "wifi-sec.psk", "")
		}
		_, err := m.Runner.Run(ctx, args...)
		return err
	}
	args := []string{"connection", "add", "type", "wifi", "ifname", m.Device,
		"con-name", "jukebox:" + ssid, "802-11-wireless.ssid", ssid,
		"connection.autoconnect", "no"}
	if hidden {
		args = append(args, "802-11-wireless.hidden", "yes")
	}
	if password != "" {
		args = append(args, "wifi-sec.key-mgmt", "wpa-psk", "wifi-sec.psk", password)
	}
	_, err = m.Runner.Run(ctx, args...)
	return err
}

func ValidateWiFi(ssid, password string) error {
	if len(ssid) == 0 || len(ssid) > 32 || strings.ContainsRune(ssid, 0) {
		return errors.New("Wi-Fi name must contain 1 to 32 bytes")
	}
	if password != "" && (len(password) < 8 || len(password) > 63) {
		return fmt.Errorf("Wi-Fi password must contain 8 to 63 characters")
	}
	return nil
}
