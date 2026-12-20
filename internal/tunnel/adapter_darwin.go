package tunnel

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"lanvia/internal/protocol"

	"golang.org/x/sys/unix"
	"golang.zx2c4.com/wireguard/tun"
)

const authorizationScript = `on run argv
	set helper to quoted form of item 1 of argv
	set socketPath to quoted form of item 2 of argv
	set tunnelIP to quoted form of item 3 of argv
	set userID to quoted form of item 4 of argv
	set helperCommand to helper & " tunnel-helper " & socketPath & " " & tunnelIP & " " & userID
	do shell script "exec " & helperCommand with administrator privileges
end run`

var errAdapterConfiguration = errors.New("无法配置 Lanvia 网卡，请断开后重试")
var errDesktopAuthorizationRequired = errors.New("请在 Lanvia 的网络权限引导中继续授权")

func openAdapter(ctx context.Context, local netip.Addr) (tun.Device, error) {
	if os.Geteuid() == 0 {
		return configureUTUN(ctx, local)
	}
	if auth, ok := ctx.Value(desktopAuthorizationKey{}).(*desktopAuthorization); ok {
		return auth.open(ctx, local)
	}
	conn, err := requestAuthorization(ctx, local.String())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return adapterFromConn(conn)
}

type desktopAuthorizationKey struct{}

type desktopAuthorization struct {
	mu    sync.Mutex
	ready chan struct{}
	conn  *net.UnixConn
	err   error
}

func WithDesktopAuthorization(ctx context.Context) context.Context {
	if os.Geteuid() == 0 {
		return ctx
	}
	return context.WithValue(ctx, desktopAuthorizationKey{}, &desktopAuthorization{})
}

func RequestDesktopAuthorization(ctx context.Context) {
	auth, ok := ctx.Value(desktopAuthorizationKey{}).(*desktopAuthorization)
	if !ok {
		return
	}
	auth.mu.Lock()
	defer auth.mu.Unlock()
	if auth.ready != nil && auth.err == nil {
		return
	}
	auth.ready = make(chan struct{})
	auth.err = nil
	go func() {
		conn, err := requestAuthorization(ctx, "desktop")
		auth.mu.Lock()
		auth.conn, auth.err = conn, err
		close(auth.ready)
		auth.mu.Unlock()
		if conn != nil {
			<-ctx.Done()
			conn.Close()
		}
	}()
}

func DesktopAuthorizationStatus(ctx context.Context) (string, string) {
	auth, ok := ctx.Value(desktopAuthorizationKey{}).(*desktopAuthorization)
	if !ok {
		return "", ""
	}
	auth.mu.Lock()
	defer auth.mu.Unlock()
	switch {
	case auth.ready == nil:
		return "required", ""
	case auth.err != nil:
		return "required", auth.err.Error()
	case auth.conn == nil:
		return "requesting", "等待 macOS 授予网络配置权限"
	default:
		return "", ""
	}
}

func (auth *desktopAuthorization) open(ctx context.Context, local netip.Addr) (tun.Device, error) {
	auth.mu.Lock()
	ready := auth.ready
	auth.mu.Unlock()
	if ready == nil {
		return nil, errDesktopAuthorizationRequired
	}
	select {
	case <-ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	auth.mu.Lock()
	conn, err := auth.conn, auth.err
	auth.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, errors.New("请完成 macOS 网络配置授权")
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprintln(conn, local); err != nil {
		auth.mu.Lock()
		auth.conn, auth.err = nil, errors.New("macOS 网络配置授权已断开，请重新授权")
		auth.mu.Unlock()
		conn.Close()
		return nil, err
	}
	adapter, err := adapterFromConn(conn)
	if err != nil && !errors.Is(err, errAdapterConfiguration) {
		auth.mu.Lock()
		auth.conn, auth.err = nil, errors.New("macOS 网络配置授权已断开，请重新授权")
		auth.mu.Unlock()
		conn.Close()
	}
	return adapter, err
}

func adapterFromConn(conn *net.UnixConn) (tun.Device, error) {
	file, err := receiveUTUN(conn)
	if err != nil {
		return nil, err
	}
	adapter, err := tun.CreateTUNFromFile(file, 0)
	if err != nil {
		file.Close()
	}
	return adapter, err
}

func requestAuthorization(ctx context.Context, instruction string) (*net.UnixConn, error) {
	dir, err := os.MkdirTemp("/tmp", "lanvia-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "tun")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	defer listener.Close()

	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	auth, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	// Keep the elevated command attached so startup errors reach the guide.
	// Once connected, the socket controls the helper's lifetime.
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", authorizationScript, executable, path, instruction, strconv.Itoa(os.Getuid()))
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	finished := make(chan error, 1)
	go func() { finished <- cmd.Wait() }()
	for auth.Err() == nil {
		_ = listener.SetDeadline(time.Now().Add(200 * time.Millisecond))
		conn, err := listener.AcceptUnix()
		if err == nil {
			uid, err := peerUID(conn)
			if err == nil && uid == 0 {
				return conn, nil
			}
			conn.Close()
		}
		select {
		case err := <-finished:
			if err == nil {
				return nil, errors.New("Lanvia 网络助手未能连接，请重新打开应用后再试")
			}
			detail := strings.TrimSpace(output.String())
			if strings.HasSuffix(detail, "(-128)") {
				return nil, errors.New("已取消 macOS 授权。准备好后可以重试。")
			}
			if detail == "" {
				detail = err.Error()
			}
			return nil, fmt.Errorf("无法启动 Lanvia 网络助手：%s", detail)
		default:
		}
	}
	_ = cmd.Process.Kill()
	if errors.Is(auth.Err(), context.DeadlineExceeded) {
		return nil, errors.New("等待 macOS 授权或网络助手连接超时，请重试")
	}
	return nil, auth.Err()
}

func peerUID(conn *net.UnixConn) (uint32, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var credential *unix.Xucred
	var lookupErr error
	if err := raw.Control(func(fd uintptr) {
		credential, lookupErr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	}); err != nil {
		return 0, err
	}
	if lookupErr != nil {
		return 0, lookupErr
	}
	return credential.Uid, nil
}

func receiveUTUN(conn *net.UnixConn) (*os.File, error) {
	uid, err := peerUID(conn)
	if err != nil || uid != 0 {
		return nil, errors.New("Lanvia network helper must run as root")
	}
	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	var payload [1]byte
	control := make([]byte, unix.CmsgSpace(4))
	n, oob, flags, _, err := conn.ReadMsgUnix(payload[:], control)
	if err != nil {
		return nil, err
	}
	if n == 1 && payload[0] == 0 && oob == 0 {
		return nil, errAdapterConfiguration
	}
	messages, err := unix.ParseSocketControlMessage(control[:oob])
	if err != nil || len(messages) != 1 {
		return nil, errors.New("invalid tunnel descriptor")
	}
	fds, err := unix.ParseUnixRights(&messages[0])
	if err != nil {
		return nil, err
	}
	if len(fds) != 1 || n != 1 || flags&unix.MSG_CTRUNC != 0 {
		for _, fd := range fds {
			_ = unix.Close(fd)
		}
		return nil, errors.New("invalid tunnel descriptor")
	}
	unix.CloseOnExec(fds[0])
	if err := unix.SetNonblock(fds[0], true); err != nil {
		unix.Close(fds[0])
		return nil, err
	}
	return os.NewFile(uintptr(fds[0]), "Lanvia utun"), nil
}

func RunHelper(ctx context.Context, args []string) error {
	if len(args) != 3 || os.Geteuid() != 0 {
		return errors.New("invalid network helper invocation")
	}
	uid, err := strconv.ParseUint(args[2], 10, 32)
	if err != nil || uid == 0 {
		return errors.New("invalid desktop UID")
	}
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", args[0])
	if err != nil {
		return err
	}
	defer conn.Close()
	socket := conn.(*net.UnixConn)
	actual, err := peerUID(socket)
	if err != nil || actual != uint32(uid) {
		return errors.New("invalid desktop peer")
	}
	if args[1] == "desktop" {
		requests := bufio.NewReaderSize(socket, 64)
		for {
			line, err := requests.ReadSlice('\n')
			if err != nil {
				return nil
			}
			if err := sendUTUN(ctx, socket, strings.TrimSpace(string(line))); err != nil {
				// Return one byte so the client can distinguish a failed request from the helper exiting.
				_ = socket.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if _, writeErr := socket.Write([]byte{0}); writeErr != nil {
					return writeErr
				}
			}
		}
	}
	return sendUTUN(ctx, socket, args[1])
}

func sendUTUN(ctx context.Context, socket *net.UnixConn, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return err
	}
	adapter, err := configureUTUN(ctx, ip)
	if err != nil {
		return err
	}
	defer adapter.Close()
	raw, err := adapter.File().SyscallConn()
	if err != nil {
		return err
	}
	_ = socket.SetWriteDeadline(time.Now().Add(5 * time.Second))
	var sendErr error
	if err := raw.Control(func(fd uintptr) {
		_, _, sendErr = socket.WriteMsgUnix([]byte{1}, unix.UnixRights(int(fd)), nil)
	}); err != nil {
		return err
	}
	return sendErr
}

func configureUTUN(ctx context.Context, ip netip.Addr) (tun.Device, error) {
	if !protocol.ValidTunnelIP(ip) {
		return nil, errors.New("invalid Lanvia address")
	}
	_ = os.Unsetenv("WG_TUN_NAME_FILE")
	adapter, err := tun.CreateTUN("utun", mtu)
	if err != nil {
		return nil, err
	}
	name, err := adapter.Name()
	if err == nil {
		err = configure(ctx, "/sbin/ifconfig", name, "inet", ip.String(), ip.String(), "netmask", "255.255.255.255", "up")
	}
	if err == nil {
		err = configure(ctx, "/sbin/route", "-n", "add", "-net", protocol.TunnelNetwork(ip).String(), "-interface", name)
	}
	if err != nil {
		adapter.Close()
		return nil, err
	}
	return adapter, nil
}

func configure(ctx context.Context, command string, args ...string) error {
	out, err := exec.CommandContext(ctx, command, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("配置 Lanvia 网卡：%w %s", err, out)
	}
	return nil
}
