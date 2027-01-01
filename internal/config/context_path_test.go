package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeContextPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"/", ""},
		{"   ", ""},
		{"powermedia", "/powermedia"},
		{"/powermedia", "/powermedia"},
		{"/powermedia/", "/powermedia"},
		{"//powermedia//", "/powermedia"},
	}
	for _, tc := range cases {
		if got := NormalizeContextPath(tc.in); got != tc.want {
			t.Fatalf("NormalizeContextPath(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestLoadNormalizesServerContextPath(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.yml")
	yamlText := "server:\n  port: 8200\n  context_path: powermedia/\n"
	if err := os.WriteFile(path, []byte(yamlText), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.ContextPath != "/powermedia" {
		t.Fatalf("ContextPath=%q want /powermedia", c.Server.ContextPath)
	}
	if c.NormalizedContextPath() != "/powermedia" {
		t.Fatalf("NormalizedContextPath=%q", c.NormalizedContextPath())
	}
}
