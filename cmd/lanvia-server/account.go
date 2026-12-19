package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)
var errWrongPassword = errors.New("当前密码不正确。")

type accountRecord struct {
	Username string `json:"username"`
	Hash     string `json:"hash"`
}

type accountInput struct {
	Username        string `json:"username"`
	Password        string `json:"password"`
	CurrentPassword string `json:"currentPassword"`
}

type accounts struct {
	mu       sync.RWMutex
	path     string
	fallback string
	record   accountRecord
	sessions map[string]time.Time
}

func openAccounts(path, fallback string) (*accounts, error) {
	a := &accounts{path: path, fallback: fallback, record: accountRecord{Username: adminUser}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &a.record); err != nil {
		return nil, err
	}
	if !usernamePattern.MatchString(a.record.Username) {
		return nil, errors.New("invalid admin username in saved account")
	}
	if _, err := bcrypt.Cost([]byte(a.record.Hash)); err != nil {
		return nil, err
	}
	return a, nil
}

func equalSecret(left, right string) bool {
	return subtle.ConstantTimeCompare([]byte(digest(left)), []byte(digest(right))) == 1
}

func (a *accounts) check(record accountRecord, user, password string) bool {
	if user != record.Username {
		return false
	}
	if record.Hash == "" {
		return equalSecret(password, a.fallback)
	}
	return len(password) <= 72 && bcrypt.CompareHashAndPassword([]byte(record.Hash), []byte(password)) == nil
}

func (a *accounts) current() accountRecord {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.record
}

func validateAccount(input accountInput) error {
	if !usernamePattern.MatchString(input.Username) {
		return errors.New("用户名需为 1 至 64 位字母、数字、点、下划线或短横线。")
	}
	if len(input.Password) == 0 || len(input.Password) > 72 || strings.ContainsFunc(input.Password, unicode.IsControl) {
		return errors.New("请输入有效的新密码，最多 72 字节。")
	}
	return nil
}

func (a *accounts) update(user string, input accountInput) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if user != "" && !a.check(a.record, user, input.CurrentPassword) {
		return errWrongPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	record := accountRecord{Username: input.Username, Hash: string(hash)}
	temp, err := os.CreateTemp(filepath.Dir(a.path), ".admin-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	writeErr := json.NewEncoder(temp).Encode(record)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	if err := os.Rename(temp.Name(), a.path); err != nil {
		return err
	}
	a.record = record
	clear(a.sessions)
	return nil
}

func (s *server) adminAccount(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Username string `json:"username"`
	}{Username: s.accounts.current().Username})
}

func (s *server) changeAdminAccount(w http.ResponseWriter, r *http.Request) {
	user := s.adminUsername(r)
	if user == "" {
		http.Error(w, "请重新登录管理后台。", http.StatusUnauthorized)
		return
	}
	if !s.sameOrigin(r) {
		http.Error(w, "请从配置的 Lanvia 管理地址修改账号。", http.StatusForbidden)
		return
	}
	var input accountInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
		http.Error(w, "无法读取账号设置。", http.StatusBadRequest)
		return
	}
	if input.Password == "" {
		input.Password = input.CurrentPassword
	}
	if err := validateAccount(input); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.accounts.update(user, input); errors.Is(err, errWrongPassword) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	} else if err != nil {
		http.Error(w, "暂时无法保存账号设置。", http.StatusServiceUnavailable)
		return
	}
	setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func provisionAdmin(a *accounts, input io.Reader) error {
	var record accountInput
	if err := json.NewDecoder(io.LimitReader(input, 4096)).Decode(&record); err != nil {
		return err
	}
	if err := validateAccount(record); err != nil {
		return err
	}
	return a.update("", record)
}
