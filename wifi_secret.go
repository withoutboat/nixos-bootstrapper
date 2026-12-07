package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const initWiFiNetworkName = "InitNetwork"

type wifiSecretNetwork struct {
	Name     string `json:"name"`
	SSID     string `json:"ssid"`
	Password string `json:"password,omitempty"`
	Priority int    `json:"priority"`
}

type wifiSecretDocument struct {
	Networks []wifiSecretNetwork `json:"networks"`
}

// mergeWiFiSecret updates only InitNetwork and preserves every other saved
// network. The JSON representation is valid YAML and is accepted by SOPS.
func mergeWiFiSecret(existing []byte, ssid, password string) ([]byte, error) {
	if strings.TrimSpace(ssid) == "" {
		return nil, fmt.Errorf("Wi-Fi SSID cannot be empty")
	}
	if strings.ContainsAny(ssid+password, "\r\n") {
		return nil, fmt.Errorf("Wi-Fi credentials must not contain line breaks")
	}

	document := wifiSecretDocument{Networks: []wifiSecretNetwork{}}
	if len(bytes.TrimSpace(existing)) != 0 {
		if err := json.Unmarshal(existing, &document); err != nil {
			return nil, fmt.Errorf("parse decrypted Wi-Fi secret: %w", err)
		}
	}
	if document.Networks == nil {
		document.Networks = []wifiSecretNetwork{}
	}

	updated := wifiSecretNetwork{
		Name:     initWiFiNetworkName,
		SSID:     ssid,
		Password: password,
		Priority: 100,
	}
	found := false
	for i := range document.Networks {
		if document.Networks[i].Name == initWiFiNetworkName {
			document.Networks[i] = updated
			found = true
			break
		}
	}
	if !found {
		document.Networks = append(document.Networks, updated)
	}

	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("serialize Wi-Fi secret: %w", err)
	}
	return append(encoded, '\n'), nil
}

// writeWiFiSecret creates or updates secrets/wifi.yaml and encrypts it with
// the recipients declared by nix-core/.sops.yaml. Plaintext exists only in a
// mode-0600 temporary file and is removed before this function returns.
func writeWiFiSecret(repoDir, ssid, password string) error {
	if strings.TrimSpace(repoDir) == "" {
		return fmt.Errorf("nix-core repository directory is empty")
	}
	if _, err := exec.LookPath("sops"); err != nil {
		return fmt.Errorf("sops is required to encrypt Wi-Fi credentials: %w", err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".sops.yaml")); err != nil {
		return fmt.Errorf("nix-core SOPS policy is unavailable: %w", err)
	}

	secretsDir := filepath.Join(repoDir, "secrets")
	if err := os.MkdirAll(secretsDir, 0700); err != nil {
		return fmt.Errorf("create secrets directory: %w", err)
	}
	secretPath := filepath.Join(secretsDir, "wifi.yaml")

	var existing []byte
	if _, err := os.Stat(secretPath); err == nil {
		command := exec.Command("sops", "--decrypt", "--output-type", "json", secretPath)
		command.Dir = repoDir
		decrypted, decryptErr := command.Output()
		if decryptErr != nil {
			return fmt.Errorf("decrypt existing Wi-Fi secret (check YubiKey and SOPS recipients): %w", decryptErr)
		}
		existing = decrypted
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect existing Wi-Fi secret: %w", err)
	}

	plaintext, err := mergeWiFiSecret(existing, ssid, password)
	if err != nil {
		return err
	}

	input, err := os.CreateTemp(secretsDir, ".wifi-*.yaml")
	if err != nil {
		return fmt.Errorf("create temporary Wi-Fi YAML: %w", err)
	}
	inputPath := input.Name()
	defer os.Remove(inputPath)
	if err := input.Chmod(0600); err != nil {
		input.Close()
		return fmt.Errorf("secure temporary Wi-Fi YAML: %w", err)
	}
	if _, err := input.Write(plaintext); err != nil {
		input.Close()
		return fmt.Errorf("write temporary Wi-Fi YAML: %w", err)
	}
	if err := input.Sync(); err != nil {
		input.Close()
		return fmt.Errorf("sync temporary Wi-Fi YAML: %w", err)
	}
	if err := input.Close(); err != nil {
		return fmt.Errorf("close temporary Wi-Fi YAML: %w", err)
	}

	encrypt := exec.Command("sops", "--encrypt", "--output-type", "yaml", inputPath)
	encrypt.Dir = repoDir
	ciphertext, err := encrypt.Output()
	if err != nil {
		return fmt.Errorf("encrypt Wi-Fi secret using nix-core SOPS recipients: %w", err)
	}
	if len(ciphertext) == 0 {
		return fmt.Errorf("SOPS returned an empty encrypted Wi-Fi secret")
	}

	output, err := os.CreateTemp(secretsDir, ".wifi-encrypted-*")
	if err != nil {
		return fmt.Errorf("create encrypted Wi-Fi temporary file: %w", err)
	}
	outputPath := output.Name()
	defer os.Remove(outputPath)
	if err := output.Chmod(0600); err != nil {
		output.Close()
		return fmt.Errorf("secure encrypted Wi-Fi temporary file: %w", err)
	}
	if _, err := output.Write(ciphertext); err != nil {
		output.Close()
		return fmt.Errorf("write encrypted Wi-Fi secret: %w", err)
	}
	if err := output.Sync(); err != nil {
		output.Close()
		return fmt.Errorf("sync encrypted Wi-Fi secret: %w", err)
	}
	if err := output.Close(); err != nil {
		return fmt.Errorf("close encrypted Wi-Fi secret: %w", err)
	}
	if err := os.Rename(outputPath, secretPath); err != nil {
		return fmt.Errorf("atomically install encrypted Wi-Fi secret: %w", err)
	}
	return nil
}
