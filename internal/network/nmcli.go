package network

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Runner is the boundary to NetworkManager's command-line interface.
type Runner interface {
	Run(context.Context, ...string) (string, error)
}

type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "nmcli", args...).Output()
	if err != nil {
		// nmcli can include supplied credentials in diagnostics. Do not return its
		// stderr or command line to the web process or logs.
		return "", fmt.Errorf("NetworkManager operation failed: %w", err)
	}
	return string(output), nil
}

// ParseTerseLine decodes nmcli's escaped colon-delimited output.
func ParseTerseLine(line string) []string {
	var fields []string
	var field strings.Builder
	escaped := false
	for _, char := range line {
		switch {
		case escaped:
			field.WriteRune(char)
			escaped = false
		case char == '\\':
			escaped = true
		case char == ':':
			fields = append(fields, field.String())
			field.Reset()
		default:
			field.WriteRune(char)
		}
	}
	if escaped {
		field.WriteRune('\\')
	}
	return append(fields, field.String())
}
