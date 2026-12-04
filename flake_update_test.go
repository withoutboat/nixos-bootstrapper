package main

import (
	"reflect"
	"testing"
)

func TestDeploymentFlakeUpdateArgs(t *testing.T) {
	want := []string{"flake", "update", "--refresh"}
	if got := deploymentFlakeUpdateArgs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("deploymentFlakeUpdateArgs() = %v, want %v", got, want)
	}
}
