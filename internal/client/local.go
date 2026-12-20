package client

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"lanvia/internal/protocol"
)

type LocalConfig struct {
	PrivateKey string
	TLSSeed    string
	Name       string
	IP         netip.Addr
	Active     bool
	Connected  bool
	Peers      []LocalPeer
	Pairing    LocalGrant
}

type LocalGrant struct {
	Code    string
	Digest  [32]byte
	Expires time.Time
	UsedBy  string
}

type LocalPeer struct {
	ID        string
	Name      string
	Alias     string
	Version   string
	PublicKey string
	ProbeKey  string
	IP        netip.Addr
	Endpoint  netip.AddrPort
	SSHPort   int
}

func LoadLocal(path string) (LocalConfig, error) {
	var config LocalConfig
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return config, err
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return LocalConfig{}, err
	}
	if !protocol.ValidSecret(config.PrivateKey) || !protocol.ValidSecret(config.TLSSeed) ||
		!protocol.ValidDeviceName(config.Name) || !protocol.LocalNetwork.Contains(config.IP) ||
		!protocol.ValidTunnelIP(config.IP) || len(config.Peers) >= protocol.MaxDevices {
		return LocalConfig{}, errors.New("Lanvia 局域网配置无效")
	}
	for _, peer := range config.Peers {
		if !protocol.ValidSecret(peer.ID) || !protocol.ValidSecret(peer.PublicKey) ||
			!protocol.ValidSecret(peer.ProbeKey) || !protocol.LocalNetwork.Contains(peer.IP) ||
			!protocol.ValidLANEndpoint(peer.Endpoint) || !ValidPort(peer.SSHPort) {
			return LocalConfig{}, errors.New("Lanvia 局域网设备配置无效")
		}
	}
	return config, nil
}

func SaveLocal(path string, config LocalConfig) error {
	return saveJSON(path, config)
}

// LockLocal serializes read-modify-write operations with command-line clients.
func LockLocal(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := acquireLocalLock(file); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}
