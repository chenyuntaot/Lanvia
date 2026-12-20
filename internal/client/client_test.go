package client

import (
	"path/filepath"
	"testing"
)

func TestLoadConfigAllowsClearedServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lanvia.json")
	if err := SaveConfig(path, Config{SSHPort: 2222}); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if config.Server != "" || config.Token != "" || config.PrivateKey != "" || config.SSHPort != 2222 {
		t.Fatalf("unexpected cleared config: %+v", config)
	}
}
