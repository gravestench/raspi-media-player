package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dylanknuth/raspi-media-player/internal/network"
)

func main() {
	interfaceName := flag.String("interface", "wlan0", "NetworkManager Wi-Fi device")
	flag.Parse()
	if flag.NArg() != 1 || flag.Arg(0) != "identity" {
		fmt.Fprintln(os.Stderr, "usage: raspi-media-player-networkd [-interface wlan0] identity")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "nmcli", "-g", "GENERAL.PERM-HWADDR", "device", "show", *interfaceName).Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "read permanent Wi-Fi MAC: %v\n", err)
		os.Exit(1)
	}
	id, err := network.DeviceID(strings.TrimSpace(string(output)))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]string{
		"id": id, "hostname": network.Hostname(id), "hotspot_ssid": network.HotspotSSID(id),
	}); err != nil {
		fmt.Fprintf(os.Stderr, "write identity: %v\n", err)
		os.Exit(1)
	}
}
