//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"time"
)

func desktopContext(ctx context.Context) context.Context { return ctx }
func daemonAllowed() bool                                { return true }
func signalOpenDesktopWindow() bool                      { return false }
func watchDesktopWindow(context.Context, func())         {}
func (s *DesktopService) startAgent() func()             { return func() {} }

func desktopAgentCall(ctx context.Context, input desktopRequest) (desktopSnapshot, error) {
	var dial net.Dialer
	conn, err := dial.DialContext(ctx, "unix", desktopSocket)
	if err != nil {
		return desktopSnapshot{}, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(48 * time.Second))
	if err := json.NewEncoder(conn).Encode(input); err != nil {
		return desktopSnapshot{}, err
	}
	var response desktopAgentResponse
	if err := json.NewDecoder(io.LimitReader(conn, 4<<20)).Decode(&response); err != nil {
		return desktopSnapshot{}, err
	}
	if response.Error != "" {
		return desktopSnapshot{}, errors.New(response.Error)
	}
	return response.Snapshot, nil
}

func (s *DesktopService) snapshot(ctx context.Context) desktopSnapshot {
	result, err := desktopAgentCall(ctx, desktopRequest{Action: "status"})
	if err == nil {
		return result
	}
	result = desktopSnapshot{
		Server: defaultServer, SSHPort: 22, StateLabel: "后台服务不可用",
		Service: "等待 Linux 后台服务", IPs: []string{}, Rows: []deviceRow{},
	}
	if errors.Is(err, os.ErrPermission) {
		result.Permission = "required"
		result.PermissionMessage = "当前登录用户需要 Lanvia 后台服务访问权限。"
	} else {
		result.Permission = "unavailable"
		result.PermissionMessage = "请确认桌面安装包已安装，且 lanvia-agent 服务正在运行。"
	}
	return result
}

func (s *DesktopService) apply(ctx context.Context, request desktopRequest) error {
	_, err := desktopAgentCall(ctx, request)
	return err
}

func (s *DesktopService) authorize(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	err := exec.CommandContext(ctx, "/usr/bin/pkexec", "/usr/bin/lanvia", "desktop-authorize").Run()
	if err != nil {
		return "", errors.New("未完成 Linux 授权。请确认桌面会话中的管理员授权弹窗，或按安装文档将当前用户加入 lanvia 组")
	}
	return "授权已保存。请注销当前桌面会话并重新登录，使组权限生效。", nil
}

func openDesktopNetworkSettings() error {
	return errors.New("请通过 Lanvia 的 Linux 网络权限引导完成授权")
}
