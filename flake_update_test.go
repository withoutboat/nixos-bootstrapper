package main

import (
	"reflect"
	"testing"
)

func TestDeploymentFlakeUpdateArgs(t *testing.T) {
	want := []string{
		"flake", "lock",
		"--update-input", "nix-home",
		"--update-input", "nix-home/nix-neovim",
	}
	if got := deploymentFlakeUpdateArgs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("deploymentFlakeUpdateArgs() = %v, want %v", got, want)
	}
}
