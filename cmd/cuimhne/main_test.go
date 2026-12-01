package main

import (
	"bytes"
	"image/png"
	"testing"
)

func TestEmbeddedAppIconIsValidPNG(t *testing.T) {
	if len(appIcon) == 0 {
		t.Fatal("embedded appIcon is empty")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(appIcon))
	if err != nil {
		t.Fatalf("decode embedded appIcon PNG: %v", err)
	}
	if cfg.Width != 256 || cfg.Height != 256 {
		t.Fatalf("expected 256x256 embedded icon, got %dx%d", cfg.Width, cfg.Height)
	}
}
