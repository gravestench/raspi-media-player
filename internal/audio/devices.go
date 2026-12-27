package audio

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

type Device struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

var playbackLine = regexp.MustCompile(`^card [0-9]+: ([A-Za-z0-9_-]+) \[([^]]+)\], device ([0-9]+): [^[]+\[[^]]+\]`)

func List(ctx context.Context) ([]Device, error) {
	output, err := exec.CommandContext(ctx, "aplay", "-l").Output()
	if err != nil {
		return nil, fmt.Errorf("list ALSA playback devices: %w", err)
	}
	devices := []Device{{Value: "auto", Name: "System default"}}
	for _, line := range strings.Split(string(output), "\n") {
		match := playbackLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		cardID, cardName, outputNumber := match[1], strings.TrimSpace(match[2]), match[3]
		name := readableName(cardID, cardName)
		if outputNumber != "0" {
			name += " · Output " + outputNumber
		}
		devices = append(devices, Device{Value: "alsa/plughw:CARD=" + cardID + ",DEV=" + outputNumber, Name: name})
	}
	return devices, nil
}

func readableName(cardID, cardName string) string {
	lower := strings.ToLower(cardID + " " + cardName)
	if strings.Contains(lower, "usb") {
		return "USB audio (" + cardName + ")"
	}
	if strings.Contains(lower, "headphone") {
		return "Headphone jack"
	}
	if strings.HasPrefix(strings.ToLower(cardID), "vc4hdmi") {
		if port, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(cardID), "vc4hdmi")); err == nil {
			return fmt.Sprintf("HDMI port %d", port+1)
		}
	}
	if strings.Contains(lower, "hdmi") {
		return "HDMI audio (" + cardName + ")"
	}
	return "Audio output (" + cardName + ")"
}
