package tunnel

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/netip"
	"testing"
	"time"

	"lanvia/internal/client"
	"lanvia/internal/protocol"

	"golang.zx2c4.com/wireguard/tun/tuntest"
)

func TestLocalTunnelTransfersTrafficAfterEndpointChanges(t *testing.T) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var underlay netip.Addr
	for _, address := range addresses {
		prefix, err := netip.ParsePrefix(address.String())
		if err == nil && protocol.ValidLANEndpoint(netip.AddrPortFrom(prefix.Addr(), 1)) {
			underlay = prefix.Addr()
			break
		}
	}
	if !underlay.IsValid() {
		t.Skip("needs a non-loopback IPv4 address on this host")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	probeKey, err := protocol.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	type node struct {
		config    client.Config
		publicKey string
		endpoint  netip.AddrPort
		tunnel    *Tunnel
		tun       *tuntest.ChannelTUN
	}
	identity := func(ip string) *node {
		key, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return &node{
			config:    client.Config{IP: netip.MustParseAddr(ip), PrivateKey: hex.EncodeToString(key.Bytes())},
			publicKey: hex.EncodeToString(key.PublicKey().Bytes()),
		}
	}
	start := func(n *node) {
		n.tun = tuntest.NewChannelTUN()
		n.tunnel, err = openWithAdapter(n.config, n.tun.TUN(), 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(n.tunnel.Close)
		n.tunnel.bind.mu.Lock()
		port := n.tunnel.bind.live.udp.LocalAddr().(*net.UDPAddr).AddrPort().Port()
		n.tunnel.bind.mu.Unlock()
		n.endpoint = netip.AddrPortFrom(underlay, port)
	}
	update := func(n, peer *node, endpoints ...netip.AddrPort) {
		state := protocol.NetworkState{Peers: []protocol.Peer{{
			IP: peer.config.IP, PublicKey: peer.publicKey, ProbeKey: probeKey, Endpoints: endpoints,
		}}}
		if err := n.tunnel.Update(state); err != nil {
			t.Fatal(err)
		}
	}
	live := func(n *node) bool {
		links := n.tunnel.Report(22).Links
		return len(links) == 1 && links[0].Path == "direct"
	}
	probe := func(a, b *node) {
		ticker := time.NewTicker(30 * time.Millisecond)
		defer ticker.Stop()
		for {
			ready := live(a) && live(b)
			a.tunnel.Poll(protocol.NetworkState{}, netip.AddrPort{})
			b.tunnel.Poll(protocol.NetworkState{}, netip.AddrPort{})
			if ready {
				return
			}
			select {
			case <-ticker.C:
			case <-ctx.Done():
				t.Fatal("the two tunnel peers could not establish a direct path")
			}
		}
	}
	transfer := func(a, b *node) {
		t.Helper()
		packet := tuntest.Ping(b.config.IP, a.config.IP)
		select {
		case a.tun.Outbound <- packet:
		case <-ctx.Done():
			t.Fatal("source tunnel did not take the packet")
		}
		select {
		case got := <-b.tun.Inbound:
			if !bytes.Equal(got, packet) {
				t.Fatal("destination tunnel did not deliver the original IP packet")
			}
		case <-ctx.Done():
			t.Fatal("destination tunnel did not receive the packet")
		}
	}
	a, b := identity("10.232.1.2"), identity("10.232.3.4")
	start(a)
	start(b)
	update(a, b, b.endpoint)
	update(b, a, a.endpoint)
	probe(a, b)
	transfer(a, b)
	transfer(b, a)

	update(a, b)
	if live(a) {
		t.Fatal("the removed endpoint still appears online")
	}

	// Restart the same peer with its saved identity and a different UDP endpoint.
	moved := &node{config: b.config, publicKey: b.publicKey}
	start(moved)
	b.tunnel.Close()
	update(a, moved, moved.endpoint)
	update(moved, a, a.endpoint)
	probe(a, moved)
	transfer(a, moved)
	transfer(moved, a)
	if len(a.tunnel.bind.relay) != 0 || len(moved.tunnel.bind.relay) != 0 {
		t.Fatal("LAN traffic was queued for the relay")
	}
}
