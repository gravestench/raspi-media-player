package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"strconv"
	"syscall"

	"github.com/dylanknuth/raspi-media-player/internal/maintenance"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "serve" {
		fmt.Fprintln(os.Stderr, "Usage: raspi-media-player-maintd serve")
		os.Exit(2)
	}
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "maintenance helper must run as root")
		os.Exit(1)
	}
	serviceGroup, err := user.LookupGroup("raspi-media-player")
	if err != nil {
		slog.Error("service group unavailable", "error", err)
		os.Exit(1)
	}
	groupID, err := strconv.Atoi(serviceGroup.Gid)
	if err != nil {
		slog.Error("invalid service group", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	server := &maintenance.Server{Upgrades: &maintenance.Updater{}, Bluetooth: &maintenance.BluetoothManager{}}
	err = server.ServeUnix(ctx, maintenance.SocketPath, groupID)
	stop()
	if err != nil {
		slog.Error("maintenance helper stopped", "error", err)
		os.Exit(1)
	}
}
