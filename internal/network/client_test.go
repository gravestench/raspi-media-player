package network

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUnixClientTransfersStatusAndWiFiPassword(t *testing.T) {
	directory, err := os.MkdirTemp("/tmp", "rmp-client-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	path := filepath.Join(directory, "network.sock")
	service := &fakeService{snapshot: Snapshot{Status: Status{Mode: "hotspot", HotspotSSID: "Jukebox-abcde"}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = ServeUnix(ctx, path, -1, DaemonHandler(service)) }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("network socket unavailable")
		}
		time.Sleep(10 * time.Millisecond)
	}
	client := NewUnixClient(path)
	status, err := client.Snapshot(context.Background())
	if err != nil || status.Mode != "hotspot" || status.HotspotSSID != "Jukebox-abcde" {
		t.Fatalf("Snapshot() = %#v, %v", status, err)
	}
	if err := client.Save(context.Background(), "Café:Guest ☕", "correct horse battery", false); err != nil {
		t.Fatal(err)
	}
	if service.savedSSID != "Café:Guest ☕" || service.savedPassword != "correct horse battery" {
		t.Fatalf("Unix client changed Wi-Fi credentials: %q", service.savedSSID)
	}
}
