package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FileManifest describes one file in a transfer offer.
type FileManifest struct {
	Name        string   `json:"name"`
	Size        int64    `json:"size"`
	SHA256      string   `json:"sha256"`
	StartChunk  int      `json:"start_chunk"`
	ChunkCount  int      `json:"chunk_count"`
	ChunkHashes []string `json:"chunk_hashes"`
}

// OfferRequest is sent to POST /v1/offer to initiate or resume a transfer session.
type OfferRequest struct {
	SessionID    string         `json:"session_id"`
	SenderID     string         `json:"sender_id"`
	SenderName   string         `json:"sender_name"`
	PIN          string         `json:"pin,omitempty"`
	Mode         TransferMode   `json:"mode"`
	ChunkSize    int64          `json:"chunk_size,omitempty"`
	Text         string         `json:"text,omitempty"`
	Files        []FileManifest `json:"files,omitempty"`
	TotalChunks  int            `json:"total_chunks,omitempty"`
	RelayTargets []string       `json:"relay_targets,omitempty"`
	SwapPeers    []string       `json:"swap_peers,omitempty"`
	SwapToken    string         `json:"swap_token,omitempty"`
}

// OfferResponse is returned by POST /v1/offer.
type OfferResponse struct {
	Accepted   bool   `json:"accepted"`
	Reason     string `json:"reason,omitempty"`
	Token      string `json:"token,omitempty"`
	HaveChunks []int  `json:"have_chunks,omitempty"`
}

const (
	// MaxChunkSize caps per-chunk RAM buffering (total file size remains unlimited).
	MaxChunkSize     int64 = 16 * 1024 * 1024 // 16 MB per chunk
	chunkConcurrency       = 4                // concurrent chunks in flight per peer link
	maxPINFailures         = 5
	pinLockoutWindow       = 60 * time.Second
	sessionIdleTTL         = time.Hour
	tokenHeaderName        = "X-MeshSend-Token"
)

// Progress reports transfer progress to CLI or FFI callbacks.
type Progress struct {
	SessionID   string       `json:"session_id"`
	Mode        TransferMode `json:"mode"`
	Target      string       `json:"target"`
	BytesSent   int64        `json:"bytes_sent"`
	TotalBytes  int64        `json:"total_bytes"`
	ChunksDone  int          `json:"chunks_done"`
	TotalChunks int          `json:"total_chunks"`
}

// FileReceiveEvent reports incoming file transfer status and completed paths.
type FileReceiveEvent struct {
	SessionID   string   `json:"session_id"`
	Sender      string   `json:"sender"`
	Status      string   `json:"status"` // "receiving" or "completed"
	FileNames   []string `json:"file_names"`
	SavedPaths  []string `json:"saved_paths,omitempty"`
	ChunksDone  int      `json:"chunks_done"`
	TotalChunks int      `json:"total_chunks"`
	TotalBytes  int64    `json:"total_bytes"`
}

// OfferHandler decides whether to accept an incoming transfer offer.
type OfferHandler func(OfferRequest) (bool, string)

type rxSession struct {
	mu          sync.Mutex
	offer       OfferRequest
	token       string
	stagingDir  string
	have        map[int]bool
	chunkHashes map[int]string
	assembled   bool
	finalPaths  []string
	lastActive  time.Time
}

type pinAttemptState struct {
	failures    int
	lockedUntil time.Time
}

// Server is the MeshSend HTTP/1.1 + ephemeral TLS chunk receiver/relay server.
type Server struct {
	cfg           *Config
	onOffer       OfferHandler
	onText        func(senderName, text string)
	onFileEvent   func(FileReceiveEvent)
	httpSrv       *http.Server
	ln            net.Listener
	tcSrv         io.Closer
	certFP        string
	allowLoopback bool
	mu            sync.Mutex
	sessions      map[string]*rxSession
	pinAttempts   map[string]*pinAttemptState
}

// SetTextHandler registers a callback invoked when an accepted text offer arrives.
func (s *Server) SetTextHandler(fn func(senderName, text string)) {
	s.mu.Lock()
	s.onText = fn
	s.mu.Unlock()
}

// SetFileEventHandler registers a callback invoked on incoming file receive progress/completion.
func (s *Server) SetFileEventHandler(fn func(FileReceiveEvent)) {
	s.mu.Lock()
	s.onFileEvent = fn
	s.mu.Unlock()
}

func (s *Server) emitFileEvent(ev FileReceiveEvent) {
	s.mu.Lock()
	cb := s.onFileEvent
	s.mu.Unlock()
	if cb != nil {
		cb(ev)
	}
}

// NewServer creates a Server bound to cfg.
func NewServer(cfg *Config, onOffer OfferHandler) *Server {
	s := &Server{
		cfg:         cfg,
		onOffer:     onOffer,
		sessions:    make(map[string]*rxSession),
		pinAttempts: make(map[string]*pinAttemptState),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", s.handleInfo)
	mux.HandleFunc("POST /v1/offer", s.handleOffer)
	mux.HandleFunc("PUT /v1/chunk/{session}/{index}", s.handlePutChunk)
	mux.HandleFunc("GET /v1/chunk/{session}/{index}", s.handleGetChunk)
	mux.HandleFunc("POST /v1/swap/{session}", s.handleSwap)
	mux.HandleFunc("POST /v1/relay/{session}", s.handleRelay)
	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
	}
	return s
}

// Start listens on addr (e.g. ":53317" or "127.0.0.1:0") with ephemeral TLS 1.3.
func (s *Server) Start(addr string) (string, error) {
	tlsCfg, fp, err := GenerateEphemeralTLSConfig()
	if err != nil {
		return "", err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", err
	}
	s.certFP = fp
	s.cfg.CertFP = fp
	if host, _, err := net.SplitHostPort(addr); err == nil {
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			s.allowLoopback = true
		}
	}
	s.ln = tls.NewListener(ln, tlsCfg)
	go func() {
		_ = s.httpSrv.Serve(s.ln)
	}()
	return s.ln.Addr().String(), nil
}

// Addr returns the bound listener address, or empty if not started.
func (s *Server) Addr() string {
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// CertFingerprint returns the SHA-256 hex fingerprint of the ephemeral TLS certificate.
func (s *Server) CertFingerprint() string { return s.certFP }

// StartTailcat attaches a Tailcat WireGuard/DERP listener to this Server
// and returns the generated tc... address.
func (s *Server) StartTailcat(ctx context.Context) (string, error) {
	tcSrv, ln, tcAddr, err := StartTailcatListener(ctx, s.cfg)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.tcSrv = tcSrv
	s.mu.Unlock()
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return tcAddr, nil
}

// Close shuts down the server gracefully.
func (s *Server) Close(ctx context.Context) error {
	s.mu.Lock()
	tc := s.tcSrv
	s.tcSrv = nil
	s.mu.Unlock()
	if tc != nil {
		_ = tc.Close()
	}
	return s.httpSrv.Shutdown(ctx)
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	// Security: tailcat_addr is intentionally excluded from unauthenticated /v1/info.
	writeJSON(w, http.StatusOK, map[string]any{
		"device_id":    s.cfg.DeviceID,
		"display_name": s.cfg.DisplayName,
		"wired":        s.cfg.Wired,
		"cert_fp":      s.certFP,
		"pin_required": s.cfg.PIN != "",
	})
}

func (s *Server) handleOffer(w http.ResponseWriter, r *http.Request) {
	var req OfferRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, OfferResponse{Accepted: false, Reason: "invalid offer json"})
		return
	}
	if req.SessionID == "" || (len(req.Files) == 0 && req.Text == "") {
		writeJSON(w, http.StatusBadRequest, OfferResponse{Accepted: false, Reason: "missing required offer fields"})
		return
	}
	if len(req.Files) > 0 && (req.ChunkSize <= 0 || req.ChunkSize > MaxChunkSize) {
		writeJSON(w, http.StatusBadRequest, OfferResponse{Accepted: false, Reason: "invalid chunk_size"})
		return
	}
	if s.cfg.PIN != "" {
		ip := remoteIP(r.RemoteAddr)
		if s.isPINLocked(ip) {
			writeJSON(w, http.StatusTooManyRequests, OfferResponse{Accepted: false, Reason: "too many invalid PIN attempts; try again later"})
			return
		}
		if subtle.ConstantTimeCompare([]byte(req.PIN), []byte(s.cfg.PIN)) != 1 {
			s.recordPINFailure(ip)
			writeJSON(w, http.StatusForbidden, OfferResponse{Accepted: false, Reason: "invalid PIN"})
			return
		}
		s.resetPINFailures(ip)
	}
	for _, target := range req.SwapPeers {
		if !s.isAllowedPeerTarget(target) {
			writeJSON(w, http.StatusBadRequest, OfferResponse{Accepted: false, Reason: "invalid swap peer target"})
			return
		}
	}
	for _, target := range req.RelayTargets {
		if !s.isAllowedPeerTarget(target) {
			writeJSON(w, http.StatusBadRequest, OfferResponse{Accepted: false, Reason: "invalid relay target"})
			return
		}
	}
	for _, f := range req.Files {
		if _, err := sanitizeFileName(f.Name); err != nil {
			writeJSON(w, http.StatusBadRequest, OfferResponse{Accepted: false, Reason: err.Error()})
			return
		}
	}
	if s.onOffer != nil {
		if ok, reason := s.onOffer(req); !ok {
			if reason == "" {
				reason = "declined by receiver"
			}
			writeJSON(w, http.StatusOK, OfferResponse{Accepted: false, Reason: reason})
			return
		}
	}
	if req.Text != "" && len(req.Files) == 0 {
		s.mu.Lock()
		cb := s.onText
		s.mu.Unlock()
		if cb != nil {
			cb(req.SenderName, req.Text)
		}
		writeJSON(w, http.StatusOK, OfferResponse{Accepted: true})
		return
	}

	sess, err := s.getOrCreateSession(req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, OfferResponse{Accepted: false, Reason: err.Error()})
		return
	}

	sess.mu.Lock()
	have := make([]int, 0, len(sess.have))
	for idx := range sess.have {
		have = append(have, idx)
	}
	token := sess.token
	sess.lastActive = time.Now()
	sess.mu.Unlock()

	s.emitFileEvent(buildFileReceiveEvent(req, "receiving", len(have), nil))

	writeJSON(w, http.StatusOK, OfferResponse{Accepted: true, Token: token, HaveChunks: have})
}

func (s *Server) getOrCreateSession(req OfferRequest) (*rxSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneIdleSessionsLocked()
	if existing, ok := s.sessions[req.SessionID]; ok {
		return existing, nil
	}
	stagingDir := filepath.Join(s.cfg.OutputDir, ".meshsend-staging", sanitizeID(req.SessionID))
	if err := os.MkdirAll(stagingDir, 0o700); err != nil {
		return nil, err
	}
	hashes := make(map[int]string, req.TotalChunks)
	for _, f := range req.Files {
		for i, h := range f.ChunkHashes {
			hashes[f.StartChunk+i] = h
		}
	}
	// Scan any already-staged chunks on disk for reconnect/resume support.
	have := make(map[int]bool)
	if entries, err := os.ReadDir(stagingDir); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "chunk-") {
				if idx, err := strconv.Atoi(strings.TrimPrefix(e.Name(), "chunk-")); err == nil {
					if data, err := os.ReadFile(filepath.Join(stagingDir, e.Name())); err == nil {
						if expected, ok := hashes[idx]; ok && sha256Hex(data) == expected {
							have[idx] = true
						}
					}
				}
			}
		}
	}
	sess := &rxSession{
		offer:       req,
		token:       NewUUIDv4(),
		stagingDir:  stagingDir,
		have:        have,
		chunkHashes: hashes,
		lastActive:  time.Now(),
	}
	s.sessions[req.SessionID] = sess
	return sess, nil
}

func (s *Server) pruneIdleSessionsLocked() {
	cutoff := time.Now().Add(-sessionIdleTTL)
	for id, sess := range s.sessions {
		sess.mu.Lock()
		stale := sess.lastActive.Before(cutoff)
		dir := sess.stagingDir
		sess.mu.Unlock()
		if stale {
			_ = os.RemoveAll(dir)
			delete(s.sessions, id)
		}
	}
}

func (s *Server) authorizeSession(r *http.Request, sess *rxSession, allowSwapToken bool) bool {
	got := r.Header.Get(tokenHeaderName)
	if got == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(sess.token)) == 1 {
		return true
	}
	if allowSwapToken && sess.offer.SwapToken != "" &&
		subtle.ConstantTimeCompare([]byte(got), []byte(sess.offer.SwapToken)) == 1 {
		return true
	}
	return false
}

func (s *Server) isPINLocked(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.pinAttempts[ip]
	if !ok {
		return false
	}
	if time.Now().After(st.lockedUntil) && st.failures >= maxPINFailures {
		delete(s.pinAttempts, ip)
		return false
	}
	return !st.lockedUntil.IsZero() && time.Now().Before(st.lockedUntil)
}

func (s *Server) recordPINFailure(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.pinAttempts[ip]
	if !ok {
		st = &pinAttemptState{}
		s.pinAttempts[ip] = st
	}
	st.failures++
	if st.failures >= maxPINFailures {
		st.lockedUntil = time.Now().Add(pinLockoutWindow)
	}
}

func (s *Server) resetPINFailures(ip string) {
	s.mu.Lock()
	delete(s.pinAttempts, ip)
	s.mu.Unlock()
}

// isAllowedPeerTarget rejects SSRF targets (link-local/metadata, multicast, unspecified,
// and loopback unless the server itself is bound to loopback for local tests).
func (s *Server) isAllowedPeerTarget(raw string) bool {
	if _, ok := ParseTailcatURI(raw); ok {
		return true
	}
	host, portStr, err := net.SplitHostPort(raw)
	if err != nil || host == "" {
		return false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false // require concrete IP (prevents DNS rebinding SSRF)
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}
	if ip.IsLoopback() && !s.allowLoopback {
		return false
	}
	return true
}

func remoteIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

func (s *Server) handlePutChunk(w http.ResponseWriter, r *http.Request) {
	sessID := r.PathValue("session")
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || idx < 0 {
		http.Error(w, "invalid chunk index", http.StatusBadRequest)
		return
	}
	sess := s.getSession(sessID)
	if sess == nil {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}
	if !s.authorizeSession(r, sess, false) {
		http.Error(w, "unauthorized session token", http.StatusUnauthorized)
		return
	}
	expectedHash, ok := sess.chunkHashes[idx]
	if !ok {
		http.Error(w, "chunk index out of range", http.StatusBadRequest)
		return
	}

	maxChunk := sess.offer.ChunkSize + 1024
	data, err := io.ReadAll(io.LimitReader(r.Body, maxChunk))
	if err != nil {
		http.Error(w, "read body failed", http.StatusBadRequest)
		return
	}
	if sha256Hex(data) != expectedHash {
		http.Error(w, "chunk checksum mismatch", http.StatusUnprocessableEntity)
		return
	}

	if err := s.storeChunk(sess, idx, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetChunk(w http.ResponseWriter, r *http.Request) {
	sessID := r.PathValue("session")
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil || idx < 0 {
		http.Error(w, "invalid chunk index", http.StatusBadRequest)
		return
	}
	sess := s.getSession(sessID)
	if sess == nil {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}
	if !s.authorizeSession(r, sess, true) {
		http.Error(w, "unauthorized session token", http.StatusUnauthorized)
		return
	}
	p := filepath.Join(sess.stagingDir, fmt.Sprintf("chunk-%d", idx))
	data, err := os.ReadFile(p)
	if err != nil {
		http.Error(w, "chunk not available", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// handleSwap runs live pipelined chunk swapping for ModeStripeAndSwap.
// It runs concurrently while the sender is still uploading stripes: if a sibling peer
// hasn't received a chunk yet (404), it backs off briefly and retries until available.
func (s *Server) handleSwap(w http.ResponseWriter, r *http.Request) {
	sess := s.getSession(r.PathValue("session"))
	if sess == nil {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}
	if !s.authorizeSession(r, sess, false) {
		http.Error(w, "unauthorized session token", http.StatusUnauthorized)
		return
	}
	nPeers := len(sess.offer.SwapPeers)
	if nPeers == 0 {
		http.Error(w, "no swap peers configured", http.StatusBadRequest)
		return
	}

	// Determine which chunks this peer needs to fetch from siblings (any chunk not yet owned).
	// If this peer is index `selfIdx` in SwapPeers, skip its own stripe indices (sender pushes those).
	selfIdx := -1
	if selfHeader := r.Header.Get("X-MeshSend-Peer-Index"); selfHeader != "" {
		if parsed, err := strconv.Atoi(selfHeader); err == nil && parsed >= 0 && parsed < nPeers {
			selfIdx = parsed
		}
	}

	var missing []int
	for idx := 0; idx < sess.offer.TotalChunks; idx++ {
		if selfIdx >= 0 && idx%nPeers == selfIdx {
			continue
		}
		sess.mu.Lock()
		already := sess.have[idx]
		sess.mu.Unlock()
		if !already {
			missing = append(missing, idx)
		}
	}
	if len(missing) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Open one reusable peerConn per sibling owner.
	peerConns := make([]*peerConn, nPeers)
	defer func() {
		for _, c := range peerConns {
			if c != nil {
				c.Close()
			}
		}
	}()
	for i, owner := range sess.offer.SwapPeers {
		if i == selfIdx {
			continue
		}
		ep := Endpoint{Kind: RouteTailnet, Addr: owner}
		if tc, ok := ParseTailcatURI(owner); ok {
			ep = Endpoint{Kind: RouteTailcatP2P, Addr: tc}
		}
		c, err := openPeerConn(ep, s.cfg)
		if err != nil {
			http.Error(w, fmt.Sprintf("swap dial %s: %v", owner, err), http.StatusBadGateway)
			return
		}
		peerConns[i] = c
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	jobs := make(chan int, len(missing))
	for _, idx := range missing {
		jobs <- idx
	}
	close(jobs)

	workers := chunkConcurrency
	if len(missing) < workers {
		workers = len(missing)
	}
	var (
		wg      sync.WaitGroup
		errOnce sync.Once
		firstEr error
	)
	setErr := func(err error) {
		errOnce.Do(func() {
			firstEr = err
			cancel()
		})
	}

	for wkr := 0; wkr < workers; wkr++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				sess.mu.Lock()
				already := sess.have[idx]
				sess.mu.Unlock()
				if already {
					continue
				}
				ownerIdx := idx % nPeers
				peerC := peerConns[ownerIdx]
				if peerC == nil {
					continue
				}
				data, err := fetchSwapChunkWithWait(ctx, peerC, sess, idx)
				if err != nil {
					setErr(err)
					return
				}
				if err := s.storeChunk(sess, idx, data); err != nil {
					setErr(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if firstEr != nil {
		http.Error(w, firstEr.Error(), http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// fetchSwapChunkWithWait polls a sibling peer for chunk idx while the sender is
// still uploading stripes, retrying briefly on 404 until the chunk lands.
func fetchSwapChunkWithWait(ctx context.Context, peerC *peerConn, sess *rxSession, idx int) ([]byte, error) {
	url := fmt.Sprintf("%s/v1/chunk/%s/%d", peerC.baseURL, sess.offer.SessionID, idx)
	deadline := time.Now().Add(2 * time.Minute)
	wait := 40 * time.Millisecond

	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		if sess.offer.SwapToken != "" {
			req.Header.Set(tokenHeaderName, sess.offer.SwapToken)
		}
		resp, err := peerC.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("swap fetch %d from %s: %w", idx, peerC.label, err)
		}
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("swap fetch %d timed out waiting for sibling", idx)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
			if wait < 250*time.Millisecond {
				wait += 30 * time.Millisecond
			}
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, sess.offer.ChunkSize+1024))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("swap fetch %d status %d", idx, resp.StatusCode)
		}
		if sha256Hex(data) != sess.chunkHashes[idx] {
			return nil, fmt.Errorf("swap chunk %d hash mismatch", idx)
		}
		return data, nil
	}
}

// handleRelay triggers a ModeHubRelay LAN hub to fan out assembled files to remote RelayTargets.
func (s *Server) handleRelay(w http.ResponseWriter, r *http.Request) {
	sess := s.getSession(r.PathValue("session"))
	if sess == nil {
		http.Error(w, "unknown session", http.StatusNotFound)
		return
	}
	if !s.authorizeSession(r, sess, false) {
		http.Error(w, "unauthorized session token", http.StatusUnauthorized)
		return
	}
	sess.mu.Lock()
	assembled := sess.assembled
	paths := append([]string(nil), sess.finalPaths...)
	targets := append([]string(nil), sess.offer.RelayTargets...)
	sess.mu.Unlock()

	if !assembled {
		http.Error(w, "hub transfer incomplete", http.StatusConflict)
		return
	}
	peers := make([]Peer, 0, len(targets))
	for _, addr := range targets {
		peers = append(peers, Peer{
			DeviceID:    addr,
			DisplayName: addr,
			Endpoints:   []Endpoint{{Kind: RouteTailnet, Addr: addr}},
		})
	}
	if err := SendFiles(r.Context(), s.cfg, paths, peers, SendOptions{ForceMode: ModeDirect}); err != nil {
		http.Error(w, fmt.Sprintf("hub relay fan-out failed: %v", err), http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) storeChunk(sess *rxSession, idx int, data []byte) error {
	sess.mu.Lock()
	chunkPath := filepath.Join(sess.stagingDir, fmt.Sprintf("chunk-%d", idx))
	tmp := chunkPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		sess.mu.Unlock()
		return err
	}
	if err := os.Rename(tmp, chunkPath); err != nil {
		sess.mu.Unlock()
		return err
	}
	sess.have[idx] = true
	chunksDone := len(sess.have)
	offer := sess.offer

	var completedPaths []string
	if !sess.assembled && chunksDone == sess.offer.TotalChunks {
		paths, err := s.assembleSessionLocked(sess)
		if err != nil {
			sess.mu.Unlock()
			return err
		}
		sess.assembled = true
		sess.finalPaths = paths
		completedPaths = append([]string(nil), paths...)
		// Keep staging chunks for ModeStripeAndSwap so siblings can finish pulling.
		if sess.offer.Mode != ModeStripeAndSwap {
			_ = os.RemoveAll(sess.stagingDir)
		}
	}
	sess.mu.Unlock()

	if len(completedPaths) > 0 {
		s.emitFileEvent(buildFileReceiveEvent(offer, "completed", chunksDone, completedPaths))
	} else {
		s.emitFileEvent(buildFileReceiveEvent(offer, "receiving", chunksDone, nil))
	}
	return nil
}

func buildFileReceiveEvent(offer OfferRequest, status string, chunksDone int, savedPaths []string) FileReceiveEvent {
	names := make([]string, 0, len(offer.Files))
	var totalBytes int64
	for _, f := range offer.Files {
		names = append(names, f.Name)
		totalBytes += f.Size
	}
	return FileReceiveEvent{
		SessionID:   offer.SessionID,
		Sender:      offer.SenderName,
		Status:      status,
		FileNames:   names,
		SavedPaths:  savedPaths,
		ChunksDone:  chunksDone,
		TotalChunks: offer.TotalChunks,
		TotalBytes:  totalBytes,
	}
}

func (s *Server) assembleSessionLocked(sess *rxSession) ([]string, error) {
	if err := os.MkdirAll(s.cfg.OutputDir, 0o755); err != nil {
		return nil, err
	}
	var paths []string
	for _, f := range sess.offer.Files {
		name, err := sanitizeFileName(f.Name)
		if err != nil {
			return nil, err
		}
		dstPath := uniqueFilePath(s.cfg.OutputDir, name)
		tmpPath := dstPath + ".meshsend.tmp"
		out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, err
		}
		h := sha256.New()
		w := io.MultiWriter(out, h)
		for i := 0; i < f.ChunkCount; i++ {
			chunkPath := filepath.Join(sess.stagingDir, fmt.Sprintf("chunk-%d", f.StartChunk+i))
			b, err := os.ReadFile(chunkPath)
			if err != nil {
				out.Close()
				_ = os.Remove(tmpPath)
				return nil, err
			}
			if _, err := w.Write(b); err != nil {
				out.Close()
				_ = os.Remove(tmpPath)
				return nil, err
			}
		}
		if err := out.Close(); err != nil {
			_ = os.Remove(tmpPath)
			return nil, err
		}
		if hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
			_ = os.Remove(tmpPath)
			return nil, fmt.Errorf("file %s checksum mismatch after assembly", name)
		}
		if err := os.Rename(tmpPath, dstPath); err != nil {
			_ = os.Remove(tmpPath)
			return nil, err
		}
		paths = append(paths, dstPath)
	}
	return paths, nil
}

func (s *Server) getSession(id string) *rxSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

// --- Sender ---

// SendOptions configures a SendFiles invocation.
type SendOptions struct {
	SessionID  string // optional; reuse to resume an interrupted transfer
	PIN        string
	ForceMode  TransferMode // optional override for testing or CLI --mode
	OnProgress func(Progress)
}

type chunkRef struct {
	fileIdx int
	offset  int64
	length  int64
}

// SendText sends a UTF-8 text payload directly to one or more target peers.
func SendText(ctx context.Context, cfg *Config, text string, targets []Peer, opts SendOptions) error {
	if text == "" {
		return errors.New("empty text payload")
	}
	if len(targets) == 0 {
		return errors.New("no target peers specified")
	}
	sessionID := opts.SessionID
	if sessionID == "" {
		sessionID = NewUUIDv4()
	}
	offer := OfferRequest{
		SessionID:  sessionID,
		SenderID:   cfg.DeviceID,
		SenderName: cfg.DisplayName,
		PIN:        opts.PIN,
		Mode:       ModeDirect,
		Text:       text,
	}
	var wg sync.WaitGroup
	errCh := make(chan error, len(targets))
	for _, peer := range targets {
		peer := peer
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, _, err := dialAndOffer(ctx, cfg, peer, offer)
			if err != nil {
				errCh <- fmt.Errorf("%s: %w", peer.DisplayName, err)
				return
			}
			defer conn.Close()
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		return err
	}
	return nil
}

// SendFiles transfers filePaths to targets using MeshSend's route priority and
// automatic multi-send mode selection (ModeDirect, ModeHubRelay, ModeStripeAndSwap).
func SendFiles(ctx context.Context, cfg *Config, filePaths []string, targets []Peer, opts SendOptions) error {
	if len(filePaths) == 0 {
		return errors.New("no files specified")
	}
	if len(targets) == 0 {
		return errors.New("no target peers specified")
	}
	chunkSize := cfg.ChunkSize
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}

	manifests, refs, totalBytes, err := buildManifest(filePaths, chunkSize)
	if err != nil {
		return err
	}

	sessionID := opts.SessionID
	if sessionID == "" {
		sessionID = NewUUIDv4()
	}

	mode, hubIdx := SelectTransferMode(totalBytes, targets)
	if opts.ForceMode != "" {
		mode = opts.ForceMode
		if mode == ModeHubRelay && hubIdx == -1 {
			hubIdx = 0
		}
	}

	baseOffer := OfferRequest{
		SessionID:   sessionID,
		SenderID:    cfg.DeviceID,
		SenderName:  cfg.DisplayName,
		PIN:         opts.PIN,
		Mode:        mode,
		ChunkSize:   chunkSize,
		Files:       manifests,
		TotalChunks: len(refs),
	}

	switch mode {
	case ModeHubRelay:
		return sendHubRelay(ctx, cfg, baseOffer, filePaths, refs, totalBytes, targets, hubIdx, opts.OnProgress)
	case ModeStripeAndSwap:
		return sendStripeAndSwap(ctx, cfg, baseOffer, filePaths, refs, totalBytes, targets, opts.OnProgress)
	default:
		return sendDirectFanOut(ctx, cfg, baseOffer, filePaths, refs, totalBytes, targets, opts.OnProgress)
	}
}

func sendDirectFanOut(ctx context.Context, cfg *Config, offer OfferRequest, filePaths []string, refs []chunkRef, totalBytes int64, targets []Peer, onProgress func(Progress)) error {
	var wg sync.WaitGroup
	errCh := make(chan error, len(targets))
	for _, peer := range targets {
		peer := peer
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, resp, err := dialAndOffer(ctx, cfg, peer, offer)
			if err != nil {
				errCh <- fmt.Errorf("%s: %w", peer.DisplayName, err)
				return
			}
			defer conn.Close()
			have := toSet(resp.HaveChunks)
			if err := uploadChunks(ctx, conn, offer, filePaths, refs, allIndices(len(refs)), have, totalBytes, onProgress); err != nil {
				errCh <- fmt.Errorf("%s: %w", peer.DisplayName, err)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		return err
	}
	return nil
}

func sendHubRelay(ctx context.Context, cfg *Config, offer OfferRequest, filePaths []string, refs []chunkRef, totalBytes int64, targets []Peer, hubIdx int, onProgress func(Progress)) error {
	hub := targets[hubIdx]
	var remoteAddrs []string
	for i, p := range targets {
		if i == hubIdx {
			continue
		}
		if ep, ok := p.BestEndpoint(); ok {
			remoteAddrs = append(remoteAddrs, ep.Addr)
		}
	}
	offer.RelayTargets = remoteAddrs

	hubConn, resp, err := dialAndOffer(ctx, cfg, hub, offer)
	if err != nil {
		return fmt.Errorf("hub %s: %w", hub.DisplayName, err)
	}
	defer hubConn.Close()
	if err := uploadChunks(ctx, hubConn, offer, filePaths, refs, allIndices(len(refs)), toSet(resp.HaveChunks), totalBytes, onProgress); err != nil {
		return fmt.Errorf("hub upload %s: %w", hub.DisplayName, err)
	}

	// Trigger hub fan-out to remote peers.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/v1/relay/%s", hubConn.baseURL, offer.SessionID), nil)
	if err != nil {
		return err
	}
	if hubConn.token != "" {
		req.Header.Set(tokenHeaderName, hubConn.token)
	}
	r, err := hubConn.client.Do(req)
	if err != nil {
		return fmt.Errorf("trigger hub relay: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1024))
		return fmt.Errorf("hub relay failed (%d): %s", r.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func sendStripeAndSwap(ctx context.Context, cfg *Config, offer OfferRequest, filePaths []string, refs []chunkRef, totalBytes int64, targets []Peer, onProgress func(Progress)) error {
	// Resolve best reachable address for each target first so SwapPeers is consistent.
	addrs := make([]string, len(targets))
	for i, p := range targets {
		ep, ok := p.BestEndpoint()
		if !ok {
			return fmt.Errorf("peer %s has no reachable endpoint", p.DisplayName)
		}
		addrs[i] = ep.Addr
	}
	offer.SwapPeers = addrs
	offer.SwapToken = NewUUIDv4()

	// Send offer to all peers.
	conns := make([]*peerConn, len(targets))
	haveByPeer := make([]map[int]bool, len(targets))
	defer func() {
		for _, c := range conns {
			if c != nil {
				c.Close()
			}
		}
	}()
	for i, p := range targets {
		conn, resp, err := dialAndOffer(ctx, cfg, p, offer)
		if err != nil {
			return fmt.Errorf("offer %s: %w", p.DisplayName, err)
		}
		conns[i] = conn
		addrs[i] = conn.label
		haveByPeer[i] = toSet(resp.HaveChunks)
	}

	// Upload each chunk exactly ONCE round-robin across targets (1x total sender upload)
	// AND start sibling chunk swapping concurrently (pipelined BitTorrent-style mesh).
	stripes := make([][]int, len(targets))
	for idx := range refs {
		owner := idx % len(targets)
		stripes[owner] = append(stripes[owner], idx)
	}

	pipeCtx, pipeCancel := context.WithCancel(ctx)
	defer pipeCancel()

	var (
		uploadWg sync.WaitGroup
		swapWg   sync.WaitGroup
	)
	uploadErrCh := make(chan error, len(targets))
	swapErrCh := make(chan error, len(targets))

	// Launch live swap listeners on all peers concurrently with the sender's upload.
	for i, conn := range conns {
		i, conn := i, conn
		swapWg.Add(1)
		go func() {
			defer swapWg.Done()
			req, err := http.NewRequestWithContext(pipeCtx, http.MethodPost, fmt.Sprintf("%s/v1/swap/%s", conn.baseURL, offer.SessionID), nil)
			if err != nil {
				swapErrCh <- err
				return
			}
			if conn.token != "" {
				req.Header.Set(tokenHeaderName, conn.token)
			}
			req.Header.Set("X-MeshSend-Peer-Index", strconv.Itoa(i))
			resp, err := conn.client.Do(req)
			if err != nil {
				swapErrCh <- fmt.Errorf("swap %s: %w", conn.label, err)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusNoContent {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
				swapErrCh <- fmt.Errorf("swap %s failed (%d): %s", conn.label, resp.StatusCode, strings.TrimSpace(string(body)))
			}
		}()
	}

	// Upload each peer's stripe concurrently.
	for i, conn := range conns {
		i, conn := i, conn
		uploadWg.Add(1)
		go func() {
			defer uploadWg.Done()
			if err := uploadChunks(pipeCtx, conn, offer, filePaths, refs, stripes[i], haveByPeer[i], totalBytes, onProgress); err != nil {
				uploadErrCh <- fmt.Errorf("stripe %s: %w", conn.label, err)
				pipeCancel()
			}
		}()
	}

	uploadWg.Wait()
	close(uploadErrCh)
	for err := range uploadErrCh {
		swapWg.Wait()
		return err
	}

	swapWg.Wait()
	close(swapErrCh)
	var swapErr error
	for err := range swapErrCh {
		swapErr = err
		break
	}
	if swapErr != nil {
		// If the user cancelled/paused, don't fall back.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Automatic fallback: peers couldn't reach each other directly, so finish uploading
		// only the remaining missing chunks directly (reusing the same SessionID).
		directOffer := offer
		directOffer.Mode = ModeDirect
		return sendDirectFanOut(ctx, cfg, directOffer, filePaths, refs, totalBytes, targets, onProgress)
	}
	return nil
}

type peerConn struct {
	client  *http.Client
	baseURL string
	label   string
	token   string
	closeFn func() error
}

func (c *peerConn) Close() {
	if c != nil && c.closeFn != nil {
		_ = c.closeFn()
	}
}

func openPeerConn(ep Endpoint, cfg *Config) (*peerConn, error) {
	if ep.Kind == RouteTailcatP2P || ep.Kind == RouteDERP {
		client, closeFn, err := NewTailcatHTTPClient(ep.Addr, cfg)
		if err != nil {
			return nil, err
		}
		return &peerConn{
			client:  client,
			baseURL: "http://tailcat",
			label:   ep.Addr,
			closeFn: closeFn,
		}, nil
	}
	return &peerConn{
		client:  newMeshHTTPClientWithPin(ep.CertFP),
		baseURL: "https://" + ep.Addr,
		label:   ep.Addr,
	}, nil
}

// dialAndOffer tries a peer's endpoints in strict RoutePriority order (LAN -> Tailnet -> Tailcat -> DERP).
func dialAndOffer(ctx context.Context, cfg *Config, peer Peer, offer OfferRequest) (*peerConn, OfferResponse, error) {
	eps := peer.EndpointsByPriority()
	if len(eps) == 0 {
		return nil, OfferResponse{}, errors.New("no endpoints available")
	}
	body, err := json.Marshal(offer)
	if err != nil {
		return nil, OfferResponse{}, err
	}
	var lastErr error
	for _, ep := range eps {
		conn, err := openPeerConn(ep, cfg)
		if err != nil {
			lastErr = err
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, conn.baseURL+"/v1/offer", bytes.NewReader(body))
		if err != nil {
			conn.Close()
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := conn.client.Do(req)
		if err != nil {
			conn.Close()
			lastErr = err
			continue
		}
		var out OfferResponse
		decErr := json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if decErr != nil {
			conn.Close()
			lastErr = decErr
			continue
		}
		if !out.Accepted {
			conn.Close()
			return nil, out, fmt.Errorf("offer rejected: %s", out.Reason)
		}
		conn.token = out.Token
		return conn, out, nil
	}
	return nil, OfferResponse{}, fmt.Errorf("all routes failed: %w", lastErr)
}

func uploadChunks(ctx context.Context, conn *peerConn, offer OfferRequest, filePaths []string, refs []chunkRef, indices []int, have map[int]bool, totalBytes int64, onProgress func(Progress)) error {
	var (
		progMu  sync.Mutex
		sent    int64
		done    int
		pending []int
	)
	for _, idx := range indices {
		if have[idx] {
			sent += refs[idx].length
			done++
		} else {
			pending = append(pending, idx)
		}
	}
	if done > 0 && onProgress != nil {
		onProgress(Progress{
			SessionID:   offer.SessionID,
			Mode:        offer.Mode,
			Target:      conn.label,
			BytesSent:   sent,
			TotalBytes:  totalBytes,
			ChunksDone:  done,
			TotalChunks: len(indices),
		})
	}
	if len(pending) == 0 {
		return nil
	}

	wCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan int, len(pending))
	for _, idx := range pending {
		jobs <- idx
	}
	close(jobs)

	workers := chunkConcurrency
	if len(pending) < workers {
		workers = len(pending)
	}

	var (
		wg      sync.WaitGroup
		errOnce sync.Once
		firstEr error
	)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if wCtx.Err() != nil {
					return
				}
				ref := refs[idx]
				buf := make([]byte, ref.length)
				f, err := os.Open(filePaths[ref.fileIdx])
				if err != nil {
					errOnce.Do(func() { firstEr = err; cancel() })
					return
				}
				_, err = f.ReadAt(buf, ref.offset)
				f.Close()
				if err != nil && !errors.Is(err, io.EOF) {
					errOnce.Do(func() { firstEr = err; cancel() })
					return
				}
				url := fmt.Sprintf("%s/v1/chunk/%s/%d", conn.baseURL, offer.SessionID, idx)
				req, err := http.NewRequestWithContext(wCtx, http.MethodPut, url, bytes.NewReader(buf))
				if err != nil {
					errOnce.Do(func() { firstEr = err; cancel() })
					return
				}
				if conn.token != "" {
					req.Header.Set(tokenHeaderName, conn.token)
				}
				req.ContentLength = int64(len(buf))
				resp, err := conn.client.Do(req)
				if err != nil {
					errOnce.Do(func() { firstEr = err; cancel() })
					return
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusNoContent {
					errOnce.Do(func() {
						firstEr = fmt.Errorf("chunk %d rejected with status %d", idx, resp.StatusCode)
						cancel()
					})
					return
				}
				progMu.Lock()
				sent += ref.length
				done++
				curSent, curDone := sent, done
				progMu.Unlock()
				if onProgress != nil {
					onProgress(Progress{
						SessionID:   offer.SessionID,
						Mode:        offer.Mode,
						Target:      conn.label,
						BytesSent:   curSent,
						TotalBytes:  totalBytes,
						ChunksDone:  curDone,
						TotalChunks: len(indices),
					})
				}
			}
		}()
	}
	wg.Wait()
	if firstEr != nil {
		return firstEr
	}
	return ctx.Err()
}

func buildManifest(filePaths []string, chunkSize int64) ([]FileManifest, []chunkRef, int64, error) {
	var manifests []FileManifest
	var refs []chunkRef
	var totalBytes int64

	for fi, p := range filePaths {
		f, err := os.Open(p)
		if err != nil {
			return nil, nil, 0, err
		}
		info, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, nil, 0, err
		}
		if info.IsDir() {
			f.Close()
			return nil, nil, 0, fmt.Errorf("%s is a directory", p)
		}
		fileHash := sha256.New()
		startChunk := len(refs)
		var chunkHashes []string
		buf := make([]byte, chunkSize)
		var offset int64
		for {
			n, rerr := io.ReadFull(f, buf)
			if n > 0 {
				chunk := buf[:n]
				fileHash.Write(chunk)
				chunkHashes = append(chunkHashes, sha256Hex(chunk))
				refs = append(refs, chunkRef{fileIdx: fi, offset: offset, length: int64(n)})
				offset += int64(n)
			}
			if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) {
				break
			}
			if rerr != nil {
				f.Close()
				return nil, nil, 0, rerr
			}
		}
		// Handle 0-byte files as 1 empty chunk so offer/assembly stays uniform.
		if len(chunkHashes) == 0 {
			chunkHashes = append(chunkHashes, sha256Hex(nil))
			refs = append(refs, chunkRef{fileIdx: fi, offset: 0, length: 0})
		}
		f.Close()

		manifests = append(manifests, FileManifest{
			Name:        filepath.Base(p),
			Size:        info.Size(),
			SHA256:      hex.EncodeToString(fileHash.Sum(nil)),
			StartChunk:  startChunk,
			ChunkCount:  len(chunkHashes),
			ChunkHashes: chunkHashes,
		})
		totalBytes += info.Size()
	}
	return manifests, refs, totalBytes, nil
}

func newMeshHTTPClient() *http.Client {
	return newMeshHTTPClientWithPin("")
}

func newMeshHTTPClientWithPin(expectedFP string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: ClientTLSConfigWithPin(expectedFP),
		},
		Timeout: 5 * time.Minute,
	}
}

// uniqueFilePath returns dir/name if unused, otherwise dir/stem (1).ext, dir/stem (2).ext, etc.
// Prevents silently overwriting existing files in the download folder.
func uniqueFilePath(dir, name string) string {
	candidate := filepath.Join(dir, name)
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		alt := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(alt); errors.Is(err, os.ErrNotExist) {
			return alt
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%s%s", stem, NewUUIDv4()[:8], ext))
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func sanitizeFileName(name string) (string, error) {
	base := filepath.Base(name)
	if base == "" || base == "." || base == ".." || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("invalid filename: %q", name)
	}
	return base, nil
}

func sanitizeID(id string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, id)
}

func allIndices(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func toSet(xs []int) map[int]bool {
	m := make(map[int]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
