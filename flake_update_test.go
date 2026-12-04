package main

import (
	"reflect"
	"testing"
)

func TestDeploymentFlakeUpdateCommands(t *testing.T) {
	want := [][]string{
		{"flake", "update", "--refresh", "nix-home"},
		{"flake", "update", "--refresh", "nix-home/nix-neovim", "nix-home/nix-hyprland"},
	}
	if got := deploymentFlakeUpdateCommands(); !reflect.DeepEqual(got, want) {
		t.Fatalf("deploymentFlakeUpdateCommands() = %v, want %v", got, want)
	}
}
