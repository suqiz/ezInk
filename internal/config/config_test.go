package config

import "testing"

func TestProductionConfig(t *testing.T) {
	for _, tc := range []struct {
		addr, origin, mode string
		valid              bool
	}{
		{"127.0.0.1:19081", "https://blog.example.org", "production", true},
		{"0.0.0.0:19081", "https://blog.example.org", "production", false},
		{"127.0.0.1:19081", "http://blog.example.org", "production", false},
		{"127.0.0.1:19081", "https://blog.example.org/admin", "production", false},
		{"127.0.0.1:19081", "https://blog.example.org:443", "production", false},
		{"127.0.0.1:19081", "https://user@blog.example.org", "production", false},
		{"127.0.0.1:19081", "http://127.0.0.1:19081", "preview", true},
	} {
		c := Config{Addr: tc.addr, BaseURL: tc.origin, Mode: tc.mode}
		if err := c.Validate(); (err == nil) != tc.valid {
			t.Errorf("%+v: unexpected validation result %v", c, err)
		}
	}
}
