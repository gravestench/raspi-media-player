package network

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type recordingRunner struct {
	calls     [][]string
	output    string
	responses []string
	errors    []error
	err       error
}

func (r *recordingRunner) Run(_ context.Context, args ...string) (string, error) {
	r.calls = append(r.calls, append([]string(nil), args...))
	if len(r.responses) != 0 {
		output := r.responses[0]
		r.responses = r.responses[1:]
		if len(r.errors) != 0 {
			err := r.errors[0]
			r.errors = r.errors[1:]
			return output, err
		}
		return output, r.err
	}
	return r.output, r.err
}

func TestParseTerseLinePreservesEscapedSSIDs(t *testing.T) {
	got := ParseTerseLine(`Coffee\:Guest:72:WPA2`)
	want := []string{"Coffee:Guest", "72", "WPA2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTerseLine() = %#v, want %#v", got, want)
	}
	got = ParseTerseLine(`Café ☕:55:WPA2`)
	if got[0] != "Café ☕" {
		t.Fatalf("Unicode SSID changed: %#v", got)
	}
}

func TestSavePassesExactSSIDAndPasswordToNetworkManager(t *testing.T) {
	runner := &recordingRunner{}
	manager := NewManager("wlan0", "abcde", runner)
	if err := manager.Save(context.Background(), "Coffee:Guest ☕", "correct horse battery", false); err != nil {
		t.Fatal(err)
	}
	got := runner.calls[len(runner.calls)-1]
	if !containsPair(got, "802-11-wireless.ssid", "Coffee:Guest ☕") || !containsPair(got, "wifi-sec.psk", "correct horse battery") {
		t.Fatalf("SSID or password changed in nmcli request: %#v", got)
	}
}

func TestSavedReadsExactSSIDFromProfiles(t *testing.T) {
	runner := &recordingRunner{responses: []string{
		"11111111-1111-1111-1111-111111111111:wifi\n22222222-2222-2222-2222-222222222222:802-3-ethernet\n",
		" Coffee:Guest ☕ \n",
	}}
	manager := NewManager("wlan0", "abcde", runner)
	got, err := manager.Saved(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []SavedNetwork{{UUID: "11111111-1111-1111-1111-111111111111", SSID: " Coffee:Guest ☕ "}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Saved() = %#v, want %#v", got, want)
	}
	if command := runner.calls[1]; len(command) < 2 || command[0] != "-e" || command[1] != "no" {
		t.Fatalf("Saved() did not request an unescaped SSID: %#v", command)
	}
}

func TestSaveUpdatesExistingSSID(t *testing.T) {
	uuid := "11111111-1111-1111-1111-111111111111"
	runner := &recordingRunner{responses: []string{uuid + ":802-11-wireless\n", "Coffee:Guest ☕\n"}}
	manager := NewManager("wlan0", "abcde", runner)
	if err := manager.Save(context.Background(), "Coffee:Guest ☕", "new password", false); err != nil {
		t.Fatal(err)
	}
	last := runner.calls[len(runner.calls)-1]
	if len(last) < 4 || last[0] != "connection" || last[1] != "modify" || last[2] != "uuid" || last[3] != uuid || !containsPair(last, "wifi-sec.psk", "new password") {
		t.Fatalf("Save() did not update the existing profile: %#v", last)
	}
}

func TestStatusDistinguishesHotspotFromClient(t *testing.T) {
	for _, test := range []struct {
		output     string
		ssidOutput string
		mode       string
		ssid       string
	}{
		{"100 (connected)\nraspi-media-player-hotspot\n10.42.0.1/24\n", "", "hotspot", "Jukebox-abcde"},
		{"100 (connected)\nPi Imager profile\n192.168.4.8/24\n", " Home Wi-Fi \n", "client", " Home Wi-Fi "},
		{"30 (disconnected)\n\n\n", "", "disconnected", ""},
	} {
		runner := &recordingRunner{responses: []string{test.output, test.ssidOutput}}
		got, err := NewManager("wlan0", "abcde", runner).Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got.Mode != test.mode || got.SSID != test.ssid {
			t.Errorf("Status(%q) = %#v, want mode=%q SSID=%q", test.output, got, test.mode, test.ssid)
		}
	}
}

func TestScanKeepsStrongestNetworkWithExactSSID(t *testing.T) {
	runner := &recordingRunner{output: " Coffee\\:Guest :72:WPA2\n Coffee\\:Guest :40:WPA2\nCafé ☕:55:WPA2\n"}
	got, err := NewManager("wlan0", "abcde", runner).Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []AvailableNetwork{{SSID: " Coffee:Guest ", Signal: 72, Security: "WPA2"}, {SSID: "Café ☕", Signal: 55, Security: "WPA2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Scan() = %#v, want %#v", got, want)
	}
}

func TestConnectUsesSavedProfileUUID(t *testing.T) {
	uuid := "11111111-1111-1111-1111-111111111111"
	runner := &recordingRunner{responses: []string{uuid + ":802-11-wireless\n", "Coffee:Guest\n", "", ""}}
	if err := NewManager("wlan0", "abcde", runner).Connect(context.Background(), "Coffee:Guest"); err != nil {
		t.Fatal(err)
	}
	last := runner.calls[len(runner.calls)-1]
	if !reflect.DeepEqual(last, []string{"-w", "45", "connection", "up", "uuid", uuid, "ifname", "wlan0"}) {
		t.Fatalf("Connect() called nmcli with %#v", last)
	}
}

func TestConnectAlternateSkipsFailedSSIDAndTriesOtherSavedProfiles(t *testing.T) {
	runner := &recordingRunner{
		responses: []string{"failed:wifi\nunavailable:wifi\nother:wifi\n", "Cafe\n", "Away\n", "Home\n", "", "", ""},
		errors:    []error{nil, nil, nil, nil, errors.New("out of range"), nil, nil},
	}
	connected, err := NewManager("wlan0", "abcde", runner).ConnectAlternate(context.Background(), "Cafe", false)
	if err != nil || connected != "Home" {
		t.Fatalf("ConnectAlternate() = %q, %v", connected, err)
	}
	failed := runner.calls[len(runner.calls)-3]
	connect := runner.calls[len(runner.calls)-2]
	keep := runner.calls[len(runner.calls)-1]
	if !reflect.DeepEqual(failed, []string{"-w", "45", "connection", "up", "uuid", "unavailable", "ifname", "wlan0"}) ||
		!reflect.DeepEqual(connect, []string{"-w", "45", "connection", "up", "uuid", "other", "ifname", "wlan0"}) ||
		!reflect.DeepEqual(keep, []string{"connection", "modify", "uuid", "other", "connection.autoconnect", "yes"}) {
		t.Fatalf("ConnectAlternate() called nmcli with %#v", runner.calls)
	}
}

func TestConnectAlternateOnBootSkipsProfilesWithAutoconnectDisabled(t *testing.T) {
	runner := &recordingRunner{responses: []string{
		"unconfirmed:wifi\nhome:wifi\n", "Unconfirmed\n", "Home\n", "no\n", "yes\n", "",
	}}
	connected, err := NewManager("wlan0", "abcde", runner).ConnectAlternate(context.Background(), "", true)
	if err != nil || connected != "Home" {
		t.Fatalf("ConnectAlternate() = %q, %v", connected, err)
	}
	last := runner.calls[len(runner.calls)-1]
	if !reflect.DeepEqual(last, []string{"-w", "45", "connection", "up", "uuid", "home", "ifname", "wlan0"}) {
		t.Fatalf("boot retry did not use the confirmed profile: %#v", runner.calls)
	}
}

func TestConnectAlternateDoesNotReportSuccessWhenAutoconnectUpdateFails(t *testing.T) {
	runner := &recordingRunner{
		responses: []string{"home:wifi\n", "Home\n", "", ""},
		errors:    []error{nil, nil, nil, errors.New("cannot save profile")},
	}
	connected, err := NewManager("wlan0", "abcde", runner).ConnectAlternate(context.Background(), "", false)
	if connected != "" || err == nil {
		t.Fatalf("ConnectAlternate() = %q, %v; expected recoverable failure", connected, err)
	}
}

func TestForgetDeletesOnlyMatchingWiFiProfile(t *testing.T) {
	uuid := "11111111-1111-1111-1111-111111111111"
	runner := &recordingRunner{responses: []string{uuid + ":802-11-wireless\n", "Coffee:Guest\n", ""}}
	if err := NewManager("wlan0", "abcde", runner).Forget(context.Background(), "Coffee:Guest"); err != nil {
		t.Fatal(err)
	}
	last := runner.calls[len(runner.calls)-1]
	if !reflect.DeepEqual(last, []string{"connection", "delete", "uuid", uuid}) {
		t.Fatalf("Forget() called nmcli with %#v", last)
	}
}

func TestActivateHotspotCreatesOpenProfileWithFixedAddress(t *testing.T) {
	runner := &recordingRunner{responses: []string{"", "", ""}, errors: []error{errors.New("missing"), nil, nil}}
	if err := NewManager("wlan0", "abcde", runner).ActivateHotspot(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 3 {
		t.Fatalf("got %d calls, want profile lookup, add, activate", len(runner.calls))
	}
	add := runner.calls[1]
	if !containsPair(add, "802-11-wireless.ssid", "Jukebox-abcde") || !containsPair(add, "ipv4.addresses", "10.42.0.1/24") || containsPair(add, "wifi-sec.key-mgmt", "wpa-psk") {
		t.Fatalf("hotspot profile is not open or has wrong address: %#v", add)
	}
}

func TestDisableAutoconnectPreventsUnreachableProfileAtNextBoot(t *testing.T) {
	uuid := "11111111-1111-1111-1111-111111111111"
	runner := &recordingRunner{responses: []string{uuid + ":802-11-wireless\n", "Isolated Cafe\n", ""}}
	if err := NewManager("wlan0", "abcde", runner).DisableAutoconnect(context.Background(), "Isolated Cafe"); err != nil {
		t.Fatal(err)
	}
	last := runner.calls[len(runner.calls)-1]
	if !reflect.DeepEqual(last, []string{"connection", "modify", "uuid", uuid, "connection.autoconnect", "no"}) {
		t.Fatalf("DisableAutoconnect() called nmcli with %#v", last)
	}
}

func containsPair(values []string, key, value string) bool {
	for index := 0; index+1 < len(values); index++ {
		if values[index] == key && values[index+1] == value {
			return true
		}
	}
	return false
}
