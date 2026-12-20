package tunnel

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"lanvia/internal/protocol"

	"golang.zx2c4.com/wireguard/conn"
)

const (
	probeSize    = 5 + 16 + sha256.Size
	pathLifetime = 12 * time.Second
)

type endpoint struct{ ip netip.Addr }

func (e endpoint) ClearSrc()           {}
func (e endpoint) SrcToString() string { return e.ip.String() }
func (e endpoint) DstToString() string { return e.ip.String() }
func (e endpoint) DstToBytes() []byte  { return e.ip.AsSlice() }
func (e endpoint) SrcIP() netip.Addr   { return e.ip }
func (e endpoint) DstIP() netip.Addr   { return e.ip }

type probe struct {
	nonce [16]byte
	sent  time.Time
}

type path struct {
	addr netip.AddrPort
	at   time.Time
	rtt  int64
}

func (p path) live(now time.Time) bool { return !p.at.IsZero() && now.Sub(p.at) < pathLifetime }

type peerPath struct {
	protocol.Peer
	key         []byte
	directProbe probe
	relayProbe  probe
	direct      path
	lastDirect  netip.AddrPort
	reconnected bool
	relay       path
	incoming    map[netip.AddrPort]time.Time
}

type datagram struct {
	src     netip.Addr
	payload []byte
}

type liveBind struct {
	udp     *net.UDPConn
	done    chan struct{}
	receive chan datagram
}

type packetBind struct {
	ip    netip.Addr
	mu    sync.Mutex
	live  *liveBind
	peers map[netip.Addr]*peerPath
	relay chan []byte
}

func newPacketBind(ip netip.Addr) *packetBind {
	return &packetBind{ip: ip, peers: make(map[netip.Addr]*peerPath), relay: make(chan []byte, 128)}
}

func (b *packetBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.live != nil {
		return nil, 0, conn.ErrBindAlreadyOpen
	}
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{Port: int(port)})
	if err != nil {
		return nil, 0, err
	}
	live := &liveBind{udp: socket, done: make(chan struct{}), receive: make(chan datagram, 128)}
	b.live = live
	go b.readUDP(live)
	receive := func(packets [][]byte, sizes []int, endpoints []conn.Endpoint) (int, error) {
		select {
		case <-live.done:
			return 0, net.ErrClosed
		case incoming := <-live.receive:
			sizes[0] = copy(packets[0], incoming.payload)
			endpoints[0] = endpoint{ip: incoming.src}
			return 1, nil
		}
	}
	return []conn.ReceiveFunc{receive}, socket.LocalAddr().(*net.UDPAddr).AddrPort().Port(), nil
}

func (b *packetBind) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.live == nil {
		return nil
	}
	close(b.live.done)
	err := b.live.udp.Close()
	b.live = nil
	for _, peer := range b.peers {
		peer.direct = path{}
		peer.incoming = make(map[netip.AddrPort]time.Time)
	}
	return err
}

func (b *packetBind) SetMark(uint32) error { return nil }
func (b *packetBind) BatchSize() int       { return 1 }

func (b *packetBind) ParseEndpoint(value string) (conn.Endpoint, error) {
	ip, err := netip.ParseAddr(value)
	if err != nil || !protocol.ValidTunnelIP(ip) {
		return nil, errors.New("invalid Lanvia peer address")
	}
	return endpoint{ip: ip}, nil
}

func (b *packetBind) Send(packets [][]byte, target conn.Endpoint) error {
	e, ok := target.(endpoint)
	if !ok {
		return conn.ErrWrongEndpointType
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	peer := b.peers[e.ip]
	if b.live == nil || peer == nil {
		return net.ErrClosed
	}
	now := time.Now()
	for _, packet := range packets {
		remote := netip.AddrPort{}
		if peer.direct.live(now) {
			remote = peer.direct.addr
		}
		b.sendLocked(peer.IP, remote, protocol.FrameWireGuard, packet)
	}
	return nil
}

func (b *packetBind) sendLocked(ip netip.Addr, remote netip.AddrPort, kind byte, payload []byte) {
	frame := make([]byte, 5+len(payload))
	addr := ip.As4()
	if remote.IsValid() {
		addr = b.ip.As4()
	}
	copy(frame, addr[:])
	frame[4] = kind
	copy(frame[5:], payload)
	if remote.IsValid() {
		if b.live != nil {
			_, _ = b.live.udp.WriteToUDPAddrPort(frame, remote)
		}
		return
	}
	if protocol.LocalNetwork.Contains(b.ip) {
		return
	}
	select {
	case b.relay <- frame:
	default:
	}
}

func (b *packetBind) validEndpoint(addr netip.AddrPort) bool {
	if protocol.LocalNetwork.Contains(b.ip) {
		return protocol.ValidLANEndpoint(addr)
	}
	return protocol.ValidEndpoint(addr)
}

func (b *packetBind) readUDP(live *liveBind) {
	var packet [protocol.MaxFrame + 1]byte
	for {
		n, remote, err := live.udp.ReadFromUDPAddrPort(packet[:])
		if err != nil {
			return
		}
		if b.validEndpoint(remote) {
			b.consume(packet[:n], remote, live)
		}
	}
}

func probeMAC(key []byte, from, to netip.Addr, kind byte, nonce []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("Abilo discovery v1"))
	mac.Write(from.AsSlice())
	mac.Write(to.AsSlice())
	mac.Write([]byte{kind})
	mac.Write(nonce)
	return mac.Sum(nil)
}

func (b *packetBind) sendProbeLocked(peer *peerPath, remote netip.AddrPort, kind byte, nonce []byte) {
	payload := make([]byte, 0, probeSize-5)
	payload = append(payload, nonce...)
	payload = append(payload, probeMAC(peer.key, b.ip, peer.IP, kind, nonce)...)
	b.sendLocked(peer.IP, remote, kind, payload)
}

func (b *packetBind) consume(frame []byte, remote netip.AddrPort, receiver *liveBind) {
	if len(frame) < 6 || len(frame) > protocol.MaxFrame {
		return
	}
	ip := netip.AddrFrom4([4]byte(frame[:4]))
	kind := frame[4]
	b.mu.Lock()
	defer b.mu.Unlock()
	live, peer := b.live, b.peers[ip]
	if live == nil || peer == nil || receiver != nil && live != receiver {
		return
	}
	now := time.Now()
	if kind == protocol.FrameWireGuard {
		if remote.IsValid() && !peer.incoming[remote].After(now) {
			return
		}
		select {
		case live.receive <- datagram{src: ip, payload: bytes.Clone(frame[5:])}:
		default:
		}
		return
	}
	if len(frame) != probeSize || (kind != protocol.FrameProbe && kind != protocol.FrameReply) {
		return
	}
	nonce := frame[5:21]
	if !hmac.Equal(frame[21:], probeMAC(peer.key, ip, b.ip, kind, nonce)) {
		return
	}
	if kind == protocol.FrameProbe {
		// Replies never exceed the request size. Only known candidates or recently
		// verified addresses can receive direct replies.
		if remote.IsValid() && !slices.Contains(peer.Endpoints, remote) && !peer.incoming[remote].After(now) {
			return
		}
		b.sendProbeLocked(peer, remote, protocol.FrameReply, nonce)
		return
	}
	pending, measured := &peer.relayProbe, &peer.relay
	if remote.IsValid() {
		pending, measured = &peer.directProbe, &peer.direct
	}
	if now.Sub(pending.sent) >= pathLifetime || !bytes.Equal(nonce, pending.nonce[:]) {
		return
	}
	if remote.IsValid() && protocol.LocalNetwork.Contains(b.ip) {
		if peer.lastDirect.IsValid() && (peer.lastDirect != remote || !peer.direct.live(now)) {
			peer.reconnected = true
		}
		peer.lastDirect = remote
	}
	*measured = path{addr: remote, at: now, rtt: now.Sub(pending.sent).Round(time.Millisecond).Milliseconds()}
	pending.sent = time.Time{}
	if remote.IsValid() {
		peer.incoming[remote] = now.Add(2 * pathLifetime)
	}
}

func (b *packetBind) update(peers []protocol.Peer) {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := make(map[netip.Addr]*peerPath, len(peers))
	for _, config := range peers {
		old := b.peers[config.IP]
		if old != nil && old.PublicKey == config.PublicKey && old.ProbeKey == config.ProbeKey {
			old.Peer = config
			if protocol.LocalNetwork.Contains(b.ip) {
				if !slices.Contains(config.Endpoints, old.direct.addr) {
					old.direct = path{}
				}
				for addr := range old.incoming {
					if !slices.Contains(config.Endpoints, addr) {
						delete(old.incoming, addr)
					}
				}
			}
			next[config.IP] = old
			continue
		}
		key, _ := hex.DecodeString(config.ProbeKey)
		next[config.IP] = &peerPath{Peer: config, key: key, incoming: make(map[netip.AddrPort]time.Time)}
	}
	b.peers = next
}

func (b *packetBind) poll(cookie string, observation netip.AddrPort) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.live == nil {
		return nil
	}
	if observation.IsValid() && protocol.ValidSecret(cookie) {
		token, _ := hex.DecodeString(cookie)
		_, _ = b.live.udp.WriteToUDPAddrPort(token, observation)
	}
	var reconnected []string
	now := time.Now()
	for _, peer := range b.peers {
		if peer.reconnected {
			reconnected = append(reconnected, peer.PublicKey)
			peer.reconnected = false
		}
		for addr, expires := range peer.incoming {
			if !expires.After(now) {
				delete(peer.incoming, addr)
			}
		}
		if _, err := rand.Read(peer.directProbe.nonce[:]); err == nil {
			peer.directProbe.sent = now
			for _, addr := range peer.Endpoints {
				b.sendProbeLocked(peer, addr, protocol.FrameProbe, peer.directProbe.nonce[:])
			}
			if peer.direct.live(now) && !slices.Contains(peer.Endpoints, peer.direct.addr) {
				b.sendProbeLocked(peer, peer.direct.addr, protocol.FrameProbe, peer.directProbe.nonce[:])
			}
		}
		// Avoid relaying routine measurements when the direct path is healthy.
		if !protocol.LocalNetwork.Contains(b.ip) && !peer.direct.live(now) {
			if _, err := rand.Read(peer.relayProbe.nonce[:]); err == nil {
				peer.relayProbe.sent = now
				b.sendProbeLocked(peer, netip.AddrPort{}, protocol.FrameProbe, peer.relayProbe.nonce[:])
			}
		}
	}
	return reconnected
}

func (b *packetBind) links() []protocol.Link {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	links := make([]protocol.Link, 0, len(b.peers))
	for _, peer := range b.peers {
		link := protocol.Link{Target: peer.IP.String(), Path: "idle"}
		switch {
		case peer.direct.live(now):
			link.Path = "direct"
			rtt := peer.direct.rtt
			link.LatencyMS = &rtt
		case peer.relay.live(now):
			link.Path = "vps"
			rtt := peer.relay.rtt
			link.LatencyMS = &rtt
		}
		links = append(links, link)
	}
	slices.SortFunc(links, func(a, b protocol.Link) int {
		return netip.MustParseAddr(a.Target).Compare(netip.MustParseAddr(b.Target))
	})
	return links
}

func (b *packetBind) candidates() []netip.AddrPort {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.live == nil {
		return nil
	}
	port := b.live.udp.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	addrs, _ := net.InterfaceAddrs()
	var result []netip.AddrPort
	for _, raw := range addrs {
		prefix, err := netip.ParsePrefix(raw.String())
		if err != nil {
			continue
		}
		candidate := netip.AddrPortFrom(prefix.Addr(), port)
		if b.validEndpoint(candidate) && prefix.Addr().IsPrivate() && !slices.Contains(result, candidate) {
			result = append(result, candidate)
			if len(result) == 8 {
				break
			}
		}
	}
	return result
}

func (b *packetBind) relayDown() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, peer := range b.peers {
		peer.relay = path{}
	}
}

func (b *packetBind) forwardRelay(ctx context.Context, write func(context.Context, []byte) error) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case frame := <-b.relay:
			deadline, cancel := context.WithTimeout(ctx, 3*time.Second)
			err := write(deadline, frame)
			cancel()
			if err != nil {
				return err
			}
		}
	}
}
