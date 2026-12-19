package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"lanvia/internal/client"
	"lanvia/internal/dashboard"
	"lanvia/internal/protocol"
	"lanvia/internal/topology"

	"golang.org/x/time/rate"
)

const version = protocol.Version
const adminUser = "admin"

var errUnauthorized = errors.New("服务器找不到此设备的登记，请在管理后台确认设备是否仍在列表中")
var downloads = []string{
	"Lanvia-macOS.zip",
	"Lanvia-windows-amd64.zip",
	"Lanvia-windows-arm64.zip",
	"lanvia-desktop-linux-amd64.deb",
	"lanvia-desktop-linux-arm64.deb",
	"lanvia-desktop-linux-amd64.rpm",
	"lanvia-desktop-linux-arm64.rpm",
	"lanvia-desktop-linux-amd64.pkg.tar.zst",
	"lanvia-linux-amd64.tar.gz",
	"lanvia-linux-arm64.tar.gz",
}

type server struct {
	accounts   *accounts
	publicURL  string
	store      *store
	started    time.Time
	discovery  atomic.Bool
	relayLimit *rate.Limiter
	loginLimit *rate.Limiter
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	life, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(args) == 1 {
		switch args[0] {
		case "ingress":
			return runGateway(life, ":8080", "caddy:80", "caddy:443")
		case "container":
			return runContainer(life)
		}
	}
	return runServer(life, args, ":8080", os.Getenv("ABILO_SERVER_URL"))
}

func runServer(life context.Context, args []string, address, serverURL string) error {
	dataDir := os.Getenv("ABILO_DATA_DIR")
	if dataDir == "" {
		dataDir = "/data"
	}
	accounts, err := openAccounts(filepath.Join(dataDir, "admin.json"), "")
	if err != nil {
		return err
	}
	if accounts.current().Hash == "" && len(args) == 0 {
		passwordBytes, err := os.ReadFile(os.Getenv("ABILO_ADMIN_PASSWORD_FILE"))
		if err != nil {
			return err
		}
		accounts.fallback = strings.TrimSpace(string(passwordBytes))
		if accounts.fallback == "" {
			return errors.New("admin password file is empty")
		}
	}
	if len(args) == 1 && args[0] == "set-admin" {
		return provisionAdmin(accounts, os.Stdin)
	}
	if len(args) != 0 {
		return errors.New("usage: lanvia-server [set-admin]")
	}
	state, err := openStore(filepath.Join(dataDir, "devices.json"))
	if err != nil {
		return err
	}
	publicURL, err := client.ServerURL(serverURL)
	if err != nil {
		return err
	}
	s := &server{
		publicURL: publicURL, accounts: accounts, store: state, started: time.Now(),
		relayLimit: rate.NewLimiter(400_000, 40_000),
		loginLimit: rate.NewLimiter(8, 24),
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{Port: protocol.DiscoveryPort})
	if err != nil {
		return err
	}
	defer udp.Close()
	s.discovery.Store(true)
	go s.observeUDP(udp)

	service := &http.Server{
		Addr: address, Handler: s.handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second,
	}
	log.Printf("Lanvia %s listening on TCP %s and UDP %d", version, service.Addr, protocol.DiscoveryPort)
	finished := make(chan error, 1)
	go func() { finished <- service.ListenAndServe() }()
	checkpoint := time.NewTicker(15 * time.Second)
	defer checkpoint.Stop()
	for {
		select {
		case err := <-finished:
			return err
		case <-checkpoint.C:
			if err := state.checkpoint(); err != nil {
				log.Print("设备状态保存失败：", err)
			}
		case <-life.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return errors.Join(service.Shutdown(shutdown), state.checkpoint())
		}
	}
}

func (s *server) observeUDP(udp *net.UDPConn) {
	defer s.discovery.Store(false)
	var packet [33]byte
	for {
		n, addr, err := udp.ReadFromUDPAddrPort(packet[:])
		if err != nil {
			log.Print("discovery: ", err)
			return
		}
		if n == 32 && protocol.ValidEndpoint(addr) {
			s.store.observe(hex.EncodeToString(packet[:n]), addr)
		}
	}
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	assets := http.NewServeMux()
	dashboard.Mount(assets, "", s.publicURL)
	mux.Handle("GET /{$}", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.accounts.session(r) {
			dashboard.Login(w)
			return
		}
		assets.ServeHTTP(w, r)
	}))
	for _, path := range []string{"/app.js", "/app.css", "/login.js", "/lanvia-icon.png"} {
		mux.Handle("GET "+path, assets)
	}
	mux.Handle("GET "+topology.Prefix, topology.Assets())
	mux.Handle("GET /guide.md", s.admin(assets))
	mux.HandleFunc("POST "+protocol.API+"login", s.login)
	mux.HandleFunc("POST "+protocol.API+"logout", s.logout)
	mux.Handle("GET /downloads/{archive}", s.admin(http.HandlerFunc(serveDownload)))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET "+protocol.API+"view", s.view)
	mux.HandleFunc("POST "+protocol.API+"enroll", s.enroll)
	mux.HandleFunc("POST "+protocol.API+"sync", s.sync)
	mux.HandleFunc("GET "+protocol.API+"relay", s.relay)
	mux.Handle("DELETE "+protocol.API+"devices/{id}", s.admin(http.HandlerFunc(s.revoke)))
	mux.HandleFunc("PATCH "+protocol.API+"device-records/{id}", s.changeDevice)
	mux.HandleFunc("DELETE "+protocol.API+"device-records/{id}", s.changeDevice)
	mux.Handle("GET "+protocol.API+"pairing", s.admin(http.HandlerFunc(s.pairingAddress)))
	mux.Handle("POST "+protocol.API+"pairing", s.admin(http.HandlerFunc(s.generatePairing)))
	mux.Handle("POST "+protocol.API+"pairing/{id}", s.admin(http.HandlerFunc(s.generatePairing)))
	mux.Handle("GET "+protocol.API+"account", s.admin(http.HandlerFunc(s.adminAccount)))
	mux.HandleFunc("POST "+protocol.API+"account", s.changeAdminAccount)
	return dashboard.Headers(mux)
}

func downloadPath(name string) string {
	path := filepath.Join("/downloads", name)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path
	}
	return filepath.Join("/usr/share/lanvia/downloads", name)
}

func serveDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("archive")
	if suffix, ok := strings.CutPrefix(name, "Abilo-"); ok {
		name = "Lanvia-" + suffix
	} else if suffix, ok := strings.CutPrefix(name, "abilo-linux-"); ok {
		name = "lanvia-linux-" + suffix
	}
	if !slices.Contains(downloads, name) {
		http.NotFound(w, r)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(4 * time.Minute))
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	http.ServeFile(w, r, downloadPath(name))
}

func (s *server) isAdmin(r *http.Request) bool {
	return s.adminUsername(r) != ""
}

func (s *server) adminUsername(r *http.Request) string {
	if (r.Method == http.MethodGet || r.Method == http.MethodHead || s.sameOrigin(r)) && s.accounts.session(r) {
		return s.accounts.current().Username
	}
	user, pass, ok := r.BasicAuth()
	if ok && (s.loginLimit == nil || s.loginLimit.Allow()) && s.accounts.check(s.accounts.current(), user, pass) {
		return user
	}
	return ""
}

func (s *server) sameOrigin(r *http.Request) bool {
	return s.publicURL != "" && r.Header.Get("Origin") == s.publicURL
}

func (s *server) admin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.isAdmin(r) {
			http.Error(w, "Authentication required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func tokenHash(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !protocol.ValidSecret(token) {
		return ""
	}
	return digest(token)
}

func writeUnregistered(w http.ResponseWriter) {
	w.Header().Set(protocol.ErrorHeader, protocol.UnregisteredDevice)
	http.Error(w, errUnauthorized.Error(), http.StatusUnauthorized)
}

func (s *server) view(w http.ResponseWriter, r *http.Request) {
	hash := tokenHash(r)
	s.store.mu.Lock()
	_, agent := s.store.devices[hash]
	s.store.mu.Unlock()
	if !agent && !s.isAdmin(r) {
		if hash != "" {
			writeUnregistered(w)
			return
		}
		http.Error(w, "Authentication required", http.StatusUnauthorized)
		return
	}
	data := protocol.Dashboard{Devices: s.store.list(), Service: protocol.Service{
		Control: true, Relay: true, Discovery: s.discovery.Load(),
		Version: version, UptimeSec: int64(time.Since(s.started).Seconds()),
	}}
	if !agent {
		for _, name := range downloads {
			if stat, err := os.Stat(downloadPath(name)); err == nil && stat.Mode().IsRegular() {
				data.Downloads = append(data.Downloads, name)
			}
		}
	}
	writeJSON(w, data)
}

func (s *server) sync(w http.ResponseWriter, r *http.Request) {
	hash := tokenHash(r)
	if hash == "" {
		http.Error(w, errUnauthorized.Error(), http.StatusUnauthorized)
		return
	}
	var report protocol.Report
	if !decode(w, r, &report, 16*1024) {
		return
	}
	if version, ok := strings.CutPrefix(r.UserAgent(), "Abilo/"); ok && len(version) <= 32 &&
		!strings.ContainsFunc(version, func(c rune) bool {
			return !strings.ContainsRune("0123456789.-+abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", c)
		}) {
		report.Version = version
	}
	if report.SSHPort < 1 || report.SSHPort > 65535 || len(report.Links) >= protocol.MaxDevices || len(report.LAN) > 8 {
		http.Error(w, "Invalid report", http.StatusBadRequest)
		return
	}
	for _, endpoint := range report.LAN {
		if !protocol.ValidEndpoint(endpoint) || !endpoint.Addr().IsPrivate() {
			http.Error(w, "Invalid LAN endpoint", http.StatusBadRequest)
			return
		}
	}
	for _, link := range report.Links {
		ip, err := netip.ParseAddr(link.Target)
		if err != nil || !protocol.ValidIP(ip) ||
			!slices.Contains([]string{"direct", "vps", "idle"}, link.Path) ||
			(link.LatencyMS != nil && (*link.LatencyMS < 0 || *link.LatencyMS > 20000)) {
			http.Error(w, "Invalid link", http.StatusBadRequest)
			return
		}
	}
	state, err := s.store.sync(hash, report)
	switch {
	case errors.Is(err, errUnauthorized):
		writeUnregistered(w)
	case err != nil:
		http.Error(w, "暂时无法同步设备", http.StatusServiceUnavailable)
	default:
		if s.discovery.Load() {
			state.UDPPort = protocol.DiscoveryPort
		}
		writeJSON(w, state)
	}
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func decode(w http.ResponseWriter, r *http.Request, dest any, limit int64) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if d.Decode(dest) != nil || d.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return false
	}
	return true
}
