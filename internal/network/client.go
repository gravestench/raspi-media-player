package network

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type UnixClient struct {
	http *http.Client
}

func NewUnixClient(path string) *UnixClient {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	return &UnixClient{http: &http.Client{Transport: transport, Timeout: 30 * time.Second}}
}

func (c *UnixClient) Snapshot(ctx context.Context) (Snapshot, error) {
	var result Snapshot
	err := c.request(ctx, http.MethodGet, "/status", nil, &result)
	return result, err
}

func (c *UnixClient) Scan(ctx context.Context) ([]AvailableNetwork, error) {
	var result []AvailableNetwork
	err := c.request(ctx, http.MethodGet, "/scan", nil, &result)
	return result, err
}

func (c *UnixClient) Save(ctx context.Context, ssid, password string, hidden bool) error {
	return c.request(ctx, http.MethodPost, "/save", map[string]any{"ssid": ssid, "password": password, "hidden": hidden}, nil)
}

func (c *UnixClient) Forget(ctx context.Context, ssid string) error {
	return c.request(ctx, http.MethodDelete, "/forget", map[string]string{"ssid": ssid}, nil)
}

func (c *UnixClient) Connect(ssid string) error {
	return c.request(context.Background(), http.MethodPost, "/connect", map[string]string{"ssid": ssid}, nil)
}

func (c *UnixClient) Confirm(ctx context.Context) error {
	return c.request(ctx, http.MethodPost, "/confirm", nil, nil)
}

func (c *UnixClient) request(ctx context.Context, method, path string, body any, target any) error {
	var input io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://network"+path, input)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("network daemon unavailable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
		return fmt.Errorf("network daemon: %s", strings.TrimSpace(string(message)))
	}
	if target != nil {
		return json.NewDecoder(response.Body).Decode(target)
	}
	return nil
}
