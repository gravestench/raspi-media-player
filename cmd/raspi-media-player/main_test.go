package main

import (
	"testing"

	"github.com/dylanknuth/raspi-media-player/internal/config"
)

func TestAudioOutputUsesEnumeratedSetting(t *testing.T) {
	for _, setting := range adminSettingDefinitions(config.Config{}) {
		if setting.Key == "audio_device" {
			if setting.Type != "audio_device" {
				t.Fatalf("audio device setting type = %q, want audio_device", setting.Type)
			}
			return
		}
	}
	t.Fatal("audio device setting missing")
}
