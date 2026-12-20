package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"lanvia/internal/client"
	"lanvia/internal/lan"
	"lanvia/internal/protocol"
)

const localPairCodeLifetime = 15 * time.Minute

type localRuntime struct {
	mu           sync.Mutex
	discovery    *lan.Discovery
	networkError string
	pairing      bool
}

func (a app) localConfig() (client.LocalConfig, error) {
	return client.LoadLocal(a.configPath + ".lan")
}

func (a app) saveLocal(config client.LocalConfig) error {
	if err := client.SaveLocal(a.configPath+".lan", config); err != nil {
		return err
	}
	select {
	case a.changed <- struct{}{}:
	default:
	}
	return nil
}

// localIdentity is called with the LAN configuration lock held.
func (a app) localIdentity() (client.LocalConfig, error) {
	config, err := a.localConfig()
	if err != nil || config.PrivateKey != "" {
		return config, err
	}
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return config, err
	}
	seed, err := protocol.NewSecret()
	if err != nil {
		return config, err
	}
	name, _ := os.Hostname()
	if !protocol.ValidDeviceName(name) {
		name = "Lanvia " + runtime.GOOS
	}
	config.PrivateKey = hex.EncodeToString(key.Bytes())
	config.TLSSeed = seed
	config.Name = name
	_, config.IP = localPeerAddress(key.PublicKey().Bytes())
	return config, a.saveLocal(config)
}

func localPeerAddress(public []byte) (string, netip.Addr) {
	hash := sha256.Sum256(public)
	host := 1 + (int(hash[0])<<8|int(hash[1]))%65534
	return hex.EncodeToString(hash[:]), netip.AddrFrom4([4]byte{10, 232, byte(host >> 8), byte(host)})
}

func localPublic(config client.LocalConfig) ([]byte, error) {
	private, err := hex.DecodeString(config.PrivateKey)
	if err != nil {
		return nil, err
	}
	key, err := ecdh.X25519().NewPrivateKey(private)
	if err != nil {
		return nil, err
	}
	return key.PublicKey().Bytes(), nil
}

func (a app) localIdentityInfo(config client.LocalConfig) (lan.Identity, error) {
	public, err := localPublic(config)
	if err != nil {
		return lan.Identity{}, err
	}
	server, err := a.config()
	if err != nil {
		return lan.Identity{}, err
	}
	return lan.Identity{Name: config.Name, Version: clientVersion, PublicKey: hex.EncodeToString(public), SSHPort: server.SSHPort}, nil
}

func (a app) serveLAN(ctx context.Context) {
	lock, err := client.LockLocal(a.configPath + ".lan")
	if err != nil {
		a.setLANError(err)
		return
	}
	config, err := a.localIdentity()
	lock.Close()
	if err != nil {
		a.setLANError(err)
		return
	}
	cert, err := lan.Certificate(config.TLSSeed)
	if err != nil {
		a.setLANError(err)
		return
	}
	certPin, err := lan.CertificatePin(cert)
	if err != nil {
		a.setLANError(err)
		return
	}
	go func() { a.setLANError(lan.Serve(ctx, cert, a.acceptLocalPair)) }()
	a.setLANError(a.local.discovery.Run(ctx, func() lan.Advertisement {
		config, err := a.localConfig()
		if err != nil {
			return lan.Advertisement{}
		}
		public, err := localPublic(config)
		if err != nil {
			return lan.Advertisement{}
		}
		id, _ := localPeerAddress(public)
		return lan.Advertisement{
			ID: id, Name: config.Name, Version: clientVersion, CertPin: certPin,
			CodeReady: config.Pairing.UsedBy == "" && time.Now().Before(config.Pairing.Expires),
		}
	}))
}

func (a app) setLANError(err error) {
	if err != nil {
		a.local.mu.Lock()
		a.local.networkError = err.Error()
		a.local.mu.Unlock()
	}
}

func (a app) generateLocalCode() (string, error) {
	a.local.mu.Lock()
	defer a.local.mu.Unlock()
	lock, err := client.LockLocal(a.configPath + ".lan")
	if err != nil {
		return "", err
	}
	defer lock.Close()
	config, err := a.localIdentity()
	if err != nil {
		return "", err
	}
	cert, err := lan.Certificate(config.TLSSeed)
	if err != nil {
		return "", err
	}
	code, secret, err := lan.NewCode(cert)
	if err != nil {
		return "", err
	}
	config.Pairing = client.LocalGrant{Code: code, Digest: sha256.Sum256([]byte(secret)), Expires: time.Now().Add(localPairCodeLifetime)}
	return code, a.saveLocal(config)
}

func (a app) acceptLocalPair(request lan.PairRequest, source netip.Addr) (lan.PairResponse, error) {
	a.local.mu.Lock()
	defer a.local.mu.Unlock()
	lock, err := client.LockLocal(a.configPath + ".lan")
	if err != nil {
		return lan.PairResponse{}, err
	}
	defer lock.Close()
	config, err := a.localConfig()
	if err != nil {
		return lan.PairResponse{}, err
	}
	peer, err := localPeer(config, request.Identity, source)
	if err != nil {
		return lan.PairResponse{}, err
	}
	digest := sha256.Sum256([]byte(request.Secret))
	if !time.Now().Before(config.Pairing.Expires) ||
		subtle.ConstantTimeCompare(config.Pairing.Digest[:], digest[:]) != 1 ||
		(config.Pairing.UsedBy != "" && config.Pairing.UsedBy != peer.ID) {
		return lan.PairResponse{}, errors.New("配对码无效或已过期")
	}
	if a.local.pairing {
		return lan.PairResponse{}, errors.New("对方正在发起配对，请稍后重试")
	}
	info, err := a.localIdentityInfo(config)
	if err != nil {
		return lan.PairResponse{}, err
	}
	index := slices.IndexFunc(config.Peers, func(old client.LocalPeer) bool { return old.ID == peer.ID })
	if index >= 0 {
		peer.ProbeKey = config.Peers[index].ProbeKey
	} else if config.Pairing.UsedBy == peer.ID {
		return lan.PairResponse{}, errors.New("该配对已删除，请重新生成配对码")
	} else {
		peer.ProbeKey, err = protocol.NewSecret()
		if err != nil {
			return lan.PairResponse{}, err
		}
	}
	config.Pairing.UsedBy = peer.ID
	config.Pairing.Code = ""
	if err := a.storeLocalPair(config, peer); err != nil {
		return lan.PairResponse{}, err
	}
	return lan.PairResponse{Identity: info, ProbeKey: peer.ProbeKey}, nil
}

func (a app) localPair(ctx context.Context, address netip.Addr, targetID, certPin, code string) error {
	a.local.mu.Lock()
	if a.local.pairing {
		a.local.mu.Unlock()
		return errors.New("正在配对局域网设备")
	}
	lock, err := client.LockLocal(a.configPath + ".lan")
	if err != nil {
		a.local.mu.Unlock()
		return err
	}
	config, err := a.localIdentity()
	lock.Close()
	if err != nil {
		a.local.mu.Unlock()
		return err
	}
	a.local.pairing = true
	a.local.mu.Unlock()
	defer func() {
		a.local.mu.Lock()
		a.local.pairing = false
		a.local.mu.Unlock()
	}()
	info, err := a.localIdentityInfo(config)
	if err != nil {
		return err
	}
	response, err := lan.Pair(ctx, address, strings.TrimSpace(code), certPin, info)
	if err != nil {
		return err
	}
	a.local.mu.Lock()
	defer a.local.mu.Unlock()
	lock, err = client.LockLocal(a.configPath + ".lan")
	if err != nil {
		return err
	}
	defer lock.Close()
	config, err = a.localConfig()
	if err != nil {
		return err
	}
	peer, err := localPeer(config, response.Identity, address)
	if err != nil {
		return err
	}
	if (targetID != "" && targetID != peer.ID) || !protocol.ValidSecret(response.ProbeKey) {
		return errors.New("局域网设备身份与选中的设备不匹配")
	}
	peer.ProbeKey = response.ProbeKey
	return a.storeLocalPair(config, peer)
}

func localPeer(config client.LocalConfig, info lan.Identity, source netip.Addr) (client.LocalPeer, error) {
	if !protocol.ValidSecret(info.PublicKey) || !protocol.ValidDeviceName(info.Name) ||
		!client.ValidPort(info.SSHPort) || len(info.Version) > 32 {
		return client.LocalPeer{}, errors.New("局域网设备身份无效")
	}
	public, _ := hex.DecodeString(info.PublicKey)
	id, ip := localPeerAddress(public)
	if ip == config.IP || slices.ContainsFunc(config.Peers, func(old client.LocalPeer) bool {
		return old.IP == ip && old.ID != id
	}) {
		return client.LocalPeer{}, errors.New("局域网设备的固定 IP 冲突，无法配对")
	}
	if len(config.Peers) >= protocol.MaxDevices-1 &&
		!slices.ContainsFunc(config.Peers, func(old client.LocalPeer) bool { return old.ID == id }) {
		return client.LocalPeer{}, errors.New("已达到局域网配对设备上限")
	}
	return client.LocalPeer{
		ID: id, IP: ip, Name: info.Name, Version: info.Version, PublicKey: hex.EncodeToString(public),
		Endpoint: netip.AddrPortFrom(source, protocol.LocalTunnelPort), SSHPort: info.SSHPort,
	}, nil
}

func (a app) storeLocalPair(config client.LocalConfig, peer client.LocalPeer) error {
	index := slices.IndexFunc(config.Peers, func(old client.LocalPeer) bool { return old.ID == peer.ID })
	if index >= 0 {
		peer.Alias = config.Peers[index].Alias
		config.Peers[index] = peer
	} else {
		config.Peers = append(config.Peers, peer)
	}
	config.Active, config.Connected = true, true
	return a.saveLocal(config)
}

func (a app) setLANConnection(active, connected bool) error {
	a.local.mu.Lock()
	defer a.local.mu.Unlock()
	lock, err := client.LockLocal(a.configPath + ".lan")
	if err != nil {
		return err
	}
	defer lock.Close()
	config, err := a.localConfig()
	if err != nil {
		return err
	}
	if active && connected && len(config.Peers) == 0 {
		return errors.New("请先配对局域网设备")
	}
	if config.PrivateKey == "" || (!active && !config.Active) {
		return nil
	}
	config.Active, config.Connected = active, connected
	return a.saveLocal(config)
}

func (a app) changeLocalPeer(input desktopRequest) error {
	a.local.mu.Lock()
	defer a.local.mu.Unlock()
	lock, err := client.LockLocal(a.configPath + ".lan")
	if err != nil {
		return err
	}
	defer lock.Close()
	config, err := a.localConfig()
	if err != nil {
		return err
	}
	index := slices.IndexFunc(config.Peers, func(peer client.LocalPeer) bool { return peer.ID == input.LocalID })
	if index < 0 {
		return errors.New("未找到已配对的局域网设备")
	}
	if input.Action == "local-rename" {
		name := strings.TrimSpace(input.Name)
		if !protocol.ValidDeviceName(name) {
			return errors.New("设备名称不能为空，且最多 128 字节")
		}
		config.Peers[index].Alias = name
	} else {
		config.Peers = slices.Delete(config.Peers, index, index+1)
		if len(config.Peers) == 0 {
			config.Connected = false
		}
	}
	return a.saveLocal(config)
}
