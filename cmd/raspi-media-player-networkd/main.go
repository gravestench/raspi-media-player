package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dylanknuth/raspi-media-player/internal/network"
)

func main() {
	interfaceName := flag.String("interface", "wlan0", "NetworkManager Wi-Fi device")
	flag.Parse()
	if flag.NArg() != 1 || (flag.Arg(0) != "identity" && flag.Arg(0) != "serve") {
		fmt.Fprintln(os.Stderr, "usage: raspi-media-player-networkd [-interface wlan0] {identity|serve}")
		os.Exit(2)
	}
	if flag.Arg(0) == "serve" {
		if err := serve(*interfaceName); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	mac, err := readPermanentMAC(ctx, *interfaceName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read permanent Wi-Fi MAC: %v\n", err)
		os.Exit(1)
	}
	id, err := network.DeviceID(mac)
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

func serve(interfaceName string) error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("network daemon must run as root")
	}
	group, err := user.LookupGroup("raspi-media-player")
	if err != nil {
		return fmt.Errorf("find media player group: %w", err)
	}
	groupID, err := strconv.Atoi(group.Gid)
	if err != nil {
		return fmt.Errorf("parse media player group: %w", err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	mac, err := readPermanentMAC(ctx, interfaceName)
	if err != nil {
		return fmt.Errorf("read permanent Wi-Fi MAC: %w", err)
	}
	id, err := network.DeviceID(mac)
	if err != nil {
		return err
	}
	id, err = installedID("/var/lib/raspi-media-player-networkd/id", id)
	if err != nil {
		return err
	}
	manager := network.NewManager(interfaceName, id, network.OSRunner{})
	recovery := network.NewRecovery(manager, "/var/lib/raspi-media-player-networkd/pending.json", 30*time.Second, 2*time.Minute)
	service := &network.ControllerService{Manager: manager, Recovery: recovery}
	go network.RunCaptiveServices(ctx, manager)
	results := make(chan error, 2)
	go func() { results <- recovery.Run(ctx) }()
	go func() { results <- network.ServeUnix(ctx, network.SocketPath, groupID, network.DaemonHandler(service)) }()
	err = <-results
	cancel()
	if err == context.Canceled {
		return nil
	}
	return err
}

func readPermanentMAC(ctx context.Context, interfaceName string) (string, error) {
	output, err := exec.CommandContext(ctx, "/usr/sbin/ethtool", "-P", interfaceName).Output()
	if err != nil {
		return "", err
	}
	return parsePermanentMAC(string(output))
}

func parsePermanentMAC(output string) (string, error) {
	const prefix = "Permanent address: "
	line := strings.TrimSpace(output)
	if !strings.HasPrefix(line, prefix) {
		return "", fmt.Errorf("ethtool did not report a permanent MAC address")
	}
	mac := strings.TrimPrefix(line, prefix)
	if _, err := network.DeviceID(mac); err != nil {
		return "", err
	}
	return mac, nil
}

func installedID(path, derived string) (string, error) {
	contents, err := os.ReadFile(filepath.Clean(path))
	if os.IsNotExist(err) {
		return derived, nil
	}
	if err != nil {
		return "", fmt.Errorf("read saved Pi identity: %w", err)
	}
	id := strings.TrimSpace(string(contents))
	if len(id) != 5 || strings.Trim(id, "0123456789abcdef") != "" {
		return "", fmt.Errorf("invalid saved Pi identity in %s", path)
	}
	return id, nil
}
