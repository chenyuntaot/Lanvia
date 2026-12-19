package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"lanvia/internal/protocol"
)

func TestBrowserPairingAndAccountRequireAdminAndSameOrigin(t *testing.T) {
	const publicURL = "https://example.test:80"
	const password = "operator-bootstrap-password"
	accounts, err := openAccounts(filepath.Join(t.TempDir(), "admin.json"), password)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{publicURL: publicURL, accounts: accounts}
	handler := s.handler()

	for _, route := range []string{"pairing", "account"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			request := httptest.NewRequest(method, protocol.API+route, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusUnauthorized {
				t.Errorf("unauthed %s %s: HTTP %d", method, route, response.Code)
			}
		}
		for _, origin := range []string{"", "https://other.example", "https://example.test"} {
			request := httptest.NewRequest(http.MethodPost, protocol.API+route, nil)
			request.SetBasicAuth(adminUser, password)
			request.Header.Set("Origin", origin)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusForbidden {
				t.Errorf("%s accepted wrong origin %q: HTTP %d", route, origin, response.Code)
			}
		}
	}
	request := httptest.NewRequest(http.MethodGet, protocol.API+"pairing", nil)
	request.SetBasicAuth(adminUser, password)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	var payload struct{ Server string }
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil ||
		response.Code != http.StatusOK || payload.Server != publicURL ||
		response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected pairing address response: %d %s", response.Code, response.Body)
	}
}

func TestAdminCredentialsChangeAndPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin.json")
	const oldPassword = "operator-bootstrap-password"
	const newUsername = "operator"
	const newPassword = "new-admin-password"
	accounts, err := openAccounts(path, oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{publicURL: "https://example.test:80", accounts: accounts}
	handler := s.handler()
	update := func(currentPassword string) *httptest.ResponseRecorder {
		body, err := json.Marshal(accountInput{Username: newUsername, Password: newPassword, CurrentPassword: currentPassword})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, protocol.API+"account", strings.NewReader(string(body)))
		request.SetBasicAuth(adminUser, oldPassword)
		request.Header.Set("Origin", s.publicURL)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}
	if response := update("wrong-password"); response.Code != http.StatusForbidden {
		t.Fatalf("wrong password accepted: %d", response.Code)
	}
	if response := update(oldPassword); response.Code != http.StatusNoContent {
		t.Fatalf("update failed: %d %s", response.Code, response.Body)
	}

	reopened, err := openAccounts(path, oldPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, instance := range []*server{s, {accounts: reopened}} {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.SetBasicAuth(adminUser, oldPassword)
		if instance.isAdmin(request) {
			t.Error("old credentials remain valid")
		}
		request.SetBasicAuth(newUsername, newPassword)
		if !instance.isAdmin(request) {
			t.Error("new credentials were rejected")
		}
	}
}

func TestDashboardLoginSessions(t *testing.T) {
	const origin = "https://example.test:80"
	const password = "operator-bootstrap-password"
	a, err := openAccounts(filepath.Join(t.TempDir(), "admin.json"), password)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{publicURL: origin, accounts: a}
	handler := s.handler()

	request := func(method, path, body, from string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if from != "" {
			r.Header.Set("Origin", from)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, r)
		if response.Header().Get("WWW-Authenticate") != "" {
			t.Fatalf("%s returned a browser authentication challenge", path)
		}
		return response
	}
	check := func(response *httptest.ResponseRecorder, status int) {
		t.Helper()
		if response.Code != status {
			t.Fatalf("got HTTP %d, want %d", response.Code, status)
		}
	}
	checkPage := func(response *httptest.ResponseRecorder, id string) {
		t.Helper()
		check(response, http.StatusOK)
		if !strings.Contains(response.Body.String(), id) {
			t.Fatalf("expected %s in response", id)
		}
	}
	login := func() *http.Cookie {
		t.Helper()
		response := request("POST", protocol.API+"login", `{"username":"admin","password":"`+password+`"}`, origin, nil)
		check(response, http.StatusNoContent)
		cookies := response.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != sessionCookie || !cookies[0].Secure ||
			!cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/" {
			t.Fatal("login did not set a secure session cookie")
		}
		return cookies[0]
	}

	checkPage(request("GET", "/", "", "", nil), `id="login-form"`)
	check(request("GET", "/guide.md", "", "", nil), http.StatusUnauthorized)
	check(request("POST", protocol.API+"login", "{}", "https://other.test", nil), http.StatusForbidden)
	check(request("POST", protocol.API+"login", `{"username":"admin","password":"wrong"}`, origin, nil), http.StatusUnauthorized)
	cookie := login()
	dashboard := request("GET", "/", "", "", cookie)
	checkPage(dashboard, `id="logout"`)
	checkPage(dashboard, `id="network-topology" data-server="`+origin+`"`)
	checkPage(request("GET", "/topology/map.js", "", "", nil), "export function mountTopology")
	checkPage(request("GET", "/topology/map.css", "", "", nil), ".topology-scroll")
	for _, path := range []string{"/", "/guide.md"} {
		r := httptest.NewRequest(http.MethodGet, "https://other.test"+path, nil)
		r.Header.Set("X-Forwarded-Host", "proxy.test")
		r.AddCookie(cookie)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, r)
		check(response, http.StatusOK)
		body := response.Body.String()
		if !strings.Contains(body, "sudo lanvia join '"+origin+"' -") ||
			strings.Contains(body, "lanvia.example.com") || strings.Contains(body, "proxy.test") {
			t.Fatalf("%s did not render the configured pairing command", path)
		}
	}
	check(request("POST", protocol.API+"account", "{}", "https://other.test", cookie), http.StatusUnauthorized)
	check(request("POST", protocol.API+"logout", "", origin, cookie), http.StatusNoContent)
	checkPage(request("GET", "/", "", "", cookie), `id="login-form"`)

	cookie = login()
	other := login()
	check(request("POST", protocol.API+"account", `{"username":"admin","password":"updated-password","currentPassword":"`+password+`"}`, origin, cookie), http.StatusNoContent)
	for _, old := range []*http.Cookie{cookie, other} {
		check(request("GET", protocol.API+"account", "", "", old), http.StatusUnauthorized)
	}
}
