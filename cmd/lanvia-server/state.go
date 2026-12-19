package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"lanvia/internal/protocol"
)

var (
	errInvalidCode         = errors.New("配对码已失效或已使用")
	errConflictingIdentity = errors.New("设备身份冲突")
	errDeviceLimit         = errors.New("设备数量已达上限")
)

var errMissingRecoveryDevice = errors.New("该设备记录已不存在，请刷新设备列表")
var errDeviceOnline = errors.New("该设备仍在线，暂时无法删除")
var errDeviceChanged = errors.New("设备记录已变化，请刷新设备列表")

type pairingGrant struct {
	expires time.Time
	replace string
}

type member struct {
	ID        uint64     `json:"id"`
	PublicKey string     `json:"publicKey"`
	Name      string     `json:"name"`
	SSHPort   int        `json:"sshPort"`
	Version   string     `json:"version,omitempty"`
	LastSeen  *time.Time `json:"lastSeen,omitempty"`
}

type presence struct {
	seen     time.Time
	report   protocol.Report
	cookie   string
	endpoint netip.AddrPort
	observed time.Time
	relay    *relaySession
}

type store struct {
	mu       sync.Mutex
	path     string
	devices  map[string]member
	active   map[uint64]*presence
	cookies  map[string]uint64
	codes    map[string]pairingGrant
	probeKey []byte
	dirty    bool
}

func openStore(path string) (*store, error) {
	key, err := protocol.NewSecret()
	if err != nil {
		return nil, err
	}
	secret, _ := hex.DecodeString(key)
	s := &store{
		path: path, devices: make(map[string]member), active: make(map[uint64]*presence),
		cookies: make(map[string]uint64), codes: make(map[string]pairingGrant), probeKey: secret,
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.devices); err != nil {
		return nil, err
	}
	if s.devices == nil {
		return nil, errors.New("invalid device registry")
	}
	return s, nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (s *store) save() error {
	temp, err := os.CreateTemp(filepath.Dir(s.path), ".devices-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	writeErr := json.NewEncoder(temp).Encode(s.devices)
	if err := errors.Join(writeErr, temp.Sync(), temp.Close()); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), s.path); err != nil {
		return err
	}
	s.dirty = false
	return nil
}

func (s *store) checkpoint() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty {
		return nil
	}
	return s.save()
}

func (s *store) issue(deviceID uint64) (pairingCode, error) {
	code, err := protocol.NewSecret()
	if err != nil {
		return pairingCode{}, err
	}
	now := time.Now()
	expires := now.Add(pairingLifetime).UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, grant := range s.codes {
		if !grant.expires.After(now) {
			delete(s.codes, key)
		}
	}
	if len(s.codes) >= 128 {
		return pairingCode{}, errors.New("too many active pairing codes")
	}
	var replace string
	if deviceID != 0 {
		for hash, device := range s.devices {
			if device.ID == deviceID {
				replace = hash
				break
			}
		}
		if replace == "" {
			return pairingCode{}, errMissingRecoveryDevice
		}
		code = protocol.RecoveryPrefix + code
	}
	s.codes[digest(code)] = pairingGrant{expires: expires, replace: replace}
	return pairingCode{Code: code, ExpiresAt: expires}, nil
}

func (s *store) enroll(input protocol.Enrollment) (member, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash := digest(input.Token)
	code := digest(input.Code)
	grant := s.codes[code]
	if old, ok := s.devices[hash]; ok {
		if old.PublicKey != input.PublicKey ||
			(grant.expires.After(time.Now()) && grant.replace != "" && grant.replace != hash) {
			return member{}, errConflictingIdentity
		}
		if grant.replace == "" && grant.expires.After(time.Now()) {
			delete(s.codes, code)
		}
		return old, nil
	}
	if !grant.expires.After(time.Now()) {
		return member{}, errInvalidCode
	}
	previous := s.devices[grant.replace]
	if grant.replace != "" && previous.ID == 0 {
		return member{}, errMissingRecoveryDevice
	}
	if previous.ID == 0 && len(s.devices) >= protocol.MaxDevices {
		return member{}, errDeviceLimit
	}
	used := make(map[uint64]bool)
	for _, device := range s.devices {
		if device.PublicKey == input.PublicKey {
			return member{}, errConflictingIdentity
		}
		used[device.ID] = true
	}
	id := previous.ID
	if id == 0 {
		id = 1
		for used[id] {
			id++
		}
	}
	device := member{ID: id, PublicKey: input.PublicKey, Name: input.Name, SSHPort: input.SSHPort}
	if previous.ID != 0 {
		device.Name = previous.Name
		device.LastSeen = previous.LastSeen
		device.Version = previous.Version
	}
	s.devices[hash] = device
	delete(s.devices, grant.replace)
	if err := s.save(); err != nil {
		delete(s.devices, hash)
		if previous.ID != 0 {
			s.devices[grant.replace] = previous
		}
		return member{}, err
	}
	if previous.ID != 0 {
		s.removePresence(id)
	}
	delete(s.codes, code)
	return device, nil
}

func (s *store) removePresence(id uint64) {
	if p := s.active[id]; p != nil {
		delete(s.cookies, p.cookie)
		if p.relay != nil {
			p.relay.cancel()
		}
		delete(s.active, id)
	}
}

func (s *store) revoke(id uint64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, device := range s.devices {
		if device.ID != id {
			continue
		}
		delete(s.devices, token)
		if err := s.save(); err != nil {
			s.devices[token] = device
			return false, err
		}
		s.removePresence(id)
		return true, nil
	}
	return false, nil
}

func (s *store) changeDevice(id uint64, actor string, admin, remove bool, change protocol.DeviceChange) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.devices[actor]; !admin && (!ok || remove) {
		return errUnauthorized
	}
	for token, device := range s.devices {
		if device.ID != id {
			continue
		}
		if !admin && token != actor {
			return errUnauthorized
		}
		if digest(device.PublicKey) != change.Revision {
			return errDeviceChanged
		}
		if remove && device.LastSeen != nil && time.Since(*device.LastSeen) < protocol.ReportFreshness {
			return errDeviceOnline
		}
		updated := device
		if remove {
			delete(s.devices, token)
		} else {
			updated.Name = strings.TrimSpace(change.Name)
			s.devices[token] = updated
		}
		if err := s.save(); err != nil {
			s.devices[token] = device
			return err
		}
		if remove {
			s.removePresence(device.ID)
		}
		return nil
	}
	return errDeviceChanged
}

func (s *store) presence(id uint64) (*presence, error) {
	p := s.active[id]
	if p != nil {
		return p, nil
	}
	cookie, err := protocol.NewSecret()
	if err != nil {
		return nil, err
	}
	p = &presence{cookie: cookie}
	s.cookies[cookie] = id
	s.active[id] = p
	return p, nil
}

func (s *store) sync(hash string, report protocol.Report) (protocol.NetworkState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	device, ok := s.devices[hash]
	if !ok {
		return protocol.NetworkState{}, errUnauthorized
	}
	p, err := s.presence(device.ID)
	if err != nil {
		return protocol.NetworkState{}, err
	}
	now := time.Now().UTC()
	previous := device
	device.SSHPort = report.SSHPort
	device.Version = report.Version
	device.LastSeen = &now
	s.devices[hash] = device
	s.dirty = true
	if previous.LastSeen == nil || previous.SSHPort != device.SSHPort || previous.Version != device.Version {
		if err := s.save(); err != nil {
			s.devices[hash] = previous
			return protocol.NetworkState{}, err
		}
	}
	p.report = report
	p.seen = now
	state := protocol.NetworkState{Cookie: p.cookie}
	for _, other := range s.devices {
		if other.ID == device.ID {
			continue
		}
		remote := s.active[other.ID]
		if remote == nil || !remote.online(now) {
			continue
		}
		mac := hmac.New(sha256.New, s.probeKey)
		// Include both identities so a reused IP receives a fresh discovery key.
		first, second := device.PublicKey, other.PublicKey
		if first > second {
			first, second = second, first
		}
		mac.Write([]byte(first + second))
		peer := protocol.Peer{
			IP: protocol.DeviceIP(other.ID), PublicKey: other.PublicKey,
			ProbeKey:  hex.EncodeToString(mac.Sum(nil)),
			Endpoints: append([]netip.AddrPort(nil), remote.report.LAN...),
		}
		if now.Sub(remote.observed) < protocol.ReportFreshness && !slices.Contains(peer.Endpoints, remote.endpoint) {
			peer.Endpoints = append(peer.Endpoints, remote.endpoint)
		}
		state.Peers = append(state.Peers, peer)
	}
	return state, nil
}

func (p *presence) online(now time.Time) bool {
	return !p.seen.IsZero() && now.Sub(p.seen) < protocol.ReportFreshness
}

func (s *store) observe(cookie string, endpoint netip.AddrPort) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.active[s.cookies[cookie]]
	if p != nil && p.online(time.Now()) {
		p.endpoint = endpoint
		p.observed = time.Now()
	}
}

func (s *store) list() []protocol.Device {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	list := make([]protocol.Device, 0, len(s.devices))
	for _, device := range s.devices {
		entry := protocol.Device{
			ID: device.ID, Name: device.Name, IPs: []string{protocol.DeviceIP(device.ID).String()},
			SSHPort: device.SSHPort, Version: device.Version, LastSeen: device.LastSeen,
			Revision: digest(device.PublicKey),
		}
		if p := s.active[device.ID]; p != nil && !p.seen.IsZero() {
			entry.Online = p.online(now)
			if entry.Online {
				entry.Links = p.report.Links
			}
		}
		list = append(list, entry)
	}
	slices.SortFunc(list, func(a, b protocol.Device) int { return int(a.ID) - int(b.ID) })
	return list
}
