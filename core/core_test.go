package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestPeerDeduplicationAndRoutePriority(t *testing.T) {
	reg := NewPeerRegistry()
	id := NewUUIDv4()

	reg.Upsert(Peer{
		DeviceID:    id,
		DisplayName: "MacBook",
		Endpoints:   []Endpoint{{Kind: RouteTailnet, Addr: "100.64.0.2:53317"}},
	})
	reg.Upsert(Peer{
		DeviceID:    id,
		DisplayName: "MacBook",
		Wired:       true,
		Endpoints: []Endpoint{
			{Kind: RouteDERP, Addr: "derp://node1"},
			{Kind: RouteLAN, Addr: "192.168.1.10:53317", Wired: true},
		},
	})

	peers := reg.List()
	if len(peers) != 1 {
		t.Fatalf("expected 1 deduplicated peer, got %d", len(peers))
	}
	best, ok := peers[0].BestEndpoint()
	if !ok || best.Kind != RouteLAN {
		t.Fatalf("expected best endpoint LAN, got %+v", best)
	}
	if len(peers[0].Endpoints) != 3 {
		t.Fatalf("expected 3 merged endpoints, got %d", len(peers[0].Endpoints))
	}

	// Stale peer older than TTL must be pruned on List()
	reg.Upsert(Peer{
		DeviceID:    "stale-peer",
		DisplayName: "Dead-Node",
		Endpoints:   []Endpoint{{Kind: RouteLAN, Addr: "192.168.1.99:53317"}},
		LastSeen:    peers[0].LastSeen.Add(-DefaultPeerTTL - 1),
	})
	if got := reg.List(); len(got) != 1 {
		t.Fatalf("expected stale peer to be pruned, got %d peers", len(got))
	}
}

func TestSelectTransferMode(t *testing.T) {
	lanWifi := Peer{DeviceID: "1", Endpoints: []Endpoint{{Kind: RouteLAN, Addr: "10.0.0.1:53317"}}}
	lanWired := Peer{DeviceID: "2", Wired: true, Endpoints: []Endpoint{{Kind: RouteLAN, Addr: "10.0.0.2:53317", Wired: true}}}
	remote1 := Peer{DeviceID: "3", Endpoints: []Endpoint{{Kind: RouteTailnet, Addr: "100.64.0.3:53317"}}}
	remote2 := Peer{DeviceID: "4", Endpoints: []Endpoint{{Kind: RouteTailcatP2P, Addr: "tc12345"}}}

	big := SmartMultiSendThreshold
	small := SmartMultiSendThreshold - 1

	if m, _ := SelectTransferMode(big, []Peer{remote1}); m != ModeDirect {
		t.Fatalf("1-to-1 must be ModeDirect, got %s", m)
	}
	if m, _ := SelectTransferMode(small, []Peer{remote1, remote2}); m != ModeDirect {
		t.Fatalf("<25MB must be ModeDirect, got %s", m)
	}
	if m, _ := SelectTransferMode(big, []Peer{lanWifi, lanWired}); m != ModeDirect {
		t.Fatalf("all-LAN must be ModeDirect, got %s", m)
	}
	if m, hub := SelectTransferMode(big, []Peer{lanWifi, remote1, lanWired}); m != ModeHubRelay || hub != 2 {
		t.Fatalf("mixed topology must pick wired LAN hub (idx 2), got mode=%s hub=%d", m, hub)
	}
	if m, _ := SelectTransferMode(big, []Peer{remote1, remote2}); m != ModeStripeAndSwap {
		t.Fatalf("all-remote >=25MB must be ModeStripeAndSwap, got %s", m)
	}
}

func TestMDNSRoundTrip(t *testing.T) {
	cfg := &Config{
		DeviceID:    "dev-123",
		DisplayName: "Studio",
		ListenPort:  53317,
		Wired:       true,
		TailcatAddr: "tcabc123",
		CertFP:      "abcdef0123456789",
	}
	pkt := EncodeMDNSAnnouncement(cfg)
	peer, err := DecodeMDNSAnnouncement(pkt, net.ParseIP("192.168.1.42"))
	if err != nil {
		t.Fatalf("decode mDNS failed: %v", err)
	}
	if peer.DeviceID != cfg.DeviceID || peer.DisplayName != cfg.DisplayName || !peer.Wired {
		t.Fatalf("unexpected decoded peer: %+v", peer)
	}
	if peer.TailcatAddr != "" {
		t.Fatalf("security: tailcat_addr must NOT be broadcast in mDNS, got %q", peer.TailcatAddr)
	}
	if peer.CertFP != cfg.CertFP {
		t.Fatalf("expected CertFP %q, got %q", cfg.CertFP, peer.CertFP)
	}
	best, ok := peer.BestEndpoint()
	if !ok || best.Kind != RouteLAN || best.Addr != "192.168.1.42:53317" {
		t.Fatalf("unexpected LAN endpoint: %+v", best)
	}
	q := EncodeMDNSQuery()
	if !IsMDNSQuery(q) {
		t.Fatal("expected EncodeMDNSQuery to be recognized by IsMDNSQuery")
	}
	if IsMDNSQuery(pkt) {
		t.Fatal("announcement packet must not be treated as a query")
	}
}

func TestGenerateTailcatKey(t *testing.T) {
	priv, pub, err := GenerateTailcatKey()
	if err != nil {
		t.Fatalf("GenerateTailcatKey failed: %v", err)
	}
	if priv == "" || pub == "" || priv == pub {
		t.Fatalf("unexpected keypair: priv=%q pub=%q", priv, pub)
	}
}

func TestProbeMeshSendPeerFiltersNonMeshSend(t *testing.T) {
	cfg := &Config{
		DeviceID:    "real-uuid-123",
		DisplayName: "Active-MeshSend",
		OutputDir:   t.TempDir(),
	}
	srv := NewServer(cfg, nil)
	addr, err := srv.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close(context.Background())

	info, ok := probeMeshSendPeer(addr, 500*1e6)
	if !ok || info.DeviceID != "real-uuid-123" || info.DisplayName != "Active-MeshSend" {
		t.Fatalf("expected active MeshSend peer info, got ok=%v info=%+v", ok, info)
	}

	// Closed port must not pass probe
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.Addr().String()
	ln.Close()
	if _, ok := probeMeshSendPeer(closedAddr, 200*1e6); ok {
		t.Fatal("expected closed port to be filtered out")
	}
}

func TestTransferModesEndToEnd(t *testing.T) {
	srcDir := t.TempDir()
	srcFile := filepath.Join(srcDir, "payload.bin")
	payload := make([]byte, 320*1024) // 320 KB across 5 chunks (64 KB chunk size)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcFile, payload, 0o600); err != nil {
		t.Fatal(err)
	}

	startNode := func(name string, pin string) (*Server, Peer, string) {
		outDir := t.TempDir()
		cfg := &Config{
			DeviceID:    NewUUIDv4(),
			DisplayName: name,
			OutputDir:   outDir,
			ChunkSize:   64 * 1024,
			PIN:         pin,
			AutoAccept:  true,
		}
		srv := NewServer(cfg, nil)
		addr, err := srv.Start("127.0.0.1:0")
		if err != nil {
			t.Fatalf("start %s: %v", name, err)
		}
		t.Cleanup(func() { _ = srv.Close(context.Background()) })
		peer := Peer{
			DeviceID:    cfg.DeviceID,
			DisplayName: name,
			Endpoints:   []Endpoint{{Kind: RouteLAN, Addr: addr}},
		}
		return srv, peer, outDir
	}

	senderCfg := &Config{
		DeviceID:    NewUUIDv4(),
		DisplayName: "sender",
		ChunkSize:   64 * 1024,
	}

	t.Run("ModeDirect_WithPIN", func(t *testing.T) {
		_, peer, outDir := startNode("rx-direct", "4242")
		// Wrong PIN must fail
		if err := SendFiles(context.Background(), senderCfg, []string{srcFile}, []Peer{peer}, SendOptions{PIN: "0000"}); err == nil {
			t.Fatal("expected PIN rejection")
		}
		if err := SendFiles(context.Background(), senderCfg, []string{srcFile}, []Peer{peer}, SendOptions{PIN: "4242"}); err != nil {
			t.Fatalf("direct send failed: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(outDir, "payload.bin"))
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("received file mismatch: err=%v", err)
		}
		// Sending same filename again must NOT overwrite payload.bin; it creates "payload (1).bin".
		if err := SendFiles(context.Background(), senderCfg, []string{srcFile}, []Peer{peer}, SendOptions{PIN: "4242"}); err != nil {
			t.Fatalf("second direct send failed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outDir, "payload (1).bin")); err != nil {
			t.Fatalf("expected non-overwriting copy payload (1).bin: %v", err)
		}
	})

	t.Run("SecurityHardening", func(t *testing.T) {
		srv, peer, _ := startNode("rx-sec", "7777")

		// 1. TLS cert fingerprint pinning rejects mismatched fingerprint
		badPinPeer := peer
		badPinPeer.Endpoints = []Endpoint{{Kind: RouteLAN, Addr: peer.Endpoints[0].Addr, CertFP: "deadbeef"}}
		if err := SendText(context.Background(), senderCfg, "mitm test", []Peer{badPinPeer}, SendOptions{PIN: "7777"}); err == nil {
			t.Fatal("expected TLS fingerprint mismatch error")
		}

		// 2. SSRF target validation rejects link-local metadata IP
		if srv.isAllowedPeerTarget("169.254.169.254:80") {
			t.Fatal("expected link-local metadata IP to be rejected")
		}

		// 3. PIN brute-force rate-limiting locks out after maxPINFailures
		for i := 0; i < maxPINFailures; i++ {
			_ = SendText(context.Background(), senderCfg, "guess", []Peer{peer}, SendOptions{PIN: "0000"})
		}
		// Even the correct PIN must now be rate-limited during cooldown
		if err := SendText(context.Background(), senderCfg, "after lockout", []Peer{peer}, SendOptions{PIN: "7777"}); err == nil {
			t.Fatal("expected PIN lockout after repeated failures")
		}
	})

	t.Run("SendText", func(t *testing.T) {
		srv, peer, _ := startNode("rx-text", "")
		var gotSender, gotText string
		srv.SetTextHandler(func(sender, text string) {
			gotSender, gotText = sender, text
		})
		if err := SendText(context.Background(), senderCfg, "hello from meshsend", []Peer{peer}, SendOptions{}); err != nil {
			t.Fatalf("SendText failed: %v", err)
		}
		if gotSender != "sender" || gotText != "hello from meshsend" {
			t.Fatalf("unexpected received text: sender=%q text=%q", gotSender, gotText)
		}
	})

	t.Run("ModeHubRelay", func(t *testing.T) {
		_, hub, hubDir := startNode("lan-hub", "")
		_, remote, remoteDir := startNode("remote-rx", "")
		if err := SendFiles(context.Background(), senderCfg, []string{srcFile}, []Peer{hub, remote}, SendOptions{ForceMode: ModeHubRelay}); err != nil {
			t.Fatalf("hub relay failed: %v", err)
		}
		for _, dir := range []string{hubDir, remoteDir} {
			got, err := os.ReadFile(filepath.Join(dir, "payload.bin"))
			if err != nil || !bytes.Equal(got, payload) {
				t.Fatalf("hub relay file mismatch in %s: err=%v", dir, err)
			}
		}
	})

	t.Run("ModeStripeAndSwap", func(t *testing.T) {
		_, p1, dir1 := startNode("remote-1", "")
		_, p2, dir2 := startNode("remote-2", "")
		if err := SendFiles(context.Background(), senderCfg, []string{srcFile}, []Peer{p1, p2}, SendOptions{ForceMode: ModeStripeAndSwap}); err != nil {
			t.Fatalf("stripe-and-swap failed: %v", err)
		}
		for _, dir := range []string{dir1, dir2} {
			got, err := os.ReadFile(filepath.Join(dir, "payload.bin"))
			if err != nil || !bytes.Equal(got, payload) {
				t.Fatalf("stripe-and-swap file mismatch in %s: err=%v", dir, err)
			}
		}
	})

	t.Run("PauseAndResume", func(t *testing.T) {
		_, peer, outDir := startNode("rx-resume", "")
		sessID := "resume-session-1"
		pauseCtx, cancel := context.WithCancel(context.Background())

		// Pause after the first chunk completes
		err := SendFiles(pauseCtx, senderCfg, []string{srcFile}, []Peer{peer}, SendOptions{
			SessionID: sessID,
			OnProgress: func(p Progress) {
				if p.ChunksDone >= 1 {
					cancel()
				}
			},
		})
		if err == nil {
			// Very fast loopback may complete all 5 chunks before cancel propagates; still verify resume idempotency.
		}

		// Resume with the exact same SessionID
		if err := SendFiles(context.Background(), senderCfg, []string{srcFile}, []Peer{peer}, SendOptions{
			SessionID: sessID,
		}); err != nil {
			t.Fatalf("resume failed: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(outDir, "payload.bin"))
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("resumed file mismatch: err=%v", err)
		}
	})
}
