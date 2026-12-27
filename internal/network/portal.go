package network

import (
	"context"
	"log"
	"net"
	"net/http"
	"os/exec"
	"time"
)

const HotspotAddress = "10.42.0.1"

func PortalHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+HotspotAddress+":8080/wifi-setup.html", http.StatusFound)
	})
}

type captiveSession struct {
	cancel      context.CancelFunc
	server      *http.Server
	listener    net.Listener
	processDone chan error
}

func (s *captiveSession) stop() {
	s.cancel()
	_ = s.server.Close()
	_ = s.listener.Close()
	select {
	case <-s.processDone:
	case <-time.After(3 * time.Second):
	}
}

func startCaptive(ctx context.Context, device string) (*captiveSession, error) {
	processCtx, cancel := context.WithCancel(ctx)
	command := exec.CommandContext(processCtx, "dnsmasq",
		"--keep-in-foreground", "--no-resolv", "--no-hosts", "--bind-dynamic",
		"--leasefile-ro", "--log-facility=-",
		"--interface="+device, "--listen-address="+HotspotAddress,
		"--dhcp-range=10.42.0.50,10.42.0.200,255.255.255.0,12h",
		"--dhcp-option=option:router,"+HotspotAddress,
		"--dhcp-option=option:dns-server,"+HotspotAddress,
		"--address=/#/"+HotspotAddress)
	command.Stderr = log.Writer()
	if err := command.Start(); err != nil {
		cancel()
		return nil, err
	}
	listener, err := new(net.ListenConfig).Listen(processCtx, "tcp", HotspotAddress+":80")
	if err != nil {
		cancel()
		_ = command.Wait()
		return nil, err
	}
	session := &captiveSession{
		cancel:      cancel,
		server:      &http.Server{Handler: PortalHandler(), ReadHeaderTimeout: 5 * time.Second},
		listener:    listener,
		processDone: make(chan error, 1),
	}
	go func() { session.processDone <- command.Wait() }()
	go func() { _ = session.server.Serve(listener) }()
	return session, nil
}

// RunCaptiveServices hosts DNS, DHCP and the HTTP portal only while the Pi's
// fallback Wi-Fi is active.
func RunCaptiveServices(ctx context.Context, manager *Manager) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var session *captiveSession
	defer func() {
		if session != nil {
			session.stop()
		}
	}()
	for {
		status, err := manager.Status(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("network portal status: %v", err)
		}
		active := err == nil && status.Mode == "hotspot"
		if session != nil {
			select {
			case err := <-session.processDone:
				log.Printf("captive DNS/DHCP stopped: %v", err)
				_ = session.server.Close()
				_ = session.listener.Close()
				session.cancel()
				session = nil
			default:
			}
		}
		if active && session == nil {
			session, err = startCaptive(ctx, manager.Device)
			if err != nil {
				log.Printf("start captive services: %v", err)
			}
		} else if !active && session != nil {
			session.stop()
			session = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
