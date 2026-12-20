package main

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"lanvia/internal/client"
	"lanvia/internal/lan"
	"lanvia/internal/protocol"
	"lanvia/internal/tunnel"

	"golang.org/x/term"
)

var clientVersion = protocol.Version

type app struct {
	configPath string
	runtime    *agentStatus
	changed    chan struct{}
	local      *localRuntime
}

func (a app) config() (client.Config, error) {
	return client.LoadConfig(a.configPath)
}

func (a app) save(config client.Config) error {
	if err := client.SaveConfig(a.configPath, config); err != nil {
		return err
	}
	select {
	case a.changed <- struct{}{}:
	default:
	}
	return nil
}

func (a app) join(ctx context.Context, server, code string, port int) error {
	server, err := client.ServerURL(server)
	if err != nil {
		return err
	}
	if !client.ValidPort(port) {
		return errors.New("SSH 端口必须在 1 到 65535 之间")
	}
	code = strings.ToLower(strings.TrimSpace(code))
	config, err := a.config()
	if err != nil {
		return err
	}
	recovery := strings.HasPrefix(code, protocol.RecoveryPrefix)
	sameServer := config.Token != "" && !config.Pending && config.Server == server
	if code == "" && sameServer {
		config.SSHPort = port
		return a.connectServer(config)
	}
	if !protocol.ValidPairingCode(code) {
		return errors.New("请输入 Lanvia 管理后台生成的配对码")
	}
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		name = "Lanvia " + runtime.GOOS
	}
	for len(name) > 128 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}

	// Keep a working identity until the new enrollment succeeds. The staging
	// file makes retries idempotent even if the server's response was lost.
	staging := a.configPath + ".pairing"
	var recoveryHash string
	if recovery {
		staging = a.configPath + ".recovery"
		hash := sha256.Sum256([]byte(code))
		recoveryHash = hex.EncodeToString(hash[:])
	}
	pending := config
	if !sameServer || recovery {
		pending, err = prepareEnrollment(staging, server, port, recoveryHash)
		if err != nil {
			return err
		}
	}
	private, _ := hex.DecodeString(pending.PrivateKey)
	key, err := ecdh.X25519().NewPrivateKey(private)
	if err != nil {
		return err
	}
	input := protocol.Enrollment{
		Code: code, Token: pending.Token, Name: name, SSHPort: port,
		PublicKey: hex.EncodeToString(key.PublicKey().Bytes()),
	}
	var result protocol.Identity
	if err := request(ctx, pending, http.MethodPost, "enroll", input, &result); err != nil {
		return err
	}
	if !protocol.ValidIP(result.IP) {
		return errors.New("服务器返回的设备地址无效")
	}
	pending.IP = result.IP
	pending.Pending = false
	pending.RecoveryHash = ""
	pending.Connected = true
	pending.SSHPort = port
	if err := a.save(pending); err != nil {
		return err
	}
	if a.local != nil {
		if err := a.setLANConnection(false, false); err != nil {
			return err
		}
	}
	if !sameServer || recovery {
		_ = os.Remove(staging)
	}
	if a.runtime != nil {
		a.updateState("Starting", pending, nil)
	}
	return nil
}

func prepareEnrollment(path, server string, port int, recoveryHash string) (client.Config, error) {
	pending, err := client.LoadConfig(path)
	if err != nil {
		return client.Config{}, err
	}
	if pending.Pending && pending.Server == server && pending.RecoveryHash == recoveryHash {
		return pending, nil
	}
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return client.Config{}, err
	}
	token, err := protocol.NewSecret()
	if err != nil {
		return client.Config{}, err
	}
	pending = client.Config{
		Server: server, SSHPort: port, Token: token, Pending: true,
		PrivateKey: hex.EncodeToString(key.Bytes()), RecoveryHash: recoveryHash,
	}
	return pending, client.SaveConfig(path, pending)
}

func (a app) localStatus(config client.Config) (client.Status, error) {
	if !protocol.LocalNetwork.Contains(config.IP) && (config.Token == "" || config.Pending) {
		return client.Status{State: "Unpaired"}, nil
	}
	status := client.Status{State: "Stopped", IPs: []string{config.IP.String()}}
	a.runtime.mu.Lock()
	defer a.runtime.mu.Unlock()
	if sameIdentity(a.runtime.config, config) && config.Connected {
		status.State = a.runtime.state
		return status, a.runtime.err
	}
	if config.Connected {
		status.State = "Starting"
	}
	return status, nil
}

func (a app) setConnected(config client.Config, connect bool) error {
	if config.Token == "" || config.Pending {
		return errors.New("请先配对")
	}
	config.Connected = connect
	if err := a.save(config); err != nil {
		return err
	}
	if connect {
		a.updateState("Starting", config, nil)
	} else {
		a.updateState("Stopped", config, nil)
	}
	return nil
}

func (a app) connectServer(config client.Config) error {
	if err := a.setConnected(config, true); err != nil {
		return err
	}
	if a.local != nil {
		return a.setLANConnection(false, false)
	}
	return nil
}

func (a app) toggleConnection(connect bool) error {
	if a.local != nil {
		local, err := a.localConfig()
		if err != nil {
			return err
		}
		if local.Active {
			return a.setLANConnection(true, connect)
		}
	}
	config, err := a.config()
	if err != nil {
		return err
	}
	return a.setConnected(config, connect)
}

func (a app) setPort(port int) error {
	if !client.ValidPort(port) {
		return errors.New("SSH 端口必须在 1 到 65535 之间")
	}
	config, err := a.config()
	if err != nil {
		return err
	}
	config.SSHPort = port
	return a.save(config)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Lanvia:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "tunnel-helper" {
		life, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return tunnel.RunHelper(life, args[1:])
	}
	configPath, err := client.ConfigPath()
	if err != nil {
		return err
	}
	a := app{configPath: configPath, runtime: &agentStatus{}, changed: make(chan struct{}, 1), local: &localRuntime{discovery: lan.NewDiscovery()}}
	if (len(args) == 3 || len(args) == 4) && args[0] == "join" {
		return a.joinCommand(args)
	}
	life, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(life, 45*time.Second)
	defer cancel()

	switch {
	case len(args) == 0 && desktopBuild:
		return a.desktop(life)
	case len(args) == 1 && args[0] == "desktop":
		return a.desktop(life)
	case len(args) == 0 || len(args) == 1 && args[0] == "help":
		fmt.Println(usage)
		return nil
	case len(args) == 1 && args[0] == "agent":
		a.agent(life)
		return nil
	case len(args) == 1 && args[0] == "status":
		config, err := a.config()
		if err != nil {
			return err
		}
		local, err := a.localConfig()
		if err != nil {
			return err
		}
		if local.Active {
			fmt.Printf("LAN | %s | SSH %d\n", local.IP, config.SSHPort)
			for _, peer := range local.Peers {
				fmt.Printf("%s\t%s\tSSH %d\n", peer.Name, peer.IP, peer.SSHPort)
			}
			return nil
		}
		if config.Token == "" {
			fmt.Println("待配对")
			return nil
		}
		var view protocol.Dashboard
		if err := request(ctx, config, http.MethodGet, "view", nil, &view); err != nil {
			return err
		}
		fmt.Printf("%s | 本机 IP %s | SSH %d\n", config.Server, config.IP, config.SSHPort)
		fmt.Printf("Lanvia %s | 服务 %s | VPS 中继 %s | 已运行 %s\n", view.Service.Version,
			healthLabel(view.Service.Control), healthLabel(view.Service.Relay), time.Duration(view.Service.UptimeSec)*time.Second)
		fmt.Println("ID\t设备\t固定 IP\tSSH\t状态\t路径\t延迟\t版本\t最后在线")
		for _, row := range desktopRows(view.Devices, config.IP.String()) {
			fmt.Printf("%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", row.ID, row.Name, row.Address, row.Port, row.State, row.Path, row.Latency, row.Version, row.LastSeen)
			if row.Links != "" {
				fmt.Printf("  %s\n", strings.ReplaceAll(row.Links, "\n", "\n  "))
			}
		}
		return nil
	case len(args) == 1 && args[0] == "local-code":
		code, err := a.generateLocalCode()
		if err != nil {
			return err
		}
		fmt.Println(code)
		return nil
	case len(args) == 3 && args[0] == "local-pair" && args[2] == "-":
		address, err := netip.ParseAddr(args[1])
		if err != nil {
			return errors.New("局域网设备地址无效")
		}
		var code string
		if term.IsTerminal(int(os.Stdin.Fd())) {
			code, err = promptPairingCode()
		} else {
			var data []byte
			data, err = io.ReadAll(io.LimitReader(os.Stdin, 4096))
			code = string(data)
		}
		if err != nil {
			return err
		}
		pair, done := context.WithTimeout(life, 12*time.Second)
		defer done()
		return a.localPair(pair, address, "", "", code)
	case len(args) == 1 && args[0] == "local-connect":
		return a.setLANConnection(true, true)
	case len(args) == 1 && args[0] == "server-connect":
		config, err := a.config()
		if err != nil {
			return err
		}
		return a.connectServer(config)
	case len(args) >= 3 && (args[0] == "rename" || args[0] == "remove"):
		return a.deviceCommand(ctx, args)
	case len(args) == 1 && (args[0] == "connect" || args[0] == "disconnect"):
		return a.toggleConnection(args[0] == "connect")
	case len(args) == 2 && args[0] == "ssh-port":
		port, err := strconv.Atoi(args[1])
		if err != nil {
			return err
		}
		return a.setPort(port)
	default:
		if handled, err := a.platformCommand(life, args); handled {
			return err
		}
		return errors.New(usage)
	}
}

func (a app) deviceCommand(ctx context.Context, args []string) error {
	id, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil || id == 0 || len(args) > 4 || args[0] == "remove" && len(args) != 3 {
		return errors.New(usage)
	}
	input := desktopRequest{Action: args[0], DeviceID: id}
	if input.Action == "rename" {
		input.Name = args[2]
		if len(args) == 4 {
			input.Username = args[3]
		}
	} else {
		input.Username = args[2]
	}
	config, err := a.config()
	if err != nil {
		return err
	}
	if config.Token == "" || config.Pending {
		return errors.New("请先配对")
	}
	var view protocol.Dashboard
	if err := request(ctx, config, http.MethodGet, "view", nil, &view); err != nil {
		return err
	}
	for _, row := range desktopRows(view.Devices, config.IP.String()) {
		if row.ID == id {
			input.Revision = row.Revision
			if input.Action == "remove" && row.Online {
				return errors.New("该设备仍在线，暂时无法删除")
			}
			break
		}
	}
	if input.Revision == "" {
		return errors.New("未找到支持修改的设备记录")
	}
	if input.Username != "" {
		password, err := io.ReadAll(io.LimitReader(os.Stdin, 4097))
		if err != nil {
			return err
		}
		input.Password = strings.TrimSuffix(strings.TrimSuffix(string(password), "\n"), "\r")
		if input.Password == "" || len(password) > 4096 {
			return errors.New("请通过标准输入提供管理员密码")
		}
	}
	return a.desktopAction(ctx, input)
}

const usage = `用法：lanvia [join HTTPS_URL CODE_FILE [SSH_PORT] | status | connect | disconnect | ssh-port PORT | agent | local-code]
      lanvia rename ID NAME
      lanvia remove ID ADMIN_USER
      lanvia local-pair LAN_IP -
      lanvia local-connect | server-connect
配对时用 - 代替 CODE_FILE，可在终端粘贴配对码后按回车提交。
局域网直连时，在目标设备运行 local-code 生成配对码，再在本机运行 local-pair。
删除设备时指定管理员账号，并通过标准输入传入密码。`
