package network

import "testing"

func TestDeviceIDUsesFiveHexCharactersFromPermanentMAC(t *testing.T) {
	got, err := DeviceID("DC:A6:32:12:34:56")
	if err != nil {
		t.Fatal(err)
	}
	if got != "2ccd2" {
		t.Fatalf("DeviceID() = %q, want %q", got, "2ccd2")
	}
	if Hostname(got) != "jukebox-2ccd2" || HotspotSSID(got) != "Jukebox-2ccd2" {
		t.Fatalf("device identity does not produce matching names: %q, %q", Hostname(got), HotspotSSID(got))
	}
}

func TestDeviceIDRejectsInvalidMAC(t *testing.T) {
	for _, value := range []string{"", "not-a-mac", "00:00:00:00:00:00", "dc:a6:32:12:34:56:78:90"} {
		if _, err := DeviceID(value); err == nil {
			t.Errorf("DeviceID(%q) accepted invalid hardware address", value)
		}
	}
}

func TestDeviceIDChangesWithMAC(t *testing.T) {
	got, err := DeviceID("dc:a6:32:12:34:57")
	if err != nil {
		t.Fatal(err)
	}
	if got != "eac89" {
		t.Fatalf("DeviceID() = %q, want %q", got, "eac89")
	}
}
