package main

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"lanvia/internal/protocol"
)

const pairingLifetime = 15 * time.Minute

type pairingCode struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func (s *server) pairingAddress(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, struct {
		Server string `json:"server"`
	}{Server: s.publicURL})
}

func (s *server) generatePairing(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		http.Error(w, "请从配置的 Lanvia 管理地址生成配对码。", http.StatusForbidden)
		return
	}
	var deviceID uint64
	if raw := r.PathValue("id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			http.NotFound(w, r)
			return
		}
		deviceID = id
	}
	code, err := s.store.issue(deviceID)
	if errors.Is(err, errMissingRecoveryDevice) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "暂时无法生成配对码，请稍后重试。", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, code)
}

func (s *server) enroll(w http.ResponseWriter, r *http.Request) {
	var input protocol.Enrollment
	if !decode(w, r, &input, 4096) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if !protocol.ValidPairingCode(input.Code) || !protocol.ValidSecret(input.Token) ||
		!protocol.ValidSecret(input.PublicKey) || input.PublicKey != strings.ToLower(input.PublicKey) ||
		input.PublicKey == strings.Repeat("0", 64) || !protocol.ValidDeviceName(input.Name) ||
		input.SSHPort < 1 || input.SSHPort > 65535 {
		http.Error(w, "配对信息无效", http.StatusBadRequest)
		return
	}
	device, err := s.store.enroll(input)
	switch {
	case errors.Is(err, errInvalidCode), errors.Is(err, errMissingRecoveryDevice):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, errConflictingIdentity), errors.Is(err, errDeviceLimit):
		http.Error(w, err.Error(), http.StatusConflict)
	case err != nil:
		http.Error(w, "暂时无法保存设备", http.StatusServiceUnavailable)
	default:
		writeJSON(w, protocol.Identity{IP: protocol.DeviceIP(device.ID)})
	}
}

func (s *server) revoke(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		http.Error(w, "请从 Lanvia 管理地址移除设备。", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	found, err := s.store.revoke(id)
	switch {
	case err != nil:
		http.Error(w, "暂时无法移除设备", http.StatusServiceUnavailable)
	case !found:
		http.NotFound(w, r)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *server) changeDevice(w http.ResponseWriter, r *http.Request) {
	if origin := r.Header.Get("Origin"); origin != "" && !s.sameOrigin(r) {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return
	}
	actor, admin := tokenHash(r), s.isAdmin(r)
	if actor == "" && !admin {
		http.Error(w, "请先完成设备配对或登录管理后台", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.NotFound(w, r)
		return
	}
	var change protocol.DeviceChange
	if !decode(w, r, &change, 4096) {
		return
	}
	remove := r.Method == http.MethodDelete
	change.Name = strings.TrimSpace(change.Name)
	if !protocol.ValidSecret(change.Revision) || (!remove && !protocol.ValidDeviceName(change.Name)) {
		http.Error(w, "设备名称或记录无效。名称最多 128 字节，且不能包含控制字符。", http.StatusBadRequest)
		return
	}
	switch err := s.store.changeDevice(id, actor, admin, remove, change); {
	case errors.Is(err, errUnauthorized):
		if remove {
			http.Error(w, "此操作需要管理员账号", http.StatusForbidden)
		} else {
			writeUnregistered(w)
		}
	case errors.Is(err, errDeviceChanged), errors.Is(err, errDeviceOnline):
		http.Error(w, err.Error(), http.StatusConflict)
	case err != nil:
		http.Error(w, "暂时无法保存设备修改", http.StatusServiceUnavailable)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
