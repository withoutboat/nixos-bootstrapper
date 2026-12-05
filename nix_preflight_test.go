package main

import (
	"strings"
	"testing"
)

func TestBuildNixPreflightCommandsUsesSelectedHostAndLocalOverrides(t *testing.T) {
	commands, err := buildNixPreflightCommands("/root/nix/nix-core", "lp-lecoo")
	if err != nil {
		t.Fatalf("buildNixPreflightCommands returned error: %v", err)
	}
	if len(commands) != 3 {
		t.Fatalf("expected 3 preflight stages, got %d", len(commands))
	}

	wantNames := []string{
		"flake metadata and input resolution",
		"selected system derivation evaluation",
		"selected system closure build",
	}
	for i, want := range wantNames {
		if commands[i].name != want {
			t.Errorf("stage %d: expected %q, got %q", i, want, commands[i].name)
		}
	}

	joined := make([]string, len(commands))
	for i, command := range commands {
		joined[i] = strings.Join(command.args, " ")
		if !strings.Contains(joined[i], "path:/root/nix/nix-home") ||
			!strings.Contains(joined[i], "path:/root/nix/nix-neovim") ||
			!strings.Contains(joined[i], "path:/root/nix/nix-hyprland") {
			t.Errorf("stage %q is missing local first-party flake overrides: %s", command.name, joined[i])
		}
		if strings.Contains(joined[i], "--no-build") {
			t.Errorf("stage %q must not disable builds required by IFD: %s", command.name, joined[i])
		}
	}

	if !strings.HasPrefix(joined[0], "flake metadata --json --no-write-lock-file ") {
		t.Errorf("first stage must resolve flake metadata without evaluating every output, got: %s", joined[0])
	}
	if !strings.Contains(joined[1], ".#nixosConfigurations.lp-lecoo.config.system.build.toplevel.drvPath") {
		t.Errorf("second stage must evaluate only the selected host derivation, got: %s", joined[1])
	}
	if !strings.HasPrefix(joined[2], "build .#nixosConfigurations.lp-lecoo.config.system.build.toplevel ") {
		t.Errorf("third stage must build the selected host closure, got: %s", joined[2])
	}
}

func TestBuildNixPreflightCommandsRejectsInvalidHost(t *testing.T) {
	if _, err := buildNixPreflightCommands("/root/nix/nix-core", "../other-host"); err == nil {
		t.Fatal("expected invalid host name to be rejected")
	}
}
