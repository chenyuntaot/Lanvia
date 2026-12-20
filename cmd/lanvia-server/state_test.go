package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lanvia/internal/protocol"
)

func TestPairingIsSingleUseAndIdentityPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	state, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	code, err := state.issue(0)
	if err != nil {
		t.Fatal(err)
	}
	inputs := make([]protocol.Enrollment, 2)
	for i := range inputs {
		token, err := protocol.NewSecret()
		if err != nil {
			t.Fatal(err)
		}
		publicKey, err := protocol.NewSecret()
		if err != nil {
			t.Fatal(err)
		}
		inputs[i] = protocol.Enrollment{
			Code: code.Code, Token: token, PublicKey: publicKey, Name: "fixture", SSHPort: 22,
		}
	}
	var wait sync.WaitGroup
	results := make([]error, len(inputs))
	for i, input := range inputs {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, results[i] = state.enroll(input)
		}()
	}
	wait.Wait()
	winner := -1
	for i, err := range results {
		if err == nil {
			if winner != -1 {
				t.Fatal("pairing code was consumed twice")
			}
			winner = i
		} else if !errors.Is(err, errInvalidCode) {
			t.Fatal(err)
		}
	}
	if winner == -1 {
		t.Fatal("pairing code was rejected by both requests")
	}
	restarted, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	device, err := restarted.enroll(inputs[winner])
	if err != nil || device.ID != 1 || device.PublicKey != inputs[winner].PublicKey {
		t.Fatalf("enrollment retry changed identity: %+v, %v", device, err)
	}
	found, err := restarted.revoke(device.ID)
	if !found || err != nil {
		t.Fatalf("revoke: %v, %v", found, err)
	}
	if _, err := restarted.sync(digest(inputs[winner].Token), protocol.Report{SSHPort: 22}); !errors.Is(err, errUnauthorized) {
		t.Fatalf("revoked device could sync: %v", err)
	}
}

func TestDeviceMetadataAndMutations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "devices.json")
	state, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	accounts, err := openAccounts(filepath.Join(dir, "admin.json"), "test-operator-password")
	if err != nil {
		t.Fatal(err)
	}
	s := &server{store: state, accounts: accounts, publicURL: "https://example.test"}
	handler := s.handler()
	enroll := func(marker string, replace uint64) (member, string) {
		t.Helper()
		code, err := state.issue(replace)
		if err != nil {
			t.Fatal(err)
		}
		token := strings.Repeat(marker, 64)
		device, err := state.enroll(protocol.Enrollment{
			Code: code.Code, Token: token, PublicKey: strings.Repeat("0"+marker, 32), Name: "设备", SSHPort: 22,
		})
		if err != nil {
			t.Fatal(err)
		}
		return device, token
	}
	first, token := enroll("a", 0)
	_, otherToken := enroll("b", 0)
	syncWith := func(agent string) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, protocol.API+"sync", strings.NewReader(`{"sshPort":22,"links":[]}`))
		request.Header.Set("User-Agent", agent)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("sync: %d %s", response.Code, response.Body)
		}
	}
	syncWith("Go-http-client/1.1")
	if entry := state.list()[0]; entry.Version != "" || entry.LastSeen == nil || !entry.Online {
		t.Fatalf("legacy client did not report presence: %+v", entry)
	}
	syncWith("Abilo/" + protocol.Version)
	syncWith("Abilo/" + protocol.Version)
	entry := state.list()[0]
	if entry.Version != protocol.Version || entry.LastSeen == nil {
		t.Fatalf("unexpected metadata: %+v", entry)
	}
	if err := state.checkpoint(); err != nil {
		t.Fatal(err)
	}
	restarted, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved := restarted.list()[0]; saved.Online || saved.Version != entry.Version || !saved.LastSeen.Equal(*entry.LastSeen) {
		t.Fatalf("metadata did not survive restart: %+v", saved)
	}
	change := func(method, actor, origin string, admin bool, expected int) {
		t.Helper()
		body, err := json.Marshal(protocol.DeviceChange{Revision: entry.Revision, Name: "办公室电脑"})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(method, fmt.Sprintf("%sdevice-records/%d", protocol.API, first.ID), bytes.NewReader(body))
		request.Header.Set("Origin", origin)
		if admin {
			request.SetBasicAuth(adminUser, "test-operator-password")
		} else if actor != "" {
			request.Header.Set("Authorization", "Bearer "+actor)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != expected {
			t.Errorf("%s: got %d, want %d (%s)", method, response.Code, expected, response.Body)
		}
	}
	change(http.MethodPatch, "", "", false, http.StatusUnauthorized)
	change(http.MethodPatch, strings.Repeat("c", 64), "", false, http.StatusUnauthorized)
	change(http.MethodPatch, otherToken, "", false, http.StatusNoContent)
	change(http.MethodPatch, "", "https://another.test", true, http.StatusForbidden)
	change(http.MethodPatch, token, "", false, http.StatusNoContent)
	change(http.MethodDelete, token, "", false, http.StatusForbidden)
	change(http.MethodDelete, "", s.publicURL, true, http.StatusConflict)
	renamed, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if device := renamed.list()[0]; device.Name != "办公室电脑" || device.ID != first.ID {
		t.Fatalf("rename did not persist on the same device: %+v", device)
	}
	current := state.devices[digest(token)]
	lastSeen := time.Now().Add(-time.Minute).UTC()
	current.LastSeen = &lastSeen
	state.devices[digest(token)] = current
	state.active[first.ID].seen = lastSeen
	change(http.MethodDelete, "", "", true, http.StatusNoContent)
	if _, err := state.sync(digest(token), protocol.Report{SSHPort: 22}); !errors.Is(err, errUnauthorized) {
		t.Fatalf("removed token still works: %v", err)
	}
	newDevice, _ := enroll("c", 0)
	if newDevice.ID != first.ID {
		t.Fatalf("expected the ID to be reused, got %d", newDevice.ID)
	}
	change(http.MethodDelete, "", "", true, http.StatusConflict)
}

func TestRecoveryPreservesExistingDeviceAndInvalidatesOldCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	state, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	enrollment := func(code string) protocol.Enrollment {
		t.Helper()
		token, err := protocol.NewSecret()
		if err != nil {
			t.Fatal(err)
		}
		key, err := protocol.NewSecret()
		if err != nil {
			t.Fatal(err)
		}
		return protocol.Enrollment{Code: code, Token: token, PublicKey: key, Name: "workstation", SSHPort: 22}
	}
	code, err := state.issue(0)
	if err != nil {
		t.Fatal(err)
	}
	old := enrollment(code.Code)
	device, err := state.enroll(old)
	if err != nil {
		t.Fatal(err)
	}
	code, err = state.issue(0)
	if err != nil {
		t.Fatal(err)
	}
	other, err := state.enroll(enrollment(code.Code))
	if err != nil || other.ID == device.ID {
		t.Fatalf("same display name should be allowed for a different device: %+v, %v", other, err)
	}
	code, err = state.issue(device.ID)
	if err != nil {
		t.Fatal(err)
	}
	replacement := enrollment(code.Code)
	recovered, err := state.enroll(replacement)
	if err != nil || recovered.ID != device.ID {
		t.Fatalf("recovery changed device ID: got %+v, error %v", recovered, err)
	}
	restarted, err := openStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.sync(digest(old.Token), protocol.Report{SSHPort: 22}); !errors.Is(err, errUnauthorized) {
		t.Fatalf("the old token remained valid: %v", err)
	}
	if _, err := restarted.sync(digest(replacement.Token), protocol.Report{SSHPort: 22}); err != nil {
		t.Fatalf("new credentials could not reconnect: %v", err)
	}
	if _, err := state.enroll(enrollment(code.Code)); !errors.Is(err, errInvalidCode) {
		t.Fatalf("recovery code was accepted twice: %v", err)
	}
	if devices := restarted.list(); len(devices) != 2 || devices[0].ID != device.ID || devices[1].ID != other.ID {
		t.Fatalf("unexpected device list: %+v", devices)
	}
}
