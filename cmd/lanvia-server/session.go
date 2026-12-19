package main

import (
	"encoding/json"
	"net/http"
	"time"

	"lanvia/internal/protocol"
)

const (
	sessionCookie = "__Host-lanvia"
	sessionTTL    = 12 * time.Hour
	maxSessions   = 32
)

func (a *accounts) session(r *http.Request) bool {
	hash := sessionHash(r)
	if hash == "" {
		return false
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return time.Now().Before(a.sessions[hash])
}

func sessionHash(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !protocol.ValidSecret(cookie.Value) {
		return ""
	}
	return digest(cookie.Value)
}

func setSessionCookie(w http.ResponseWriter, secret string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: secret, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		http.Error(w, "请从配置的 Lanvia 管理地址登录。", http.StatusForbidden)
		return
	}
	if s.loginLimit != nil && !s.loginLimit.Allow() {
		http.Error(w, "登录尝试过于频繁，请稍后再试。", http.StatusTooManyRequests)
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
		http.Error(w, "无法读取登录信息。", http.StatusBadRequest)
		return
	}
	a := s.accounts
	record := a.current()
	if !a.check(record, input.Username, input.Password) {
		http.Error(w, "用户名或密码不正确。", http.StatusUnauthorized)
		return
	}
	secret, err := protocol.NewSecret()
	if err != nil {
		http.Error(w, "暂时无法登录，请稍后再试。", http.StatusServiceUnavailable)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.record != record {
		http.Error(w, "账号已更新，请重新登录。", http.StatusUnauthorized)
		return
	}
	if a.sessions == nil {
		a.sessions = make(map[string]time.Time)
	}
	delete(a.sessions, sessionHash(r))
	now := time.Now()
	var oldest string
	for key, expiration := range a.sessions {
		if !now.Before(expiration) {
			delete(a.sessions, key)
		} else if oldest == "" || expiration.Before(a.sessions[oldest]) {
			oldest = key
		}
	}
	if len(a.sessions) >= maxSessions {
		delete(a.sessions, oldest)
	}
	a.sessions[digest(secret)] = now.Add(sessionTTL)
	setSessionCookie(w, secret, int(sessionTTL/time.Second))
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		http.Error(w, "请求来源无效。", http.StatusForbidden)
		return
	}
	s.accounts.mu.Lock()
	delete(s.accounts.sessions, sessionHash(r))
	s.accounts.mu.Unlock()
	setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}
