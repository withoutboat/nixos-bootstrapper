package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHotReloadStateRoundTripAndCleanup(t *testing.T) {
	dir := t.TempDir()
	want := hotReloadState{
		WiFiSSID: "Home Wi-Fi",
		WiFiPass: "a secret password",
	}

	path, err := writeHotReloadState(dir, want)
	if err != nil {
		t.Fatalf("writeHotReloadState returned error: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat state file: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected state file permissions 0600, got %04o", info.Mode().Perm())
	}

	got, err := readHotReloadState(path)
	if err != nil {
		t.Fatalf("readHotReloadState returned error: %v", err)
	}
	if got != want {
		t.Fatal("restored Wi-Fi credentials do not match the saved values")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("expected hot-reload state file to be deleted after reading")
	}
}

func TestWriteHotReloadStateSkipsMissingSSID(t *testing.T) {
	path, err := writeHotReloadState(t.TempDir(), hotReloadState{WiFiPass: "unused"})
	if err != nil {
		t.Fatalf("writeHotReloadState returned error: %v", err)
	}
	if path != "" {
		t.Fatal("expected no state file when no Wi-Fi SSID was selected")
	}
}

func TestConsumeHotReloadStateRejectsPathsOutsideRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nixos-bootstrapper-state-test")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(hotReloadStateEnv, path)

	if _, err := consumeHotReloadStateFromEnv(); err == nil {
		t.Fatal("expected state paths outside /run to be rejected")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("unexpectedly removed a file outside /run")
	}
}
