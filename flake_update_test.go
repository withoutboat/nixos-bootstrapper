package main

import (
	"reflect"
	"testing"
)

func TestDeploymentFlakeUpdateArgs(t *testing.T) {
	want := []string{"flake", "update"}
	if got := deploymentFlakeUpdateArgs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("deploymentFlakeUpdateArgs() = %v, want %v", got, want)
	}
}

func TestDeploymentNestedFlakeUpdateArgs(t *testing.T) {
	want := []string{"flake", "update", "nix-home/nix-neovim"}
	if got := deploymentNestedFlakeUpdateArgs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("deploymentNestedFlakeUpdateArgs() = %v, want %v", got, want)
	}
}
