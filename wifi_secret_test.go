package main

import (
	"encoding/json"
	"testing"
)

func TestMergeWiFiSecretCreatesInitNetwork(t *testing.T) {
	got, err := mergeWiFiSecret(nil, "Home Wi-Fi", "correct horse battery staple")
	if err != nil {
		t.Fatalf("mergeWiFiSecret returned error: %v", err)
	}

	var document wifiSecretDocument
	if err := json.Unmarshal(got, &document); err != nil {
		t.Fatalf("decode generated Wi-Fi YAML/JSON: %v", err)
	}
	if len(document.Networks) != 1 {
		t.Fatalf("expected one network, got %d", len(document.Networks))
	}
	network := document.Networks[0]
	if network.Name != initWiFiNetworkName || network.SSID != "Home Wi-Fi" ||
		network.Password != "correct horse battery staple" || network.Priority != 100 {
		t.Fatalf("unexpected InitNetwork: %#v", network)
	}
}

func TestMergeWiFiSecretUpdatesInitNetworkAndPreservesOthers(t *testing.T) {
	existing := []byte(`{
		"networks": [
			{"name":"InitNetwork","ssid":"Old Wi-Fi","password":"old-password","priority":100},
			{"name":"Office","ssid":"Office Wi-Fi","password":"office-password","priority":50}
		]
	}`)

	got, err := mergeWiFiSecret(existing, "New Wi-Fi", "new-password")
	if err != nil {
		t.Fatalf("mergeWiFiSecret returned error: %v", err)
	}

	var document wifiSecretDocument
	if err := json.Unmarshal(got, &document); err != nil {
		t.Fatalf("decode merged Wi-Fi YAML/JSON: %v", err)
	}
	if len(document.Networks) != 2 {
		t.Fatalf("expected two networks, got %d", len(document.Networks))
	}
	if document.Networks[0].SSID != "New Wi-Fi" || document.Networks[0].Password != "new-password" {
		t.Fatalf("InitNetwork was not updated: %#v", document.Networks[0])
	}
	if document.Networks[1].Name != "Office" || document.Networks[1].SSID != "Office Wi-Fi" {
		t.Fatalf("existing network was not preserved: %#v", document.Networks[1])
	}
}

func TestMergeWiFiSecretRejectsEmptySSIDAndNewlines(t *testing.T) {
	for _, test := range []struct {
		name string
		ssid string
		pass string
	}{
		{name: "empty SSID", ssid: "  ", pass: "password"},
		{name: "newline in SSID", ssid: "bad\nssid", pass: "password"},
		{name: "newline in password", ssid: "Home", pass: "bad\npassword"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := mergeWiFiSecret(nil, test.ssid, test.pass); err == nil {
				t.Fatal("expected invalid Wi-Fi credentials to be rejected")
			}
		})
	}
}
