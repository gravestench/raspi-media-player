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

func TestParsePermanentMACFromPiEtHTool(t *testing.T) {
	got, err := parsePermanentMAC("Permanent address: dc:a6:32:4f:a4:a9\n")
	if err != nil || got != "dc:a6:32:4f:a4:a9" {
		t.Fatalf("permanent address = %q, %v", got, err)
	}
	if _, err := parsePermanentMAC("Permanent address: 00:00:00:00:00:00\n"); err == nil {
		t.Fatal("accepted unusable permanent MAC")
	}
}
