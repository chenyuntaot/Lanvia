//go:build desktop && (darwin || windows)

package main

import "context"

func (s *DesktopService) startAgent() func() {
	if !daemonAllowed() {
		return func() {}
	}
	ctx, cancel := context.WithCancel(s.life)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		s.core.agent(ctx)
	}()
	return func() {
		cancel()
		<-finished
	}
}

func (s *DesktopService) snapshot(ctx context.Context) desktopSnapshot {
	snapshot := s.core.desktopStatus(ctx)
	snapshot.Permission, snapshot.PermissionMessage = desktopPermission(s.life)
	return snapshot
}

func (s *DesktopService) apply(ctx context.Context, request desktopRequest) error {
	return s.core.desktopAction(ctx, request)
}
