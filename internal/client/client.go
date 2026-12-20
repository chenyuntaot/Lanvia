package client

import (
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"lanvia/internal/protocol"
)

func ServerURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("请输入 HTTPS 服务器地址，例如 https://lanvia.example.com")
	}
	u.Host = strings.ToLower(u.Host)
	if u.Port() == "443" {
		u.Host = strings.TrimSuffix(u.Host, ":443")
	}
	u.Path = ""
	u.RawPath = ""
	return u.String(), nil
}

func ConfigPath() (string, error) {
	if path := os.Getenv("LANVIA_CONFIG"); path != "" {
		return path, nil
	}
	if path := os.Getenv("ABILO_CONFIG"); path != "" {
		return path, nil
	}
	// Keep using the original storage locations so both releases share the saved identity.
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		return "/var/lib/abilo/standalone.json", nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Abilo", "standalone.json"), nil
}

type Config struct {
	Server       string
	Token        string
	PrivateKey   string
	IP           netip.Addr
	SSHPort      int
	Connected    bool
	Pending      bool
	RecoveryHash string `json:",omitempty"`
}

func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{SSHPort: 22}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return Config{}, err
	}
	if config.Server == "" && config.Token == "" && config.PrivateKey == "" && !config.IP.IsValid() {
		if config.SSHPort == 0 {
			config.SSHPort = 22
		}
		if !ValidPort(config.SSHPort) {
			return Config{}, errors.New("Lanvia 本地配置无效")
		}
		return config, nil
	}
	config.Server, err = ServerURL(config.Server)
	if err != nil {
		return Config{}, err
	}
	if !ValidPort(config.SSHPort) || !protocol.ValidSecret(config.Token) ||
		!protocol.ValidSecret(config.PrivateKey) || (!config.Pending && !protocol.ValidIP(config.IP)) {
		return Config{}, errors.New("Lanvia 本地配置无效")
	}
	return config, nil
}

type Status struct {
	State string
	IPs   []string
}

func ValidPort(port int) bool {
	return port >= 1 && port <= 65535
}

func SaveConfig(path string, config Config) error {
	return saveJSON(path, config)
}

func saveJSON(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".config-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	writeErr := json.NewEncoder(temp).Encode(value)
	if err := errors.Join(writeErr, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
