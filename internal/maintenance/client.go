package maintenance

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

type Service interface {
	Status(ctx context.Context) (UpdateStatus, error)
	Check(ctx context.Context, channel string) (Candidate, error)
	Install(ctx context.Context, channel, version, commit string) error
}

type Client struct {
	http *http.Client
}

func NewClient(path string) *Client {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	return &Client{http: &http.Client{Transport: transport, Timeout: 35 * time.Second}}
}

func (c *Client) Status(ctx context.Context) (UpdateStatus, error) {
	var result UpdateStatus
	err := c.request(ctx, http.MethodGet, "/update/status", nil, &result)
	return result, err
}

func (c *Client) Check(ctx context.Context, channel string) (Candidate, error) {
	var result Candidate
	err := c.request(ctx, http.MethodPost, "/update/check", map[string]string{"channel": channel}, &result)
	return result, err
}

func (c *Client) Install(ctx context.Context, channel, version, commit string) error {
	return c.request(ctx, http.MethodPost, "/update/install", map[string]string{"channel": channel, "version": version, "commit": commit}, nil)
}

func (c *Client) BluetoothStatus(ctx context.Context) (BluetoothStatus, error) {
	var result BluetoothStatus
	err := c.request(ctx, http.MethodGet, "/bluetooth/status", nil, &result)
	return result, err
}
func (c *Client) BluetoothScan(ctx context.Context) (BluetoothStatus, error) {
	var result BluetoothStatus
	err := c.request(ctx, http.MethodPost, "/bluetooth/scan", nil, &result)
	return result, err
}
func (c *Client) BluetoothPair(ctx context.Context, address string) error {
	return c.bluetoothAction(ctx, "pair", address)
}
func (c *Client) BluetoothConnect(ctx context.Context, address string) error {
	return c.bluetoothAction(ctx, "connect", address)
}
func (c *Client) BluetoothDisconnect(ctx context.Context, address string) error {
	return c.bluetoothAction(ctx, "disconnect", address)
}
func (c *Client) BluetoothForget(ctx context.Context, address string) error {
	return c.bluetoothAction(ctx, "forget", address)
}
func (c *Client) bluetoothAction(ctx context.Context, operation, address string) error {
	return c.request(ctx, http.MethodPost, "/bluetooth/"+operation, map[string]string{"address": address}, nil)
}

type HTTPError struct {
	Status int
	Text   string
}

func (e *HTTPError) Error() string { return e.Text }

func (c *Client) request(ctx context.Context, method, path string, body any, result any) error {
	var input io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://maintenance"+path, input)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("maintenance helper unavailable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
		var detail struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(message, &detail) == nil && detail.Error != "" {
			return &HTTPError{Status: response.StatusCode, Text: detail.Error}
		}
		return &HTTPError{Status: response.StatusCode, Text: strings.TrimSpace(string(message))}
	}
	if result != nil {
		return json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(result)
	}
	return nil
}
