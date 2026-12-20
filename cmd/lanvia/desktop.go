package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"lanvia/internal/client"
	"lanvia/internal/protocol"
)

type desktopRequest struct {
	Action       string `json:"action"`
	Enabled      bool   `json:"enabled,omitempty"`
	Server       string `json:"server,omitempty"`
	Key          string `json:"key,omitempty"`
	SSHPort      int    `json:"sshPort,omitempty"`
	DeviceID     uint64 `json:"deviceId,omitempty"`
	Revision     string `json:"revision,omitempty"`
	Name         string `json:"name,omitempty"`
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
	LocalAddress string `json:"localAddress,omitempty"`
	LocalID      string `json:"localId,omitempty"`
	LocalCode    string `json:"localCode,omitempty"`
}

type desktopSnapshot struct {
	Autostart         bool              `json:"autostart"`
	Permission        string            `json:"permission,omitempty"`
	PermissionMessage string            `json:"permissionMessage,omitempty"`
	Server            string            `json:"server"`
	State             string            `json:"state"`
	StateLabel        string            `json:"stateLabel"`
	IPs               []string          `json:"ips"`
	SSHPort           int               `json:"sshPort"`
	Configured        bool              `json:"configured"`
	LocalError        string            `json:"localError"`
	ServiceError      string            `json:"serviceError"`
	Service           string            `json:"service"`
	ServiceInfo       *protocol.Service `json:"serviceInfo,omitempty"`
	Rows              []deviceRow       `json:"rows"`
	LocalMode         bool              `json:"localMode"`
	LocalPairCode     string            `json:"localPairCode,omitempty"`
	LocalDevices      []localDevice     `json:"localDevices,omitempty"`
	LANError          string            `json:"lanError,omitempty"`
	LANPaired         bool              `json:"lanPaired"`
}

type localDevice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Address   string `json:"address"`
	Version   string `json:"version"`
	CodeReady bool   `json:"codeReady"`
	CertPin   string `json:"certPin,omitempty"`
	Paired    bool   `json:"paired"`
}

type deviceRow struct {
	LANID         string          `json:"lanId,omitempty"`
	ID            uint64          `json:"id"`
	Revision      string          `json:"revision"`
	Name          string          `json:"name"`
	Address       string          `json:"address"`
	Port          string          `json:"port"`
	State         string          `json:"state"`
	Path          string          `json:"path"`
	Latency       string          `json:"latency"`
	Links         string          `json:"links"`
	TopologyLinks []protocol.Link `json:"topologyLinks,omitempty"`
	Version       string          `json:"version"`
	LastSeen      string          `json:"lastSeen"`
	Online        bool            `json:"online"`
	Local         bool            `json:"local"`
}

func (a app) desktopAction(life context.Context, input desktopRequest) error {
	ctx, cancel := context.WithTimeout(life, 36*time.Second)
	defer cancel()
	switch input.Action {
	case "join":
		return a.join(ctx, input.Server, input.Key, input.SSHPort)
	case "local-code":
		_, err := a.generateLocalCode()
		return err
	case "local-pair":
		address, err := netip.ParseAddr(strings.TrimSpace(input.LocalAddress))
		if err != nil || !protocol.ValidSecret(input.LocalID) {
			return errors.New("局域网设备地址或身份无效")
		}
		for _, candidate := range a.local.discovery.Candidates() {
			if candidate.ID == input.LocalID && candidate.Address == address {
				return a.localPair(ctx, address, input.LocalID, candidate.CertPin, input.LocalCode)
			}
		}
		return errors.New("未发现该设备，请确认对方仍在线")
	case "local-connect":
		return a.setLANConnection(true, true)
	case "server-connect":
		config, err := a.config()
		if err != nil {
			return err
		}
		return a.connectServer(config)
	case "local-remove", "local-rename":
		return a.changeLocalPeer(input)
	case "connect", "disconnect":
		return a.toggleConnection(input.Action == "connect")
	case "ssh-port":
		return a.setPort(input.SSHPort)
	case "remove-relay":
		config, err := a.config()
		if err != nil {
			return err
		}
		if config.Server == "" || config.Token == "" || config.Pending {
			return errors.New("暂无可删除的中继服务器")
		}
		return a.save(client.Config{SSHPort: config.SSHPort})
	case "rename", "remove":
		config, err := a.config()
		if err != nil {
			return err
		}
		if config.Token == "" || config.Pending {
			return errors.New("请先配对")
		}
		if !protocol.ValidSecret(input.Revision) || input.DeviceID == 0 {
			return errors.New("请刷新设备列表后重试")
		}
		method := http.MethodPatch
		name := strings.TrimSpace(input.Name)
		if input.Action == "remove" {
			method = http.MethodDelete
			if input.Username == "" || input.Password == "" {
				return errors.New("请输入管理员账号和密码")
			}
		} else if !protocol.ValidDeviceName(name) {
			return errors.New("设备名称不能为空，且最多 128 字节")
		}
		return requestWithAuth(ctx, config, method, "device-records/"+strconv.FormatUint(input.DeviceID, 10),
			protocol.DeviceChange{Revision: input.Revision, Name: name}, nil, input.Username, input.Password)
	default:
		return errors.New("无法识别该操作")
	}
}

func (a app) desktopStatus(life context.Context) desktopSnapshot {
	snapshot := desktopSnapshot{
		SSHPort: 22, StateLabel: "状态不可用", Service: "等待设备配对",
		IPs: []string{}, Rows: []deviceRow{},
	}
	config, err := a.config()
	if err != nil {
		snapshot.LocalError = err.Error()
		return snapshot
	}
	snapshot.Server = config.Server
	snapshot.SSHPort = config.SSHPort
	snapshot.Configured = config.Token != "" && !config.Pending
	var local client.LocalConfig
	if a.local != nil {
		local, err = a.localConfig()
		a.local.mu.Lock()
		snapshot.LANError = a.local.networkError
		a.local.mu.Unlock()
		if err != nil {
			snapshot.LANError = err.Error()
			local = client.LocalConfig{}
		}
		public, _ := localPublic(local)
		id, _ := localPeerAddress(public)
		snapshot.LocalMode = local.Active
		snapshot.LANPaired = len(local.Peers) > 0
		if time.Now().Before(local.Pairing.Expires) {
			snapshot.LocalPairCode = local.Pairing.Code
		}
		for _, candidate := range a.local.discovery.Candidates() {
			if candidate.ID == id {
				continue
			}
			snapshot.LocalDevices = append(snapshot.LocalDevices, localDevice{
				ID: candidate.ID, Name: candidate.Name, Address: candidate.Address.String(),
				Version: candidate.Version, CertPin: candidate.CertPin, CodeReady: candidate.CodeReady,
				Paired: slices.ContainsFunc(local.Peers, func(peer client.LocalPeer) bool { return peer.ID == candidate.ID }),
			})
		}
	}
	if snapshot.LocalMode {
		status, err := a.localStatus(localTunnelConfig(local, config.SSHPort))
		snapshot.State, snapshot.StateLabel = status.State, desktopStateLabel(status.State)
		snapshot.IPs = status.IPs
		snapshot.Service = "局域网直连"
		if err != nil {
			snapshot.LocalError = err.Error()
		}
		snapshot.Rows = a.localDesktopRows(local, config.SSHPort, status.State == "Running")
		switch {
		case len(local.Peers) == 0:
			snapshot.StateLabel = "待配对"
		case status.State == "Running" && len(snapshot.Rows[0].TopologyLinks) == 0:
			snapshot.StateLabel = "等待局域网设备上线"
		}
		return snapshot
	}

	ctx, cancel := context.WithTimeout(life, 8*time.Second)
	defer cancel()
	type viewResult struct {
		view protocol.Dashboard
		err  error
	}
	remote := make(chan viewResult, 1)
	if snapshot.Configured {
		go func() {
			var result viewResult
			result.err = request(ctx, config, http.MethodGet, "view", nil, &result.view)
			remote <- result
		}()
	}
	status, err := a.localStatus(config)
	snapshot.State = status.State
	snapshot.StateLabel = desktopStateLabel(status.State)
	snapshot.IPs = append(snapshot.IPs, status.IPs...)
	if err != nil {
		snapshot.LocalError = err.Error()
	}
	if snapshot.Configured {
		result := <-remote
		if result.err != nil {
			snapshot.Service = "服务器暂不可用"
			snapshot.ServiceError = result.err.Error()
		} else {
			service := result.view.Service
			snapshot.ServiceInfo = &service
			snapshot.Service = fmt.Sprintf("Lanvia %s · 控制服务 %s · VPS 中继 %s · 已运行 %s",
				service.Version, healthLabel(service.Control), healthLabel(service.Relay),
				(time.Duration(service.UptimeSec) * time.Second).String())
			snapshot.Rows = append(snapshot.Rows, desktopRows(result.view.Devices, config.IP.String())...)
		}
	}
	return snapshot
}

func (a app) localDesktopRows(config client.LocalConfig, port int, running bool) []deviceRow {
	a.runtime.mu.Lock()
	defer a.runtime.mu.Unlock()
	links := make(map[string]protocol.Link, len(a.runtime.lanLinks))
	if running {
		for _, link := range a.runtime.lanLinks {
			if link.Path == "direct" {
				links[link.Target] = link
			}
		}
	}
	local := deviceRow{
		Name: config.Name, Address: config.IP.String(), Port: strconv.Itoa(port),
		Path: "本机", Latency: "—", Version: clientVersion, LastSeen: "—", Online: running, Local: true,
	}
	rows := make([]deviceRow, 1, len(config.Peers)+1)
	for _, peer := range config.Peers {
		row := deviceRow{
			LANID: peer.ID, Name: peer.Name, Address: peer.IP.String(), Port: strconv.Itoa(peer.SSHPort),
			State: "离线", Path: "离线", Latency: "—", Version: peer.Version, LastSeen: "—",
		}
		if peer.Alias != "" {
			row.Name = peer.Alias
		}
		if link, ok := links[row.Address]; ok {
			row.State, row.Path, row.Online = "在线", "局域网直连", true
			_, row.Latency = desktopLink(link)
			local.TopologyLinks = append(local.TopologyLinks, link)
		}
		if seen := a.runtime.lastSeen[row.Address]; !seen.IsZero() {
			row.LastSeen = seen.Local().Format("2006-01-02 15:04:05")
		}
		rows = append(rows, row)
	}
	rows[0] = local
	return rows
}

func desktopRows(devices []protocol.Device, localIP string) []deviceRow {
	names := make(map[string]string)
	var localLinks []protocol.Link
	for _, device := range devices {
		for _, ip := range device.IPs {
			names[ip] = device.Name
			if ip == localIP {
				localLinks = device.Links
			}
		}
	}
	var rows []deviceRow
	for _, device := range devices {
		row := deviceRow{
			ID: device.ID, Revision: device.Revision, Online: device.Online,
			Name: device.Name, Address: strings.Join(device.IPs, "  "),
			TopologyLinks: device.Links,
			Port:          "—", State: "离线", Path: "—", Latency: "—", Version: "—", LastSeen: "—",
		}
		for _, ip := range device.IPs {
			row.Local = row.Local || ip == localIP
		}
		if device.Version != "" {
			row.Version = device.Version
		}
		if device.LastSeen != nil {
			row.LastSeen = device.LastSeen.Local().Format("2006-01-02 15:04:05")
		}
		if device.Online {
			row.State = "在线"
			row.Path = "待测量"
		}
		if device.SSHPort > 0 {
			row.Port = fmt.Sprint(device.SSHPort)
		}
		var details []string
		for _, link := range device.Links {
			target := names[link.Target]
			if target == "" {
				target = link.Target
			}
			path, latency := desktopLink(link)
			details = append(details, target+" · "+path+" · "+latency)
			if link.Target == localIP || row.Local && len(device.Links) == 1 {
				row.Path, row.Latency = path, latency
			}
		}
		if row.Local && len(device.Links) > 1 {
			row.Path = "多条路径"
		}
		if device.Online && !row.Local {
			for _, link := range localLinks {
				if link.Path != "idle" && slices.Contains(device.IPs, link.Target) {
					row.Path, row.Latency = desktopLink(link)
					break
				}
			}
		}
		row.Links = strings.Join(details, "\n")
		rows = append(rows, row)
	}
	return rows
}

func desktopLink(link protocol.Link) (string, string) {
	latency := "—"
	if link.LatencyMS != nil {
		latency = fmt.Sprintf("%d ms", *link.LatencyMS)
	}
	return desktopPathLabel(link.Path), latency
}

func desktopStateLabel(state string) string {
	switch state {
	case "Unpaired":
		return "待配对"
	case "Running":
		return "已连接"
	case "Stopped":
		return "已断开"
	case "Starting":
		return "正在连接"
	case "Reconnecting":
		return "正在自动重连"
	case "NeedsLogin":
		return "需要配对"
	case "NeedsMachineAuth":
		return "等待批准"
	case "NoState":
		return "尚未连接"
	default:
		return state
	}
}

func desktopPathLabel(path string) string {
	switch path {
	case "direct":
		return "直连"
	case "vps":
		return "通过 VPS"
	case "relay":
		return "其他中继"
	case "offline":
		return "离线"
	case "idle":
		return "待测量"
	default:
		return "待确认"
	}
}

func healthLabel(up bool) string {
	if up {
		return "正常"
	}
	return "不可用"
}
