package lan

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/netip"
	"time"

	"lanvia/internal/protocol"
)

type Identity struct {
	Name      string
	Version   string
	PublicKey string
	SSHPort   int
}

type PairRequest struct {
	Secret   string
	Identity Identity
}

type PairResponse struct {
	Error    string
	Identity Identity
	ProbeKey string
}

func Certificate(seed string) (tls.Certificate, error) {
	raw, err := hex.DecodeString(seed)
	if err != nil || len(raw) != ed25519.SeedSize {
		return tls.Certificate{}, errors.New("局域网证书配置无效")
	}
	private := ed25519.NewKeyFromSeed(raw)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: private}, nil
}

func NewCode(cert tls.Certificate) (string, string, error) {
	if len(cert.Certificate) == 0 {
		return "", "", errors.New("局域网证书无效")
	}
	code, err := protocol.NewPairingCode()
	return code, code, err
}

func CertificatePin(cert tls.Certificate) (string, error) {
	if len(cert.Certificate) == 0 {
		return "", errors.New("局域网证书无效")
	}
	pin, err := certificatePin(cert.Certificate[0])
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(pin[:]), nil
}

func certificatePin(der []byte) ([32]byte, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(cert.RawSubjectPublicKeyInfo), nil
}

func Serve(ctx context.Context, cert tls.Certificate, pair func(PairRequest, netip.Addr) (PairResponse, error)) error {
	listener, err := tls.Listen("tcp4", netip.AddrPortFrom(netip.IPv4Unspecified(), protocol.LocalPairPort).String(),
		&tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})
	if err != nil {
		return err
	}
	return serve(ctx, listener, OnLink, pair)
}

func serve(ctx context.Context, listener net.Listener, allowed func(netip.Addr) bool, pair func(PairRequest, netip.Addr) (PairResponse, error)) error {
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	slots := make(chan struct{}, 8)
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		source := conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
		if !allowed(source) {
			conn.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				defer conn.Close()
				stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
				defer stop()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				var request PairRequest
				if err := json.NewDecoder(io.LimitReader(conn, 4096)).Decode(&request); err != nil {
					return
				}
				response, err := pair(request, source)
				if err != nil {
					response.Error = err.Error()
				}
				_ = json.NewEncoder(conn).Encode(response)
			}()
		default:
			conn.Close()
		}
	}
}

func Pair(ctx context.Context, address netip.Addr, code, certPin string, identity Identity) (PairResponse, error) {
	if !OnLink(address) {
		return PairResponse{}, errors.New("目标设备不在当前局域网")
	}
	return pairAt(ctx, netip.AddrPortFrom(address, protocol.LocalPairPort), code, certPin, identity)
}

func pairAt(ctx context.Context, address netip.AddrPort, code, certPin string, identity Identity) (PairResponse, error) {
	if !protocol.ValidPairingCode(code) || len(code) != 6 {
		return PairResponse{}, errors.New("请输入目标 Lanvia 客户端生成的局域网配对码")
	}
	var expectedPin []byte
	if certPin != "" {
		var err error
		expectedPin, err = hex.DecodeString(certPin)
		if err != nil || len(expectedPin) != sha256.Size {
			return PairResponse{}, errors.New("局域网设备证书指纹无效")
		}
	}
	dialer := tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 5 * time.Second},
		Config: &tls.Config{
			MinVersion: tls.VersionTLS13,
			// The code is delivered out of band and carries the expected public-key fingerprint.
			InsecureSkipVerify: true,
			VerifyConnection: func(state tls.ConnectionState) error {
				if len(state.PeerCertificates) == 0 {
					return errors.New("局域网设备没有提供证书")
				}
				if len(expectedPin) == 0 {
					return nil
				}
				pin := sha256.Sum256(state.PeerCertificates[0].RawSubjectPublicKeyInfo)
				if subtle.ConstantTimeCompare(pin[:], expectedPin) != 1 {
					return errors.New("配对码与选中的局域网设备不匹配")
				}
				return nil
			},
		},
	}
	conn, err := dialer.DialContext(ctx, "tcp4", address.String())
	if err != nil {
		return PairResponse{}, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := json.NewEncoder(conn).Encode(PairRequest{Secret: code, Identity: identity}); err != nil {
		return PairResponse{}, err
	}
	var response PairResponse
	if err := json.NewDecoder(io.LimitReader(conn, 4096)).Decode(&response); err != nil {
		return PairResponse{}, err
	}
	if response.Error != "" {
		return PairResponse{}, errors.New(response.Error)
	}
	return response, nil
}
