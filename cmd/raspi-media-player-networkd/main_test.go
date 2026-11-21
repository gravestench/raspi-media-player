package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledIDPreservesOriginalIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "id")
	id, err := installedID(path, "2ccd2")
	if err != nil || id != "2ccd2" {
		t.Fatalf("new installation: id=%q err=%v", id, err)
	}
	if err := os.WriteFile(path, []byte("2ccd2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	id, err = installedID(path, "eac89")
	if err != nil || id != "2ccd2" {
		t.Fatalf("Wi-Fi NIC change: id=%q err=%v", id, err)
	}
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := installedID(path, "eac89"); err == nil {
		t.Fatal("accepted invalid saved identity")
	}
}
