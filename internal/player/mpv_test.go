package player

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
)

func TestMPVAudioDevicesAndSwitch(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	m := NewMPV(slog.New(slog.NewTextHandler(io.Discard, nil)), MPVConfig{})
	m.conn = client
	go func() { _ = m.readLoop(client) }()
	go func() {
		scanner := bufio.NewScanner(server)
		for scanner.Scan() {
			var request struct {
				Command []any `json:"command"`
				ID      int64 `json:"request_id"`
			}
			_ = json.Unmarshal(scanner.Bytes(), &request)
			response := map[string]any{"request_id": request.ID, "error": "success"}
			if request.Command[0] == "get_property" && request.Command[1] == "audio-device-list" {
				response["data"] = []map[string]string{{"name": "alsa/default", "description": "Local"}}
			} else if request.Command[0] == "get_property" && request.Command[1] == "audio-device" {
				response["data"] = "alsa/default"
			}
			_ = json.NewEncoder(server).Encode(response)
		}
	}()
	devices, err := m.AudioDevices(context.Background())
	if err != nil || len(devices) != 1 || devices[0].Name != "alsa/default" {
		t.Fatalf("devices=%#v err=%v", devices, err)
	}
	if err := m.SetAudioDevice(context.Background(), "alsa/default"); err != nil {
		t.Fatal(err)
	}
	if current, err := m.CurrentAudioDevice(context.Background()); err != nil || current != "alsa/default" {
		t.Fatalf("current=%q err=%v", current, err)
	}
}

func TestMPVAudioStartArguments(t *testing.T) {
	args := mpvStartArgs(MPVConfig{SocketPath: "/tmp/mpv.sock", AudioDevice: "pipewire/default", CacheSeconds: 20})
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--ao=alsa") || !strings.Contains(joined, "--audio-device=pipewire/default") {
		t.Fatal(joined)
	}
}
