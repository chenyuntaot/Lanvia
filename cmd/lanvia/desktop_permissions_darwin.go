//go:build desktop

package main

import (
	"context"
	"os/exec"

	"lanvia/internal/tunnel"
)

func desktopContext(ctx context.Context) context.Context { return tunnel.WithDesktopAuthorization(ctx) }
func daemonAllowed() bool                                { return true }
func signalOpenDesktopWindow() bool                      { return false }
func watchDesktopWindow(context.Context, func())         {}

func desktopPermission(ctx context.Context) (string, string) {
	return tunnel.DesktopAuthorizationStatus(ctx)
}

func (s *DesktopService) authorize(context.Context) (string, error) {
	tunnel.RequestDesktopAuthorization(s.life)
	select {
	case s.core.changed <- struct{}{}:
	default:
	}
	return "", nil
}

func openDesktopNetworkSettings() error {
	const privacy = "x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension"
	if err := exec.Command("/usr/bin/open", privacy+"?Privacy_LocalNetwork").Run(); err == nil {
		return nil
	}
	return exec.Command("/usr/bin/open", privacy).Run()
}
