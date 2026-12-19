package main

import (
	"context"
	"net/http"
	"net/netip"
	"time"

	"lanvia/internal/protocol"

	"github.com/coder/websocket"
)

type relaySession struct {
	cancel context.CancelFunc
	send   chan []byte
}

func (s *server) relay(w http.ResponseWriter, r *http.Request) {
	hash := tokenHash(r)
	s.store.mu.Lock()
	source, authorized := s.store.devices[hash]
	s.store.mu.Unlock()
	if !authorized || r.Header.Get("Origin") != "" {
		http.Error(w, "Device authentication required", http.StatusUnauthorized)
		return
	}
	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer socket.CloseNow()
	socket.SetReadLimit(protocol.MaxFrame)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	session := &relaySession{cancel: cancel, send: make(chan []byte, 64)}
	s.store.mu.Lock()
	if s.store.devices[hash].PublicKey != source.PublicKey {
		s.store.mu.Unlock()
		return
	}
	active, activeErr := s.store.presence(source.ID)
	if activeErr != nil {
		s.store.mu.Unlock()
		return
	}
	if active.relay != nil {
		// A resumed connection may arrive before the previous TCP session times out.
		active.relay.cancel()
	}
	active.relay = session
	s.store.mu.Unlock()
	defer func() {
		s.store.mu.Lock()
		if active.relay == session {
			active.relay = nil
		}
		s.store.mu.Unlock()
	}()

	go func() {
		defer cancel()
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case packet := <-session.send:
				write, done := context.WithTimeout(ctx, 3*time.Second)
				err := socket.Write(write, websocket.MessageBinary, packet)
				done()
				if err != nil {
					return
				}
			case <-tick.C:
				ping, done := context.WithTimeout(ctx, 5*time.Second)
				err := socket.Ping(ping)
				done()
				if err != nil {
					return
				}
			}
		}
	}()

	for {
		kind, packet, err := socket.Read(ctx)
		if err != nil {
			return
		}
		if kind != websocket.MessageBinary || len(packet) < 6 || !allowedFrame(packet[4]) {
			continue
		}
		targetID := uint64(packet[3]) - 1
		if protocol.DeviceIP(targetID) != netip.AddrFrom4([4]byte(packet[:4])) || targetID == source.ID {
			continue
		}
		s.store.mu.Lock()
		target := s.store.active[targetID]
		if s.store.active[source.ID] == active && active.relay == session && target != nil && target.relay != nil && (s.relayLimit == nil || s.relayLimit.AllowN(time.Now(), len(packet)+64)) {
			addr := protocol.DeviceIP(source.ID).As4()
			copy(packet[:4], addr[:])
			select {
			case target.relay.send <- packet:
			default:
			}
		}
		s.store.mu.Unlock()
	}
}

func allowedFrame(kind byte) bool {
	return kind == protocol.FrameWireGuard || kind == protocol.FrameProbe || kind == protocol.FrameReply
}
