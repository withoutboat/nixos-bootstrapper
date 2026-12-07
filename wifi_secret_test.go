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

	var document map[string]string
	if err := json.Unmarshal(got, &document); err != nil {
		t.Fatalf("decode generated Wi-Fi YAML/JSON: %v", err)
	}
	if document[initWiFiSSIDKey] != "Home Wi-Fi" ||
		document[initWiFiPasswordKey] != "correct horse battery staple" {
		t.Fatalf("unexpected InitNetwork credentials: %#v", document)
	}
}

func TestMergeWiFiSecretUpdatesFlatKeysAndPreservesOthers(t *testing.T) {
	existing := []byte(`{
		"InitNetwork_ssid": "Old Wi-Fi",
		"InitNetwork_password": "old-password",
		"Office_ssid": "Office Wi-Fi",
		"Office_password": "office-password"
	}`)

	got, err := mergeWiFiSecret(existing, "New Wi-Fi", "new-password")
	if err != nil {
		t.Fatalf("mergeWiFiSecret returned error: %v", err)
	}

	var document map[string]string
	if err := json.Unmarshal(got, &document); err != nil {
		t.Fatalf("decode merged Wi-Fi YAML/JSON: %v", err)
	}
	if document[initWiFiSSIDKey] != "New Wi-Fi" || document[initWiFiPasswordKey] != "new-password" {
		t.Fatalf("InitNetwork was not updated: %#v", document)
	}
	if document["Office_ssid"] != "Office Wi-Fi" || document["Office_password"] != "office-password" {
		t.Fatalf("existing network was not preserved: %#v", document)
	}
}

func TestMergeWiFiSecretMigratesLegacyNetworksList(t *testing.T) {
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

	var document map[string]string
	if err := json.Unmarshal(got, &document); err != nil {
		t.Fatalf("decode migrated Wi-Fi YAML/JSON: %v", err)
	}
	if document[initWiFiSSIDKey] != "New Wi-Fi" || document[initWiFiPasswordKey] != "new-password" {
		t.Fatalf("InitNetwork was not updated: %#v", document)
	}
	if document["Office_ssid"] != "Office Wi-Fi" || document["Office_password"] != "office-password" {
		t.Fatalf("legacy network was not migrated: %#v", document)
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
