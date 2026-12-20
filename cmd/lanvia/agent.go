package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"lanvia/internal/client"
	"lanvia/internal/lan"
	"lanvia/internal/protocol"
	"lanvia/internal/tunnel"
)

var apiClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type apiError struct {
	status int
	code   string
	text   string
}

func (e *apiError) Error() string {
	if e.text == "" {
		return fmt.Sprintf("Lanvia API 返回 HTTP %d", e.status)
	}
	return fmt.Sprintf("Lanvia API 返回 HTTP %d：%s", e.status, e.text)
}

func unregisteredDevice(err error) bool {
	var response *apiError
	return errors.As(err, &response) && response.status == http.StatusUnauthorized &&
		response.code == protocol.UnregisteredDevice
}

func request(ctx context.Context, config client.Config, method, path string, body any, dest any) error {
	return requestWithAuth(ctx, config, method, path, body, dest, "", "")
}

func requestWithAuth(ctx context.Context, config client.Config, method, path string, body any, dest any, username, password string) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, config.Server+protocol.API+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	// The original prefix lets older servers record the Lanvia client's version.
	req.Header.Set("User-Agent", "Abilo/"+clientVersion)
	if username != "" {
		req.SetBasicAuth(username, password)
	} else if config.Token != "" && path != "enroll" {
		req.Header.Set("Authorization", "Bearer "+config.Token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := apiClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		var message string
		if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
			read, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
			message = strings.TrimSpace(string(read))
		}
		return &apiError{status: resp.StatusCode, code: resp.Header.Get(protocol.ErrorHeader), text: message}
	}
	if dest != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(dest)
	}
	return nil
}

type agentStatus struct {
	mu       sync.Mutex
	state    string
	err      error
	config   client.Config
	lanLinks []protocol.Link
	lastSeen map[string]time.Time
}

func (a app) updateState(state string, config client.Config, err error) {
	a.runtime.mu.Lock()
	defer a.runtime.mu.Unlock()
	if err != nil && (a.runtime.err == nil || a.runtime.err.Error() != err.Error()) {
		log.Print(err)
	}
	a.runtime.state, a.runtime.config, a.runtime.err = state, config, err
}

func sameIdentity(a, b client.Config) bool {
	return a.Token == b.Token && a.Server == b.Server && a.IP == b.IP && a.PrivateKey == b.PrivateKey
}

func (a app) agent(ctx context.Context) {
	var running *tunnel.Tunnel
	var stop context.CancelFunc
	var syncAt time.Time
	var lastGood time.Time
	var state protocol.NetworkState
	var observation netip.AddrPort
	var lastConfig client.Config
	var adapterBlocked bool
	if a.local != nil {
		go a.serveLAN(ctx)
	}
	closeTunnel := func() {
		if running != nil {
			if stop != nil {
				stop()
				stop = nil
			}
			running.Close()
			running = nil
			a.updateLANLinks(nil)
		}
		syncAt = time.Time{}
		lastGood = time.Time{}
	}
	defer closeTunnel()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		config, err := a.config()
		var local client.LocalConfig
		if a.local != nil {
			var localErr error
			local, localErr = a.localConfig()
			if localErr != nil {
				local = client.LocalConfig{}
			}
			if err == nil && local.Active {
				config = localTunnelConfig(local, config.SSHPort)
			}
		}
		switch {
		case err != nil:
			closeTunnel()
			a.updateState("Stopped", config, err)
		case local.Active && config.IP == local.IP:
			if !config.Connected {
				closeTunnel()
				a.updateState("Stopped", config, nil)
				adapterBlocked = false
				break
			}
			if !sameIdentity(lastConfig, config) || !lastConfig.Connected {
				closeTunnel()
				adapterBlocked = false
			}
			if !adapterBlocked && running == nil {
				a.updateState("Starting", config, nil)
				running, err = tunnel.Open(ctx, config)
				if err != nil {
					adapterBlocked = true
					a.updateState("Stopped", config, err)
				}
			}
			if running != nil && !time.Now().Before(syncAt) {
				syncAt = time.Now().Add(2 * time.Second)
				state := a.localNetworkState(local)
				err = running.Update(state)
				if err == nil {
					running.Poll(state, netip.AddrPort{})
					a.updateLANLinks(running.Report(config.SSHPort).Links)
					a.updateState("Running", config, nil)
				} else {
					a.updateState("Reconnecting", config, err)
				}
			}
		case config.Token == "" || config.Pending:
			closeTunnel()
			a.updateState("Unpaired", config, nil)
		case !config.Connected:
			closeTunnel()
			a.updateState("Stopped", config, nil)
			adapterBlocked = false
		default:
			if !sameIdentity(lastConfig, config) || !lastConfig.Connected {
				closeTunnel()
				adapterBlocked = false
			}
			if !adapterBlocked && running == nil && !time.Now().Before(syncAt) {
				// Check the device token before asking for local network privileges.
				err = request(ctx, config, http.MethodGet, "view", nil, nil)
				if err == nil {
					a.updateState("Starting", config, nil)
					running, err = tunnel.Open(ctx, config)
					if err != nil {
						adapterBlocked = true
					}
				}
				if err != nil {
					switch {
					case unregisteredDevice(err):
						a.updateState("NeedsLogin", config, err)
					case adapterBlocked:
						a.updateState("Stopped", config, err)
					default:
						a.updateState("Reconnecting", config, err)
					}
					syncAt = time.Now().Add(protocol.SyncInterval)
				} else {
					stop = startRelay(ctx, running, config)
					lastGood = time.Now()
					observation = netip.AddrPort{}
				}
			}
			if running != nil && time.Now().After(syncAt) {
				syncAt = time.Now().Add(protocol.SyncInterval)
				report := running.Report(config.SSHPort)
				state, err = a.sync(ctx, config, report)
				if err == nil {
					err = running.Update(state)
				}
				switch {
				case unregisteredDevice(err):
					_ = running.Update(protocol.NetworkState{})
					observation = netip.AddrPort{}
					a.updateState("NeedsLogin", config, err)
				case err == nil:
					lastGood = time.Now()
					if state.UDPPort == 0 {
						observation = netip.AddrPort{}
					}
					if state.UDPPort != 0 && (!observation.IsValid() || observation.Port() != state.UDPPort) {
						observation = discoveryAddress(ctx, config.Server, state.UDPPort)
					}
					running.Poll(state, observation)
					a.updateState("Running", config, nil)
				default:
					observation = netip.AddrPort{}
					if time.Since(lastGood) >= protocol.ReportFreshness {
						// Drop stale peers while retaining the local adapter and saved identity.
						_ = running.Update(protocol.NetworkState{})
					}
					a.updateState("Reconnecting", config, err)
				}
			}
		}
		lastConfig = config
		select {
		case <-ctx.Done():
		case <-a.changed:
			adapterBlocked = false
			syncAt = time.Time{}
		case <-tick.C:
		}
	}
}

func startRelay(ctx context.Context, running *tunnel.Tunnel, config client.Config) context.CancelFunc {
	life, cancel := context.WithCancel(ctx)
	go running.Relay(life, config)
	return cancel
}

func (a app) sync(ctx context.Context, config client.Config, report protocol.Report) (protocol.NetworkState, error) {
	var state protocol.NetworkState
	err := request(ctx, config, http.MethodPost, "sync", report, &state)
	return state, err
}

func discoveryAddress(ctx context.Context, server string, port uint16) netip.AddrPort {
	if port == 0 {
		return netip.AddrPort{}
	}
	url, err := url.Parse(server)
	if err != nil {
		return netip.AddrPort{}
	}
	resolve, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupNetIP(resolve, "ip4", url.Hostname())
	if err != nil || len(addrs) == 0 {
		return netip.AddrPort{}
	}
	addr := netip.AddrPortFrom(addrs[0].Unmap(), port)
	if !protocol.ValidEndpoint(addr) {
		return netip.AddrPort{}
	}
	return addr
}

func localTunnelConfig(local client.LocalConfig, port int) client.Config {
	return client.Config{PrivateKey: local.PrivateKey, IP: local.IP, SSHPort: port, Connected: local.Connected}
}

func (a app) localNetworkState(config client.LocalConfig) protocol.NetworkState {
	candidates := a.local.discovery.Candidates()
	byID := make(map[string]netip.Addr, len(candidates))
	for _, candidate := range candidates {
		byID[candidate.ID] = candidate.Address
	}
	state := protocol.NetworkState{Peers: make([]protocol.Peer, 0, len(config.Peers))}
	onLink := lan.LocalCheck()
	for _, saved := range config.Peers {
		peer := protocol.Peer{IP: saved.IP, PublicKey: saved.PublicKey, ProbeKey: saved.ProbeKey}
		if onLink(saved.Endpoint.Addr()) {
			peer.Endpoints = append(peer.Endpoints, saved.Endpoint)
		}
		if addr := byID[saved.ID]; addr != saved.Endpoint.Addr() && onLink(addr) {
			peer.Endpoints = append(peer.Endpoints, netip.AddrPortFrom(addr, protocol.LocalTunnelPort))
		}
		state.Peers = append(state.Peers, peer)
	}
	return state
}

func (a app) updateLANLinks(links []protocol.Link) {
	a.runtime.mu.Lock()
	defer a.runtime.mu.Unlock()
	a.runtime.lanLinks = links
	if a.runtime.lastSeen == nil {
		a.runtime.lastSeen = make(map[string]time.Time)
	}
	for _, link := range links {
		if link.Path == "direct" {
			a.runtime.lastSeen[link.Target] = time.Now()
		}
	}
}
