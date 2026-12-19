package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

const desktopSocket = "/run/lanvia/desktop.sock"

type desktopAgentResponse struct {
	Snapshot desktopSnapshot `json:"snapshot"`
	Error    string          `json:"error,omitempty"`
}

func (a app) platformCommand(ctx context.Context, args []string) (bool, error) {
	switch {
	case slices.Equal(args, []string{"agent", "--desktop"}):
		return true, a.serveDesktopAgent(ctx, desktopSocket)
	case slices.Equal(args, []string{"desktop-authorize"}):
		return true, authorizeDesktopUser(ctx)
	default:
		return false, nil
	}
}

func authorizeDesktopUser(ctx context.Context) error {
	uid, err := strconv.ParseUint(os.Getenv("PKEXEC_UID"), 10, 32)
	if os.Geteuid() != 0 || err != nil || uid == 0 {
		return errors.New("请从 Lanvia 的权限引导授权当前桌面用户")
	}
	current, err := user.LookupId(strconv.FormatUint(uid, 10))
	if err != nil {
		return err
	}
	output, err := exec.CommandContext(ctx, "/usr/sbin/usermod", "-a", "-G", "lanvia", "--", current.Username).CombinedOutput()
	if err != nil {
		return fmt.Errorf("无法授权 Lanvia 桌面用户：%w %s", err, output)
	}
	return nil
}

func (a app) serveDesktopAgent(life context.Context, path string) error {
	group, err := user.LookupGroup("lanvia")
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(group.Gid)
	if err != nil {
		return err
	}
	// Set permissions in a private directory before publishing the socket.
	private, err := os.MkdirTemp(filepath.Dir(path), ".socket-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(private)
	temp := filepath.Join(private, "agent.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: temp, Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chown(temp, -1, gid); err != nil {
		return err
	}
	if err := os.Chmod(temp, 0660); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	defer os.Remove(path)
	ctx, cancel := context.WithCancel(life)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		a.agent(ctx)
	}()
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()

	var clients sync.WaitGroup
	defer func() {
		cancel()
		clients.Wait()
		<-finished
	}()
	var changes sync.Mutex
	slots := make(chan struct{}, 8)
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			clients.Go(func() {
				defer func() { <-slots }()
				defer conn.Close()
				stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
				defer stop()
				_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
				var input desktopRequest
				if err := json.NewDecoder(io.LimitReader(conn, 16384)).Decode(&input); err != nil {
					return
				}
				var response desktopAgentResponse
				if input.Action != "status" {
					changes.Lock()
					err := a.desktopAction(ctx, input)
					changes.Unlock()
					if err != nil {
						response.Error = err.Error()
					}
				}
				if response.Error == "" {
					response.Snapshot = a.desktopStatus(ctx)
				}
				_ = conn.SetWriteDeadline(time.Now().Add(4 * time.Second))
				_ = json.NewEncoder(conn).Encode(response)
			})
		default:
			conn.Close()
		}
	}
}
