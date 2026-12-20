package main

import (
	"encoding/base64"
	"encoding/hex"
	"net/netip"
	"testing"

	"lanvia/internal/client"
	"lanvia/internal/lan"
)

func TestLocalPairKeepsServerIdentityAndIsRetryable(t *testing.T) {
	host, server := testIdentity(t, "https://lanvia.example.test")
	host.local = &localRuntime{discovery: lan.NewDiscovery()}
	code, err := host.generateLocalCode()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(code[len("LV1-"):])
	if err != nil {
		t.Fatal(err)
	}
	secret := hex.EncodeToString(raw[:32])

	peer, _ := testIdentity(t, "https://lanvia.example.test")
	peer.local = &localRuntime{discovery: lan.NewDiscovery()}
	peerConfig, err := peer.localIdentity()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := peer.localIdentityInfo(peerConfig)
	if err != nil {
		t.Fatal(err)
	}
	source := netip.MustParseAddr("192.168.1.42")
	if _, err := host.acceptLocalPair(lan.PairRequest{Secret: "incorrect", Identity: identity}, source); err == nil {
		t.Fatal("accepted invalid pairing code")
	}
	request := lan.PairRequest{Secret: secret, Identity: identity}
	first, err := host.acceptLocalPair(request, source)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := host.acceptLocalPair(request, source)
	if err != nil || retry.ProbeKey != first.ProbeKey {
		t.Fatalf("retry did not preserve credentials: %v", err)
	}
	other, _ := testIdentity(t, "https://lanvia.example.test")
	other.local = &localRuntime{discovery: lan.NewDiscovery()}
	otherConfig, err := other.localIdentity()
	if err != nil {
		t.Fatal(err)
	}
	otherIdentity, err := other.localIdentityInfo(otherConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := host.acceptLocalPair(lan.PairRequest{Secret: secret, Identity: otherIdentity}, source); err == nil {
		t.Fatal("a second device reused the consumed pairing code")
	}
	restored, err := client.LoadLocal(host.configPath + ".lan")
	if err != nil || !restored.Active || !restored.Connected || len(restored.Peers) != 1 ||
		restored.Peers[0].IP != peerConfig.IP || restored.Pairing.Code != "" {
		t.Fatalf("local pairing did not persist: %v", err)
	}
	if err := host.setLANConnection(false, false); err != nil {
		t.Fatal(err)
	}
	if err := host.setLANConnection(true, true); err != nil {
		t.Fatal(err)
	}
	if after, err := host.config(); err != nil || after != server {
		t.Fatalf("server identity changed: %v", err)
	}
}
