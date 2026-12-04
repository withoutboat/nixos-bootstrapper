package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const hotReloadStateEnv = "NIXOS_BOOTSTRAPPER_STATE_FILE"

type hotReloadState struct {
	WiFiSSID string `json:"wifi_ssid"`
	WiFiPass string `json:"wifi_pass"`
}

// writeHotReloadState stores only the Wi-Fi credentials needed by the next
// process. The file is created with owner-only permissions on a tmpfs-backed
// directory and is consumed (then deleted) by the replacement process.
func writeHotReloadState(dir string, state hotReloadState) (string, error) {
	if state.WiFiSSID == "" {
		return "", nil
	}

	file, err := os.CreateTemp(dir, "nixos-bootstrapper-state-*")
	if err != nil {
		return "", fmt.Errorf("create temporary state file: %w", err)
	}
	path := file.Name()
	if err := file.Chmod(0600); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("secure temporary state file: %w", err)
	}
	if err := json.NewEncoder(file).Encode(state); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write temporary state file: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("sync temporary state file: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close temporary state file: %w", err)
	}
	return path, nil
}

func readHotReloadState(path string) (state hotReloadState, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return state, fmt.Errorf("inspect temporary state file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return state, fmt.Errorf("temporary state file has unsafe type or permissions")
	}
	defer func() {
		_ = os.Remove(path)
	}()

	file, err := os.Open(path)
	if err != nil {
		return state, fmt.Errorf("open temporary state file: %w", err)
	}
	defer file.Close()

	if err := json.NewDecoder(io.LimitReader(file, 64*1024)).Decode(&state); err != nil {
		return hotReloadState{}, fmt.Errorf("decode temporary state file: %w", err)
	}
	if strings.TrimSpace(state.WiFiSSID) == "" {
		return hotReloadState{}, fmt.Errorf("temporary state file does not contain a Wi-Fi SSID")
	}
	return state, nil
}

func parseActiveWiFiUUIDs(output string) []string {
	var uuids []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.SplitN(line, ":", 2)
		if len(fields) == 2 && fields[0] != "" && fields[1] == "802-11-wireless" {
			uuids = append(uuids, fields[0])
		}
	}
	return uuids
}

func parseNetworkManagerWiFiDetails(output []byte) (hotReloadState, bool) {
	lines := strings.SplitN(strings.TrimSuffix(string(output), "\n"), "\n", 2)
	if len(lines) == 0 {
		return hotReloadState{}, false
	}
	ssid := strings.TrimSuffix(lines[0], "\r")
	if strings.TrimSpace(ssid) == "" || ssid == "--" {
		return hotReloadState{}, false
	}

	password := ""
	if len(lines) > 1 {
		password = strings.TrimSuffix(lines[1], "\r")
		if password == "--" {
			password = ""
		}
	}
	return hotReloadState{WiFiSSID: ssid, WiFiPass: password}, true
}

// restoreWiFiFromNetworkManager supports the first hot reload from an older
// bootstrapper build, which cannot hand off in-memory credentials itself.
// nmcli persists the connection profile when "dev wifi connect" is used.
func restoreWiFiFromNetworkManager() (hotReloadState, bool) {
	active, err := exec.Command("nmcli", "--escape", "no", "-t", "-f", "UUID,TYPE", "connection", "show", "--active").Output()
	if err != nil {
		return hotReloadState{}, false
	}

	for _, uuid := range parseActiveWiFiUUIDs(string(active)) {
		details, err := exec.Command(
			"nmcli", "--escape", "no", "--show-secrets", "-g",
			"802-11-wireless.ssid,802-11-wireless-security.psk",
			"connection", "show", uuid,
		).Output()
		if err != nil {
			continue
		}
		if state, ok := parseNetworkManagerWiFiDetails(details); ok {
			return state, true
		}
	}
	return hotReloadState{}, false
}

func consumeHotReloadStateFromEnv() (hotReloadState, error) {
	path := os.Getenv(hotReloadStateEnv)
	_ = os.Unsetenv(hotReloadStateEnv)
	if path == "" {
		return hotReloadState{}, nil
	}

	// Only consume files created by this bootstrapper in /run. This prevents
	// an inherited environment variable from pointing at an arbitrary file.
	if filepath.Dir(path) != "/run" || !strings.HasPrefix(filepath.Base(path), "nixos-bootstrapper-state-") {
		return hotReloadState{}, fmt.Errorf("invalid hot-reload state file location")
	}
	return readHotReloadState(path)
}
