package config

import "testing"

func TestLoad(t *testing.T) {
	tests := []struct {
		name, node, token, max string
		ok                     bool
		wantMax                int64
	}{
		{"defaults", "node-1", "secret", "", true, 2_000_000_000},
		{"custom cap", "node-1", "secret", "5000", true, 5000},
		{"no node name", "", "secret", "", false, 0},
		{"no token", "node-1", "", "", false, 0},
		{"cap isn't a number", "node-1", "secret", "2GB", false, 0},
		{"negative cap", "node-1", "secret", "-1", false, 0},
	}
	for _, tt := range tests {
		t.Setenv("OBJSTORE_NODE", tt.node)
		t.Setenv("OBJSTORE_TOKEN", tt.token)
		t.Setenv("OBJSTORE_MAX_BYTES", tt.max)
		c, err := Load()
		if (err == nil) != tt.ok || c.MaxBytes != tt.wantMax {
			t.Errorf("%s: got %+v, error %v", tt.name, c, err)
		}
	}
}
