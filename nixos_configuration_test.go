package main

import "testing"

func TestContainsString(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		target string
		want   bool
	}{
		{name: "present", values: []string{"pc-th", "lp-lecoo"}, target: "lp-lecoo", want: true},
		{name: "absent", values: []string{"pc-th"}, target: "lp-lecoo", want: false},
		{name: "empty", values: nil, target: "lp-lecoo", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := containsString(tt.values, tt.target); got != tt.want {
				t.Fatalf("containsString(%v, %q) = %v, want %v", tt.values, tt.target, got, tt.want)
			}
		})
	}
}
func TestDecodeNixOSConfigurations(t *testing.T) {
	tests := []struct {
		name    string
		stdout  string
		want    []string
		wantErr bool
	}{
		{name: "valid JSON", stdout: `["lp-lecoo","pc-th"]`, want: []string{"lp-lecoo", "pc-th"}},
		{name: "whitespace around JSON", stdout: " \n[\"lp-lecoo\"]\n", want: []string{"lp-lecoo"}},
		{name: "warning mixed into stdout", stdout: "warning: Git tree is dirty\n[\"lp-lecoo\"]", wantErr: true},
		{name: "empty configurations", stdout: "[]", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decodeNixOSConfigurations([]byte(tt.stdout))
			if (err != nil) != tt.wantErr {
				t.Fatalf("decodeNixOSConfigurations() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && !equalStrings(got, tt.want) {
				t.Fatalf("decodeNixOSConfigurations() = %v, want %v", got, tt.want)
			}
		})
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
