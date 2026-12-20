package lan

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"lanvia/internal/protocol"
)

const discoveryVersion = "lanvia-lan-v1"

type Advertisement struct {
	Protocol  string `json:"protocol"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	CertPin   string `json:"certPin,omitempty"`
	CodeReady bool   `json:"codeReady"`
}

type Candidate struct {
	Advertisement
	Address  netip.Addr
	LastSeen time.Time
}

type Discovery struct {
	mu         sync.Mutex
	candidates map[string]Candidate
}

func NewDiscovery() *Discovery {
	return &Discovery{candidates: make(map[string]Candidate)}
}

func (d *Discovery) Candidates() []Candidate {
	d.mu.Lock()
	defer d.mu.Unlock()
	result := make([]Candidate, 0, len(d.candidates))
	now := time.Now()
	for id, candidate := range d.candidates {
		if now.Sub(candidate.LastSeen) > 12*time.Second {
			delete(d.candidates, id)
		} else {
			result = append(result, candidate)
		}
	}
	slices.SortFunc(result, func(a, b Candidate) int {
		if comparison := strings.Compare(a.Name, b.Name); comparison != 0 {
			return comparison
		}
		return strings.Compare(a.ID, b.ID)
	})
	return result
}

func (d *Discovery) Run(ctx context.Context, advertise func() Advertisement) error {
	socket, err := net.ListenUDP("udp4", &net.UDPAddr{Port: protocol.LocalPairPort})
	if err != nil {
		return err
	}
	defer socket.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
	defer stop()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for ctx.Err() == nil {
			ad := advertise()
			ad.Protocol = discoveryVersion
			if ad.ID != "" {
				packet, _ := json.Marshal(ad)
				for _, prefix := range localPrefixes() {
					addr := prefix.Masked().Addr().As4()
					for bit := prefix.Bits(); bit < 32; bit++ {
						addr[bit/8] |= 1 << (7 - bit%8)
					}
					_, _ = socket.WriteToUDPAddrPort(packet, netip.AddrPortFrom(netip.AddrFrom4(addr), protocol.LocalPairPort))
				}
			}
			select {
			case <-ctx.Done():
			case <-ticker.C:
			}
		}
	}()
	var packet [1024]byte
	var prefixes []netip.Prefix
	var refreshAt time.Time
	for {
		n, source, err := socket.ReadFromUDPAddrPort(packet[:])
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		var ad Advertisement
		if n == len(packet) || json.Unmarshal(packet[:n], &ad) != nil || ad.Protocol != discoveryVersion ||
			!protocol.ValidSecret(ad.ID) || !protocol.ValidDeviceName(ad.Name) ||
			len(ad.Version) > 32 {
			continue
		}
		now := time.Now()
		if !now.Before(refreshAt) {
			prefixes = localPrefixes()
			refreshAt = now.Add(time.Second)
		}
		if !onLink(prefixes, source.Addr()) {
			continue
		}
		d.mu.Lock()
		for id, record := range d.candidates {
			if now.Sub(record.LastSeen) > 12*time.Second {
				delete(d.candidates, id)
			}
		}
		if _, exists := d.candidates[ad.ID]; exists || len(d.candidates) < 256 {
			d.candidates[ad.ID] = Candidate{Advertisement: ad, Address: source.Addr(), LastSeen: now}
		}
		d.mu.Unlock()
	}
}

func localPrefixes() []netip.Prefix {
	interfaces, _ := net.Interfaces()
	var prefixes []netip.Prefix
	for _, iface := range interfaces {
		const required = net.FlagUp | net.FlagBroadcast
		if iface.Flags&required != required || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, raw := range addrs {
			prefix, err := netip.ParsePrefix(raw.String())
			if err == nil && prefix.Bits() < 31 && protocol.ValidLANEndpoint(netip.AddrPortFrom(prefix.Addr(), 1)) {
				prefixes = append(prefixes, prefix)
			}
		}
	}
	return prefixes
}

func OnLink(address netip.Addr) bool {
	return LocalCheck()(address)
}

func LocalCheck() func(netip.Addr) bool {
	prefixes := localPrefixes()
	return func(address netip.Addr) bool {
		return onLink(prefixes, address)
	}
}

func onLink(prefixes []netip.Prefix, address netip.Addr) bool {
	if !protocol.ValidLANEndpoint(netip.AddrPortFrom(address, 1)) {
		return false
	}
	for _, prefix := range prefixes {
		if prefix.Contains(address) && address != prefix.Addr() {
			return true
		}
	}
	return false
}
