package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResolveFlakeLockInput(t *testing.T) {
	var lock flakeLockFile
	fixture := `{
		"nodes": {
			"root": {"inputs": {"nix-home": "home"}},
			"home": {"inputs": {"nix-neovim": "neovim"}},
			"neovim": {"locked": {"owner": "withoutboat", "repo": "nix-neovim", "rev": "abc123"}}
		}
	}`
	if err := json.Unmarshal([]byte(fixture), &lock); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}

	node, err := resolveFlakeLockInput(lock, []string{"nix-home", "nix-neovim"})
	if err != nil {
		t.Fatalf("resolve nested input: %v", err)
	}
	if node.Locked.Rev != "abc123" {
		t.Fatalf("resolved revision = %q, want %q", node.Locked.Rev, "abc123")
	}
}

func TestResolveFlakeLockInputRejectsMissingPath(t *testing.T) {
	lock := flakeLockFile{
		Nodes: map[string]flakeLockNode{
			"root": {Inputs: map[string]json.RawMessage{}},
		},
	}
	_, err := resolveFlakeLockInput(lock, []string{"nix-home"})
	if err == nil || !strings.Contains(err.Error(), "nix-home") {
		t.Fatalf("expected missing-input error, got %v", err)
	}
}

func TestValidateLockedRevision(t *testing.T) {
	tests := []struct {
		name           string
		lockedRevision string
		remoteRevision string
		wantError      bool
	}{
		{name: "matches remote HEAD", lockedRevision: "abc123", remoteRevision: "abc123"},
		{name: "stale lock entry", lockedRevision: "old123", remoteRevision: "new123", wantError: true},
		{name: "missing lock revision", remoteRevision: "new123", wantError: true},
		{name: "missing remote revision", lockedRevision: "abc123", wantError: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateLockedRevision("nix-home/nix-neovim", test.lockedRevision, test.remoteRevision)
			if (err != nil) != test.wantError {
				t.Fatalf("validateLockedRevision() error = %v, wantError %v", err, test.wantError)
			}
		})
	}
}
