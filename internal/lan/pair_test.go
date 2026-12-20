package lan

import (
	"context"
	"crypto/tls"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"lanvia/internal/protocol"
)

func TestPairUsesSixDigitCodeAndCertificatePin(t *testing.T) {
	newCertificate := func() tls.Certificate {
		t.Helper()
		seed, err := protocol.NewSecret()
		if err != nil {
			t.Fatal(err)
		}
		cert, err := Certificate(seed)
		if err != nil {
			t.Fatal(err)
		}
		return cert
	}
	cert := newCertificate()
	code, secret, err := NewCode(cert)
	if err != nil {
		t.Fatal(err)
	}
	wrongPin, err := CertificatePin(newCertificate())
	if err != nil {
		t.Fatal(err)
	}
	pin, err := CertificatePin(cert)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp4", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	var received atomic.Int32
	go func() {
		done <- serve(ctx, listener, netip.Addr.IsLoopback, func(request PairRequest, _ netip.Addr) (PairResponse, error) {
			received.Add(1)
			if request.Secret != secret || request.Identity.Name != "Laptop" {
				t.Error("wrong pairing payload")
			}
			return PairResponse{Identity: Identity{Name: "Workstation"}}, nil
		})
	}()
	endpoint := netip.MustParseAddrPort(listener.Addr().String())
	if _, err := pairAt(ctx, endpoint, code, wrongPin, Identity{Name: "Laptop"}); err == nil {
		t.Fatal("pairing with an unrelated certificate succeeded")
	}
	response, err := pairAt(ctx, endpoint, code, pin, Identity{Name: "Laptop"})
	if err != nil || response.Identity.Name != "Workstation" || received.Load() != 1 {
		t.Fatalf("pairing failed: response = %+v, err = %v, requests = %d", response, err, received.Load())
	}
}

func TestDiscoveryScopeExcludesOtherSubnetsAndOverlay(t *testing.T) {
	prefixes := []netip.Prefix{netip.MustParsePrefix("192.168.5.10/24"), netip.MustParsePrefix("10.232.1.2/16")}
	for address, want := range map[string]bool{
		"192.168.5.11": true, "192.168.5.10": false, "192.168.6.11": false, "10.232.2.3": false,
	} {
		if got := onLink(prefixes, netip.MustParseAddr(address)); got != want {
			t.Errorf("address %s: got %v, want %v", address, got, want)
		}
	}
}
