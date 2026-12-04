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

func TestParseActiveWiFiUUIDs(t *testing.T) {
	got := parseActiveWiFiUUIDs("wifi-uuid:802-11-wireless\nlan-uuid:802-3-ethernet\n")
	if len(got) != 1 || got[0] != "wifi-uuid" {
		t.Fatalf("expected only active Wi-Fi UUID, got %v", got)
	}
}

func TestParseNetworkManagerWiFiDetails(t *testing.T) {
	got, ok := parseNetworkManagerWiFiDetails([]byte("Home Wi-Fi\ncorrect horse battery staple\n"))
	if !ok {
		t.Fatal("expected NetworkManager Wi-Fi details to parse")
	}
	if got.WiFiSSID != "Home Wi-Fi" || got.WiFiPass != "correct horse battery staple" {
		t.Fatal("parsed NetworkManager Wi-Fi credentials do not match")
	}
}

func TestParseNetworkManagerWiFiDetailsAllowsOpenNetwork(t *testing.T) {
	got, ok := parseNetworkManagerWiFiDetails([]byte("Open Wi-Fi\n--\n"))
	if !ok || got.WiFiSSID != "Open Wi-Fi" || got.WiFiPass != "" {
		t.Fatal("expected open Wi-Fi network to be restored with an empty password")
	}
}
