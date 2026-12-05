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
