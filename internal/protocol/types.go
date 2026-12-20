package protocol

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	Version         = "0.7.1"
	API             = "/api/abilo/" // Stable endpoint for previously installed clients.
	Subnet          = "10.231.240.0/24"
	MaxDevices      = 64
	DiscoveryPort   = 3478
	LocalPairPort   = 3479
	LocalTunnelPort = 3480
	SyncInterval    = 4 * time.Second
	ReportFreshness = 20 * time.Second
	MaxFrame        = 1500
	FrameProbe      = 1
	FrameReply      = 2
	FrameWireGuard  = 3
)

const (
	ErrorHeader        = "X-Abilo-Error"
	UnregisteredDevice = "unregistered-device"
	RecoveryPrefix     = "recover-"
)

func ValidPairingCode(code string) bool {
	code = strings.TrimPrefix(code, RecoveryPrefix)
	if len(code) == 6 {
		for _, char := range code {
			if char < '0' || char > '9' {
				return false
			}
		}
		return true
	}
	return ValidSecret(code)
}

func NewPairingCode() (string, error) {
	value, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", value.Int64()), nil
}

func ValidDeviceName(name string) bool {
	return name != "" && len(name) <= 128 && utf8.ValidString(name) && !strings.ContainsFunc(name, unicode.IsControl)
}

var Network = netip.MustParsePrefix(Subnet)
var LocalNetwork = netip.MustParsePrefix("10.232.0.0/16")

func TunnelNetwork(ip netip.Addr) netip.Prefix {
	if LocalNetwork.Contains(ip) {
		return LocalNetwork
	}
	return Network
}

func ValidTunnelIP(ip netip.Addr) bool {
	return ValidIP(ip) || LocalNetwork.Contains(ip) && ip != LocalNetwork.Addr() && ip != netip.AddrFrom4([4]byte{10, 232, 255, 255})
}

func NewSecret() (string, error) {
	var secret [32]byte
	_, err := rand.Read(secret[:])
	return hex.EncodeToString(secret[:]), err
}

func ValidSecret(secret string) bool {
	decoded, err := hex.DecodeString(secret)
	return err == nil && len(decoded) == 32
}

func DeviceIP(id uint64) netip.Addr {
	if id < 1 || id > 253 {
		return netip.Addr{}
	}
	return netip.AddrFrom4([4]byte{10, 231, 240, byte(id + 1)})
}

func ValidIP(ip netip.Addr) bool {
	return Network.Contains(ip) && ip.As4()[3] > 1 && ip.As4()[3] < 255
}

func ValidEndpoint(addr netip.AddrPort) bool {
	ip := addr.Addr()
	return addr.Port() != 0 && ip.Is4() && ip.IsGlobalUnicast() &&
		!ip.IsLinkLocalUnicast() && !Network.Contains(ip)
}

func ValidLANEndpoint(addr netip.AddrPort) bool {
	return ValidEndpoint(addr) && !LocalNetwork.Contains(addr.Addr())
}

type Link struct {
	Target    string `json:"target"`
	Path      string `json:"path"`
	LatencyMS *int64 `json:"latencyMs,omitempty"`
}

type Report struct {
	SSHPort int              `json:"sshPort"`
	Links   []Link           `json:"links"`
	LAN     []netip.AddrPort `json:"lan,omitempty"`
	Version string           `json:"-"` // Transported in User-Agent for compatibility with older servers.
}

type Enrollment struct {
	Code      string `json:"code"`
	Token     string `json:"token"`
	Name      string `json:"name"`
	PublicKey string `json:"publicKey"`
	SSHPort   int    `json:"sshPort"`
}

type Identity struct {
	IP netip.Addr `json:"ip"`
}

type Peer struct {
	IP        netip.Addr       `json:"ip"`
	PublicKey string           `json:"publicKey"`
	ProbeKey  string           `json:"probeKey"`
	Endpoints []netip.AddrPort `json:"endpoints,omitempty"`
}

type NetworkState struct {
	Cookie  string `json:"cookie"`
	UDPPort uint16 `json:"udpPort"`
	Peers   []Peer `json:"peers"`
}

type Device struct {
	ID       uint64     `json:"id"`
	Name     string     `json:"name"`
	IPs      []string   `json:"ips"`
	Online   bool       `json:"online"`
	LastSeen *time.Time `json:"lastSeen,omitempty"`
	SSHPort  int        `json:"sshPort,omitempty"`
	Links    []Link     `json:"links,omitempty"`
	Version  string     `json:"version,omitempty"`
	Revision string     `json:"revision,omitempty"`
}

type DeviceChange struct {
	Revision string `json:"revision"`
	Name     string `json:"name,omitempty"`
}

type Service struct {
	Control   bool   `json:"control"`
	Relay     bool   `json:"relay"`
	Discovery bool   `json:"discovery"`
	UptimeSec int64  `json:"uptimeSec"`
	Version   string `json:"version"`
}

type Dashboard struct {
	Devices []Device `json:"devices"`
	Service Service  `json:"service"`
}
