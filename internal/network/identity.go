package network

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
)

// DeviceID returns a short, stable identifier derived from a Wi-Fi NIC's
// permanent hardware address. It is an identifier, not a security token.
func DeviceID(permanentMAC string) (string, error) {
	mac, err := net.ParseMAC(permanentMAC)
	if err != nil || len(mac) != 6 {
		return "", fmt.Errorf("invalid permanent Wi-Fi MAC address %q", permanentMAC)
	}
	allZero := true
	for _, value := range mac {
		allZero = allZero && value == 0
	}
	if allZero || mac[0]&1 != 0 {
		return "", fmt.Errorf("invalid permanent Wi-Fi MAC address %q", permanentMAC)
	}
	sum := sha256.Sum256(mac)
	return hex.EncodeToString(sum[:])[:5], nil
}

func Hostname(id string) string {
	return "jukebox-" + id
}

func HotspotSSID(id string) string {
	return "Jukebox-" + id
}
