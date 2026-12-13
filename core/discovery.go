package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RouteKind identifies how a peer can be reached, ordered by dial priority.
type RouteKind string

const (
	RouteLAN        RouteKind = "LAN"
	RouteTailnet    RouteKind = "Tailnet"
	RouteTailcatP2P RouteKind = "Tailcat P2P"
	RouteDERP       RouteKind = "DERP"
)

// Priority returns lower numbers for higher-priority routes:
// LAN Direct TCP (1) -> Tailnet IP (2) -> Tailcat P2P UDP (3) -> DERP Relay (4).
func (r RouteKind) Priority() int {
	switch r {
	case RouteLAN:
		return 1
	case RouteTailnet:
		return 2
	case RouteTailcatP2P:
		return 3
	case RouteDERP:
		return 4
	default:
		return 99
	}
}

// Endpoint is a concrete reachable route to a peer.
type Endpoint struct {
	Kind   RouteKind `json:"kind"`
	Addr   string    `json:"addr"`
	Wired  bool      `json:"wired,omitempty"`
	CertFP string    `json:"cert_fp,omitempty"`
}

// Peer represents a deduplicated MeshSend device across all discovery tiers.
type Peer struct {
	DeviceID    string     `json:"device_id"`
	DisplayName string     `json:"display_name"`
	Wired       bool       `json:"wired,omitempty"`
	CertFP      string     `json:"cert_fp,omitempty"`
	TailcatAddr string     `json:"tailcat_addr,omitempty"`
	Endpoints   []Endpoint `json:"endpoints"`
	LastSeen    time.Time  `json:"last_seen"`
}

// EndpointsByPriority returns a copy of the peer's endpoints sorted by route priority.
func (p Peer) EndpointsByPriority() []Endpoint {
	out := make([]Endpoint, len(p.Endpoints))
	copy(out, p.Endpoints)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Kind.Priority() < out[j].Kind.Priority()
	})
	return out
}

// BestEndpoint returns the highest-priority endpoint for this peer.
func (p Peer) BestEndpoint() (Endpoint, bool) {
	eps := p.EndpointsByPriority()
	if len(eps) == 0 {
		return Endpoint{}, false
	}
	return eps[0], true
}

// PeerRegistry deduplicates discovered peers by DeviceID and merges their routes.
type PeerRegistry struct {
	mu    sync.RWMutex
	peers map[string]*Peer
	ttl   time.Duration
}

const DefaultPeerTTL = 15 * time.Second

func NewPeerRegistry() *PeerRegistry {
	return &PeerRegistry{
		peers: make(map[string]*Peer),
		ttl:   DefaultPeerTTL,
	}
}

// Prune removes peers not seen within maxAge.
func (r *PeerRegistry) Prune(maxAge time.Duration) {
	if maxAge <= 0 {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	r.mu.Lock()
	for id, p := range r.peers {
		if p.LastSeen.Before(cutoff) {
			delete(r.peers, id)
		}
	}
	r.mu.Unlock()
}

// Upsert merges a discovered peer into the registry by DeviceID.
func (r *PeerRegistry) Upsert(p Peer) {
	if p.DeviceID == "" {
		return
	}
	if p.LastSeen.IsZero() {
		p.LastSeen = time.Now()
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	existing, ok := r.peers[p.DeviceID]
	if !ok {
		cp := p
		cp.Endpoints = append([]Endpoint(nil), p.Endpoints...)
		r.peers[p.DeviceID] = &cp
		return
	}
	// Anti-spoofing: if we already pinned a TLS cert fingerprint for this DeviceID,
	// ignore conflicting beacons claiming the same DeviceID with a different fingerprint.
	if existing.CertFP != "" && p.CertFP != "" && existing.CertFP != p.CertFP {
		return
	}
	if existing.CertFP == "" && p.CertFP != "" {
		existing.CertFP = p.CertFP
	}
	if p.DisplayName != "" {
		existing.DisplayName = p.DisplayName
	}
	if p.Wired {
		existing.Wired = true
	}
	if p.TailcatAddr != "" {
		existing.TailcatAddr = p.TailcatAddr
	}
	if p.LastSeen.After(existing.LastSeen) {
		existing.LastSeen = p.LastSeen
	}
	for _, ep := range p.Endpoints {
		if ep.Addr == "" {
			continue
		}
		replaced := false
		for i, cur := range existing.Endpoints {
			if cur.Kind == ep.Kind && cur.Addr == ep.Addr {
				existing.Endpoints[i] = ep
				replaced = true
				break
			}
		}
		if !replaced {
			existing.Endpoints = append(existing.Endpoints, ep)
		}
	}
}

// List returns all active peers sorted by best route priority, then display name.
// Peers older than the registry TTL are pruned automatically.
func (r *PeerRegistry) List() []Peer {
	r.Prune(r.ttl)
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Peer, 0, len(r.peers))
	for _, p := range r.peers {
		cp := *p
		cp.Endpoints = p.EndpointsByPriority()
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		ei, _ := out[i].BestEndpoint()
		ej, _ := out[j].BestEndpoint()
		if ei.Kind.Priority() != ej.Kind.Priority() {
			return ei.Kind.Priority() < ej.Kind.Priority()
		}
		return out[i].DisplayName < out[j].DisplayName
	})
	return out
}

// Find resolves a peer by DeviceID, DisplayName (case-insensitive), or raw endpoint address.
func (r *PeerRegistry) Find(query string) (Peer, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if p, ok := r.peers[query]; ok {
		cp := *p
		cp.Endpoints = p.EndpointsByPriority()
		return cp, true
	}
	q := strings.ToLower(strings.TrimSpace(query))
	for _, p := range r.peers {
		if strings.ToLower(p.DisplayName) == q {
			cp := *p
			cp.Endpoints = p.EndpointsByPriority()
			return cp, true
		}
		for _, ep := range p.Endpoints {
			if strings.EqualFold(ep.Addr, query) {
				cp := *p
				cp.Endpoints = p.EndpointsByPriority()
				return cp, true
			}
		}
	}
	return Peer{}, false
}

// --- Tier 1: mDNS LAN Discovery (_meshsend._tcp.local) ---

const (
	mdnsMulticastAddr = "224.0.0.251:5353"
	lanBeaconPort     = DefaultPort // UDP broadcast fallback on 53417 (avoids OS port 5353 & LocalSend 53317)
	mdnsServiceName   = "_meshsend._tcp.local"
)

// EncodeMDNSAnnouncement builds a minimal RFC 6762 mDNS DNS-SD response packet
// carrying TXT metadata (id, name, port, wired, fp) for _meshsend._tcp.local.
// Security: tailcat_addr is intentionally NOT broadcast on LAN (shared out-of-band via QR only).
func EncodeMDNSAnnouncement(cfg *Config) []byte {
	kvs := []string{
		"id=" + cfg.DeviceID,
		"name=" + cfg.DisplayName,
		"port=" + strconv.Itoa(cfg.ListenPort),
	}
	if cfg.Wired {
		kvs = append(kvs, "wired=1")
	} else {
		kvs = append(kvs, "wired=0")
	}
	if cfg.CertFP != "" {
		kvs = append(kvs, "fp="+cfg.CertFP)
	}

	var rdata []byte
	for _, kv := range kvs {
		if len(kv) > 255 {
			kv = kv[:255]
		}
		rdata = append(rdata, byte(len(kv)))
		rdata = append(rdata, kv...)
	}

	var pkt []byte
	// DNS header: ID=0, Flags=0x8400 (response + authoritative), QD=0, AN=1, NS=0, AR=0
	pkt = append(pkt, 0, 0, 0x84, 0x00, 0, 0, 0, 1, 0, 0, 0, 0)
	pkt = appendDNSName(pkt, mdnsServiceName)
	// Type TXT (16), Class IN | cache-flush (0x8001), TTL=120s, RDLength
	pkt = binary.BigEndian.AppendUint16(pkt, 16)
	pkt = binary.BigEndian.AppendUint16(pkt, 0x8001)
	pkt = binary.BigEndian.AppendUint32(pkt, 120)
	pkt = binary.BigEndian.AppendUint16(pkt, uint16(len(rdata)))
	pkt = append(pkt, rdata...)
	return pkt
}

// DecodeMDNSAnnouncement parses a MeshSend mDNS TXT packet and attaches the sender's LAN IP.
func DecodeMDNSAnnouncement(pkt []byte, senderIP net.IP) (*Peer, error) {
	if len(pkt) < 12 {
		return nil, errors.New("short mDNS packet")
	}
	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))
	if anCount == 0 {
		return nil, errors.New("no answer records")
	}
	// Skip questions if any
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	off := 12
	for i := 0; i < qdCount; i++ {
		_, next, err := readDNSName(pkt, off)
		if err != nil || next+4 > len(pkt) {
			return nil, errors.New("malformed question")
		}
		off = next + 4
	}

	for i := 0; i < anCount; i++ {
		name, next, err := readDNSName(pkt, off)
		if err != nil || next+10 > len(pkt) {
			return nil, errors.New("malformed answer")
		}
		rrType := binary.BigEndian.Uint16(pkt[next : next+2])
		rdLen := int(binary.BigEndian.Uint16(pkt[next+8 : next+10]))
		rdStart := next + 10
		if rdStart+rdLen > len(pkt) {
			return nil, errors.New("truncated rdata")
		}
		off = rdStart + rdLen

		if rrType != 16 || !strings.EqualFold(name, mdnsServiceName) {
			continue
		}
		fields := parseTXTRecord(pkt[rdStart : rdStart+rdLen])
		id := fields["id"]
		if id == "" {
			continue
		}
		port, _ := strconv.Atoi(fields["port"])
		if port <= 0 {
			port = DefaultPort
		}
		wired := fields["wired"] == "1"
		fp := fields["fp"]
		peer := &Peer{
			DeviceID:    id,
			DisplayName: fields["name"],
			Wired:       wired,
			CertFP:      fp,
			LastSeen:    time.Now(),
		}
		if senderIP != nil {
			peer.Endpoints = append(peer.Endpoints, Endpoint{
				Kind:   RouteLAN,
				Addr:   net.JoinHostPort(senderIP.String(), strconv.Itoa(port)),
				Wired:  wired,
				CertFP: fp,
			})
		}
		return peer, nil
	}
	return nil, errors.New("no meshsend TXT record found")
}

// EncodeMDNSQuery builds a minimal RFC 6762 mDNS query for _meshsend._tcp.local TXT.
func EncodeMDNSQuery() []byte {
	// DNS header: ID=0, Flags=0 (standard query), QD=1, AN=0, NS=0, AR=0
	pkt := []byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	pkt = appendDNSName(pkt, mdnsServiceName)
	// QTYPE=TXT (16), QCLASS=IN (1)
	pkt = binary.BigEndian.AppendUint16(pkt, 16)
	pkt = binary.BigEndian.AppendUint16(pkt, 1)
	return pkt
}

// IsMDNSQuery reports whether pkt is an mDNS query for _meshsend._tcp.local.
func IsMDNSQuery(pkt []byte) bool {
	if len(pkt) < 12 || pkt[2]&0x80 != 0 {
		return false
	}
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	off := 12
	for i := 0; i < qdCount; i++ {
		name, next, err := readDNSName(pkt, off)
		if err != nil || next+4 > len(pkt) {
			return false
		}
		if strings.EqualFold(name, mdnsServiceName) {
			return true
		}
		off = next + 4
	}
	return false
}

// StartMDNS starts background LAN mDNS broadcasting, query-answering, and browsing until ctx is cancelled.
func StartMDNS(ctx context.Context, cfg *Config, reg *PeerRegistry) error {
	return runMDNS(ctx, cfg, reg, true)
}

// BrowseMDNS sends an immediate mDNS query and collects responses into reg until ctx is cancelled,
// without advertising the local node.
func BrowseMDNS(ctx context.Context, cfg *Config, reg *PeerRegistry) error {
	return runMDNS(ctx, cfg, reg, false)
}

func runMDNS(ctx context.Context, cfg *Config, reg *PeerRegistry, announce bool) error {
	var annPkt []byte
	if announce {
		annPkt = EncodeMDNSAnnouncement(cfg)
	}
	queryPkt := EncodeMDNSQuery()

	handlePacket := func(pkt []byte, srcIP net.IP, replyFn func([]byte)) {
		if announce && replyFn != nil && IsMDNSQuery(pkt) {
			replyFn(annPkt)
			return
		}
		peer, err := DecodeMDNSAnnouncement(pkt, srcIP)
		if err != nil || peer.DeviceID == cfg.DeviceID {
			return
		}
		reg.Upsert(*peer)
	}

	// 1. Bind mDNS (224.0.0.251:5353) on every active IPv4 multicast interface (fixes macOS/Windows utun/Wi-Fi binding).
	gaddr, err := net.ResolveUDPAddr("udp4", mdnsMulticastAddr)
	if err == nil {
		ifaces := activeIPv4Interfaces()
		for _, ifi := range ifaces {
			ifi := ifi
			conn, err := net.ListenMulticastUDP("udp4", &ifi, gaddr)
			if err != nil {
				continue
			}
			_ = conn.SetReadBuffer(65536)
			go serveDiscoveryUDP(ctx, conn, func(pkt []byte, src *net.UDPAddr) {
				handlePacket(pkt, src.IP, func(b []byte) {
					broadcastDiscoveryPacket(b, gaddr)
				})
			})
		}
	}

	// 2. Also listen on UDP port 53317 for subnet broadcast beacons (works even when port 5353
	// is locked by Windows mDNSResponder or IGMP snooping drops multicast on Wi-Fi routers).
	bcastListen, bcastErr := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: lanBeaconPort})
	if bcastErr == nil {
		go serveDiscoveryUDP(ctx, bcastListen, func(pkt []byte, src *net.UDPAddr) {
			handlePacket(pkt, src.IP, func(b []byte) {
				broadcastDiscoveryPacket(b, gaddr)
			})
		})
	}

	// Periodic announcer / initial browser query loop
	go func() {
		if announce {
			broadcastDiscoveryPacket(annPkt, gaddr)
			// Also query on startup so newly started nodes discover existing peers immediately.
			broadcastDiscoveryPacket(queryPkt, gaddr)
			ticker := time.NewTicker(4 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					broadcastDiscoveryPacket(annPkt, gaddr)
				}
			}
		} else {
			broadcastDiscoveryPacket(queryPkt, gaddr)
			<-ctx.Done()
		}
	}()
	return nil
}

func serveDiscoveryUDP(ctx context.Context, conn *net.UDPConn, onPacket func([]byte, *net.UDPAddr)) {
	defer conn.Close()
	buf := make([]byte, 4096)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		onPacket(buf[:n], src)
	}
}

func activeIPv4Interfaces() []net.Interface {
	all, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []net.Interface
	for _, ifi := range all {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 || ifi.Flags&net.FlagMulticast == 0 {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				out = append(out, ifi)
				break
			}
		}
	}
	return out
}

// broadcastDiscoveryPacket sends pkt both to mDNS multicast (224.0.0.251:5353) and to each
// active IPv4 subnet broadcast address on UDP 53317.
func broadcastDiscoveryPacket(pkt []byte, mdnsAddr *net.UDPAddr) {
	if len(pkt) == 0 {
		return
	}
	for _, ifi := range activeIPv4Interfaces() {
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil || ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
				continue // skip CGNAT/Tailscale tunnel interfaces for LAN broadcast
			}
			laddr := &net.UDPAddr{IP: ip4, Port: 0}
			c, err := net.ListenUDP("udp4", laddr)
			if err != nil {
				continue
			}
			if mdnsAddr != nil {
				_, _ = c.WriteToUDP(pkt, mdnsAddr)
			}
			// Compute IPv4 subnet broadcast address (ip | ^mask)
			if len(ipn.Mask) == 4 {
				bcast := make(net.IP, 4)
				for i := 0; i < 4; i++ {
					bcast[i] = ip4[i] | ^ipn.Mask[i]
				}
				_, _ = c.WriteToUDP(pkt, &net.UDPAddr{IP: bcast, Port: lanBeaconPort})
			}
			_, _ = c.WriteToUDP(pkt, &net.UDPAddr{IP: net.IPv4bcast, Port: lanBeaconPort})
			_ = c.Close()
		}
	}
}

func appendDNSName(dst []byte, name string) []byte {
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		dst = append(dst, byte(len(label)))
		dst = append(dst, label...)
	}
	return append(dst, 0)
}

func readDNSName(pkt []byte, off int) (string, int, error) {
	var parts []string
	for off < len(pkt) {
		n := int(pkt[off])
		if n == 0 {
			return strings.Join(parts, "."), off + 1, nil
		}
		if n&0xc0 == 0xc0 { // pointer not supported in minimal parser
			return "", 0, errors.New("compressed DNS name unsupported")
		}
		off++
		if off+n > len(pkt) {
			return "", 0, errors.New("truncated label")
		}
		parts = append(parts, string(pkt[off:off+n]))
		off += n
	}
	return "", 0, errors.New("unterminated DNS name")
}

func parseTXTRecord(b []byte) map[string]string {
	out := make(map[string]string)
	for i := 0; i < len(b); {
		n := int(b[i])
		i++
		if i+n > len(b) {
			break
		}
		entry := string(b[i : i+n])
		i += n
		if k, v, ok := strings.Cut(entry, "="); ok {
			out[k] = v
		}
	}
	return out
}

// --- Tier 2: Tailnet LocalAPI Discovery ---

type tailscaleStatus struct {
	BackendState string `json:"BackendState"`
	Peer         map[string]struct {
		ID           string   `json:"ID"`
		HostName     string   `json:"HostName"`
		DNSName      string   `json:"DNSName"`
		TailscaleIPs []string `json:"TailscaleIPs"`
		Online       bool     `json:"Online"`
	} `json:"Peer"`
}

// DiscoverTailnet queries the local tailscaled Unix socket or localhost:41642
// (GET /localapi/v0/status) with zero API keys and returns online tailnet peers.
func DiscoverTailnet(ctx context.Context, socketPath string, defaultPort int) ([]Peer, error) {
	if defaultPort <= 0 {
		defaultPort = DefaultPort
	}
	candidates := []string{}
	if socketPath != "" {
		candidates = append(candidates, socketPath)
	}
	candidates = append(candidates,
		"/var/run/tailscale/tailscaled.sock",
		"http://127.0.0.1:41642",
	)

	var lastErr error
	for _, target := range candidates {
		peers, err := queryLocalAPI(ctx, target, defaultPort)
		if err == nil {
			return peers, nil
		}
		lastErr = err
	}
	// Fallback to local `tailscale status --json` CLI (handles macOS App Store / sandboxed tailscaled).
	if peers, err := discoverTailnetCLI(ctx, defaultPort); err == nil {
		return peers, nil
	}
	return nil, lastErr
}

func discoverTailnetCLI(ctx context.Context, defaultPort int) ([]Peer, error) {
	bins := []string{"tailscale", "/Applications/Tailscale.app/Contents/MacOS/Tailscale"}
	if home, err := os.UserHomeDir(); err == nil {
		bins = append(bins, filepath.Join(home, ".local", "bin", "tailscale"))
	}
	var binPath string
	for _, b := range bins {
		if p, err := exec.LookPath(b); err == nil {
			binPath = p
			break
		}
	}
	if binPath == "" {
		return nil, errors.New("tailscale CLI not found")
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, binPath, "status", "--json")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var st tailscaleStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, err
	}
	return tailscaleStatusToPeers(st, defaultPort), nil
}

func tailscaleStatusToPeers(st tailscaleStatus, defaultPort int) []Peer {
	if st.BackendState != "" && st.BackendState != "Running" {
		return nil
	}
	type candidate struct {
		fallbackID string
		name       string
		addr       string
	}
	var cands []candidate
	for _, tp := range st.Peer {
		if !tp.Online || len(tp.TailscaleIPs) == 0 {
			continue
		}
		ip := firstIPv4(tp.TailscaleIPs)
		if ip == "" {
			ip = tp.TailscaleIPs[0]
		}
		name := tp.HostName
		if name == "" {
			name = strings.TrimSuffix(tp.DNSName, ".")
		}
		cands = append(cands, candidate{
			fallbackID: "tailnet-" + tp.ID,
			name:       name,
			addr:       net.JoinHostPort(ip, strconv.Itoa(defaultPort)),
		})
	}
	if len(cands) == 0 {
		return nil
	}

	// Probe online Tailnet peers concurrently on /v1/info so only devices actually
	// running MeshSend appear, and so their real device_id deduplicates with LAN mDNS.
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		peers []Peer
	)
	for _, c := range cands {
		c := c
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, ok := probeMeshSendPeer(c.addr, 2*time.Second)
			if !ok {
				return
			}
			id := info.DeviceID
			if id == "" {
				id = c.fallbackID
			}
			name := info.DisplayName
			if name == "" {
				name = c.name
			}
			p := Peer{
				DeviceID:    id,
				DisplayName: name,
				Wired:       info.Wired,
				TailcatAddr: info.TailcatAddr,
				Endpoints: []Endpoint{{
					Kind: RouteTailnet,
					Addr: c.addr,
				}},
				LastSeen: time.Now(),
			}
			mu.Lock()
			peers = append(peers, p)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return peers
}

type peerInfoResponse struct {
	DeviceID    string `json:"device_id"`
	DisplayName string `json:"display_name"`
	Wired       bool   `json:"wired"`
	TailcatAddr string `json:"tailcat_addr"`
}

func probeMeshSendPeer(addr string, timeout time.Duration) (peerInfoResponse, bool) {
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: ClientTLSConfig(),
		},
		Timeout: timeout,
	}
	resp, err := client.Get("https://" + addr + "/v1/info")
	if err != nil {
		return peerInfoResponse{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return peerInfoResponse{}, false
	}
	var info peerInfoResponse
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil || info.DeviceID == "" {
		return peerInfoResponse{}, false
	}
	return info, true
}

func queryLocalAPI(ctx context.Context, target string, defaultPort int) ([]Peer, error) {
	var client *http.Client
	url := "http://local-tailscaled.sock/localapi/v0/status"
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		client = &http.Client{Timeout: 2 * time.Second}
		url = strings.TrimRight(target, "/") + "/localapi/v0/status"
	} else {
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", target)
			},
		}
		client = &http.Client{Transport: tr, Timeout: 2 * time.Second}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("localapi status %d", resp.StatusCode)
	}
	var st tailscaleStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return nil, err
	}
	return tailscaleStatusToPeers(st, defaultPort), nil
}

func firstIPv4(ips []string) string {
	for _, s := range ips {
		if ip := net.ParseIP(s); ip != nil && ip.To4() != nil {
			return s
		}
	}
	return ""
}

// --- Tier 3: Tailcat URI Helpers ---

// ParseTailcatURI parses "meshsend://tc..." QR URIs or raw "tc..." addresses.
// ponytail: Tailcat wire dialing (tsnet/tailcat pipe + --derpmap-url + --allow) is wired
// through a pluggable transport once Go modules are fetched.
func ParseTailcatURI(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "meshsend://")
	if strings.HasPrefix(s, "tc") && len(s) > 2 {
		return s, true
	}
	return "", false
}

// FormatTailcatURI formats a tc... address as a scannable meshsend:// URI.
func FormatTailcatURI(tcAddr string) string {
	return "meshsend://" + strings.TrimPrefix(strings.TrimSpace(tcAddr), "meshsend://")
}
