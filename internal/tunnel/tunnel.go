package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"lanvia/internal/client"
	"lanvia/internal/protocol"

	"github.com/coder/websocket"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
)

const mtu = 1280

type Tunnel struct {
	dev   *device.Device
	bind  *packetBind
	peers map[string]netip.Addr
}

func Open(ctx context.Context, config client.Config) (*Tunnel, error) {
	if !protocol.ValidTunnelIP(config.IP) || !protocol.ValidSecret(config.PrivateKey) {
		return nil, errors.New("invalid tunnel configuration")
	}
	adapter, err := openAdapter(ctx, config.IP)
	if err != nil {
		return nil, err
	}
	var port uint16
	if protocol.LocalNetwork.Contains(config.IP) {
		port = protocol.LocalTunnelPort
	}
	return openWithAdapter(config, adapter, port)
}

func openWithAdapter(config client.Config, adapter tun.Device, port uint16) (*Tunnel, error) {
	bind := newPacketBind(config.IP)
	logger := &device.Logger{
		Verbosef: func(string, ...any) {},
		Errorf:   func(format string, args ...any) { log.Printf("WireGuard: "+format, args...) },
	}
	dev := device.NewDevice(adapter, bind, logger)
	if err := dev.IpcSet("private_key=" + config.PrivateKey + "\n"); err != nil {
		dev.Close()
		return nil, err
	}
	if port != 0 {
		if err := dev.IpcSet(fmt.Sprintf("listen_port=%d\n", port)); err != nil {
			dev.Close()
			return nil, err
		}
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return nil, err
	}
	return &Tunnel{dev: dev, bind: bind, peers: make(map[string]netip.Addr)}, nil
}

func (t *Tunnel) Close() { t.dev.Close() }

func (t *Tunnel) Update(state protocol.NetworkState) error {
	next := make(map[string]netip.Addr, len(state.Peers))
	ips := make(map[netip.Addr]bool, len(state.Peers))
	if len(state.Peers) >= protocol.MaxDevices {
		return errors.New("invalid peer count")
	}
	for _, peer := range state.Peers {
		if !protocol.ValidSecret(peer.PublicKey) || peer.PublicKey != strings.ToLower(peer.PublicKey) ||
			!protocol.ValidSecret(peer.ProbeKey) || !protocol.ValidTunnelIP(peer.IP) || peer.IP == t.bind.ip || !protocol.TunnelNetwork(t.bind.ip).Contains(peer.IP) ||
			ips[peer.IP] || next[peer.PublicKey].IsValid() || len(peer.Endpoints) > 9 {
			return errors.New("invalid peer configuration")
		}
		for _, addr := range peer.Endpoints {
			if !t.bind.validEndpoint(addr) {
				return errors.New("invalid peer endpoint")
			}
		}
		next[peer.PublicKey] = peer.IP
		ips[peer.IP] = true
	}
	var changes strings.Builder
	for key := range t.peers {
		if _, exists := next[key]; !exists {
			fmt.Fprintf(&changes, "public_key=%s\nremove=true\n", key)
		}
	}
	for key, ip := range next {
		if t.peers[key] != ip {
			fmt.Fprintf(&changes, "public_key=%s\nreplace_allowed_ips=true\nallowed_ip=%s/32\nendpoint=%s\n", key, ip, ip)
		}
	}
	t.bind.update(state.Peers)
	if changes.Len() > 0 {
		if err := t.dev.IpcSet(changes.String()); err != nil {
			return err
		}
	}
	t.peers = next
	return nil
}

func (t *Tunnel) Poll(state protocol.NetworkState, addr netip.AddrPort) {
	for _, public := range t.bind.poll(state.Cookie, addr) {
		var key device.NoisePublicKey
		if err := key.FromHex(public); err == nil {
			if peer := t.dev.LookupPeer(key); peer != nil {
				// The reachable peer may have restarted and lost its previous session.
				peer.ExpireCurrentKeypairs()
			}
		}
	}
}

func (t *Tunnel) Report(port int) protocol.Report {
	return protocol.Report{SSHPort: port, LAN: t.bind.candidates(), Links: t.bind.links()}
}

func (t *Tunnel) Relay(ctx context.Context, config client.Config) {
	header := make(http.Header)
	header.Set("Authorization", "Bearer "+config.Token)
	for ctx.Err() == nil {
		t.relayOnce(ctx, config.Server, header)
		t.bind.relayDown()
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (t *Tunnel) relayOnce(ctx context.Context, server string, header http.Header) {
	dial, cancel := context.WithTimeout(ctx, 7*time.Second)
	socket, response, err := websocket.Dial(dial, server+protocol.API+"relay", &websocket.DialOptions{
		HTTPHeader: header,
		HTTPClient: &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	})
	cancel()
	if err != nil {
		if response != nil && response.Body != nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
			_ = response.Body.Close()
		}
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(protocol.MaxFrame)
	life, done := context.WithCancel(ctx)
	defer done()
	go func() {
		defer done()
		_ = t.bind.forwardRelay(life, func(ctx context.Context, packet []byte) error {
			return socket.Write(ctx, websocket.MessageBinary, packet)
		})
	}()
	for {
		kind, packet, err := socket.Read(life)
		if err != nil {
			return
		}
		if kind == websocket.MessageBinary {
			t.bind.consume(packet, netip.AddrPort{}, nil)
		}
	}
}
