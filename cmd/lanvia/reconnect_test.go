package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"lanvia/internal/client"
	"lanvia/internal/protocol"
)

func testIdentity(t *testing.T, server string) (app, client.Config) {
	t.Helper()
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token, err := protocol.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	config := client.Config{
		Server: server, Token: token, PrivateKey: hex.EncodeToString(key.Bytes()),
		IP: protocol.DeviceIP(1), SSHPort: 22, Connected: true,
	}
	a := app{configPath: filepath.Join(t.TempDir(), "standalone.json"), runtime: &agentStatus{}}
	if err := client.SaveConfig(a.configPath, config); err != nil {
		t.Fatal(err)
	}
	return a, config
}

func useTestAPI(t *testing.T, api *httptest.Server) {
	t.Helper()
	previous := apiClient
	apiClient = api.Client()
	t.Cleanup(func() { apiClient = previous })
}

func TestPairAgainKeepsExistingDeviceIdentity(t *testing.T) {
	var seen protocol.Enrollment
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != protocol.API+"enroll" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Errorf("decode enrollment: %v", err)
		}
		ip := protocol.DeviceIP(1)
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected enrollment authorization header")
		}
		_ = json.NewEncoder(w).Encode(protocol.Identity{IP: ip})
	}))
	defer api.Close()
	useTestAPI(t, api)
	a, before := testIdentity(t, api.URL)
	code, err := protocol.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.join(context.Background(), api.URL, code, 2222); err != nil {
		t.Fatal(err)
	}
	after, err := a.config()
	if err != nil {
		t.Fatal(err)
	}
	if seen.Token != before.Token || after.Token != before.Token || after.PrivateKey != before.PrivateKey ||
		after.IP != before.IP || after.SSHPort != 2222 {
		t.Fatal("pairing again replaced the saved identity")
	}
}

func TestJoinWithoutRuntimeStateDoesNotPanic(t *testing.T) {
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(protocol.Identity{IP: protocol.DeviceIP(2)})
	}))
	defer api.Close()
	useTestAPI(t, api)

	a := app{configPath: filepath.Join(t.TempDir(), "standalone.json")}
	code, err := protocol.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.join(context.Background(), api.URL, code, 22); err != nil {
		t.Fatal(err)
	}
}

func TestAgentRetriesAfterUnauthenticatedNetworkResponse(t *testing.T) {
	var requests atomic.Int32
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			http.Error(w, "Network sign-in required", http.StatusUnauthorized)
			return
		}
		http.Error(w, "Test connection unavailable", http.StatusServiceUnavailable)
	}))
	defer api.Close()
	useTestAPI(t, api)
	a, before := testIdentity(t, api.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	a.agent(ctx)
	if requests.Load() < 2 {
		t.Fatalf("agent stopped retrying after a temporary authorization response, requests: %d", requests.Load())
	}
	after, err := a.config()
	if err != nil || after != before {
		t.Fatal("network response changed the saved identity")
	}
}
