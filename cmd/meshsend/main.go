package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/meshsend/meshsend/core"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "meshsend: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	// Extract optional leading --config <path> before subcommand.
	cfgPath := ""
	if len(args) >= 2 && (args[0] == "--config" || args[0] == "-config") {
		cfgPath = args[1]
		args = args[2:]
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage()
		return nil
	}

	sub, rest := args[0], args[1:]
	switch sub {
	case "serve", "receive":
		return cmdServe(cfgPath, rest)
	case "peers":
		return cmdPeers(cfgPath, rest)
	case "send":
		return cmdSend(cfgPath, rest)
	case "send-prompt":
		return cmdSendPrompt(cfgPath, rest)
	case "genkey":
		return cmdGenkey(cfgPath)
	case "config":
		return cmdConfig(cfgPath, rest)
	default:
		printUsage()
		return fmt.Errorf("unknown command %q", sub)
	}
}

func printUsage() {
	fmt.Print(`MeshSend — cross-platform local, Tailnet, and Tailcat file & text sharing

Usage:
  meshsend [--config <path>] <command> [flags]

Commands:
  serve    Start receiver server and advertise on LAN / Tailcat (alias: receive)
  peers    Discover and list deduplicated peers across LAN and Tailnet
  send     Send files or text/stdin to one or more peers with smart multi-send
  genkey   Generate and persist a Tailcat WireGuard keypair for --allow lists
  config   View or update persistent CLI configuration
`)
}

func cmdServe(cfgPath string, args []string) error {
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.Int("port", cfg.ListenPort, "TCP port to listen on")
	outDir := fs.String("out", cfg.OutputDir, "Directory for received files")
	pin := fs.String("pin", cfg.PIN, "Optional receiver PIN")
	yes := fs.Bool("yes", cfg.AutoAccept, "Auto-accept incoming offers without prompting")
	wired := fs.Bool("wired", cfg.Wired, "Advertise wired LAN hint for HubRelay")
	enableTailcat := fs.Bool("tailcat", false, "Also listen on a Tailcat P2P/DERP tc... address")
	derpURL := fs.String("derpmap-url", cfg.DERPMapURL, "Self-hosted DERP map URL")
	var allowFlags stringList
	fs.Var(&allowFlags, "allow", "Allowed Tailcat client nodekey:... (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg.ListenPort = *port
	cfg.OutputDir = *outDir
	cfg.PIN = *pin
	cfg.AutoAccept = *yes
	cfg.Wired = *wired
	cfg.DERPMapURL = *derpURL
	if len(allowFlags) > 0 {
		cfg.AllowList = append([]string(nil), allowFlags...)
	}

	reader := bufio.NewReader(os.Stdin)
	srv := core.NewServer(cfg, func(req core.OfferRequest) (bool, string) {
		if req.Text != "" && len(req.Files) == 0 {
			fmt.Printf("\nIncoming text from %s (%d bytes)\n", req.SenderName, len(req.Text))
		} else {
			var total int64
			for _, f := range req.Files {
				total += f.Size
			}
			fmt.Printf("\nIncoming offer from %s (%d file(s), %d bytes, mode=%s)\n",
				req.SenderName, len(req.Files), total, req.Mode)
		}
		if cfg.AutoAccept {
			return true, ""
		}
		fmt.Print("Accept? [y/N]: ")
		line, _ := reader.ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans == "y" || ans == "yes" {
			return true, ""
		}
		return false, "declined by user"
	})
	srv.SetTextHandler(func(senderName, text string) {
		fmt.Printf("--- Text from %s ---\n%s\n--- End ---\n", senderName, text)
	})

	addr, err := srv.Start(fmt.Sprintf(":%d", cfg.ListenPort))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *enableTailcat {
		tcAddr, err := srv.StartTailcat(ctx)
		if err != nil {
			_ = srv.Close(context.Background())
			return err
		}
		cfg.TailcatAddr = tcAddr
	}

	reg := core.NewPeerRegistry()
	if err := core.StartMDNS(ctx, cfg, reg); err != nil {
		fmt.Fprintf(os.Stderr, "warning: mDNS unavailable (%v)\n", err)
	}

	fmt.Printf("MeshSend serving on %s (TLS 1.3)\n", addr)
	fmt.Printf("  Device ID : %s\n", cfg.DeviceID)
	fmt.Printf("  Name      : %s\n", cfg.DisplayName)
	fmt.Printf("  Output dir: %s\n", cfg.OutputDir)
	fmt.Printf("  Cert FP   : %s\n", srv.CertFingerprint()[:16])
	if cfg.TailcatAddr != "" {
		fmt.Printf("  Tailcat   : %s\n", core.FormatTailcatURI(cfg.TailcatAddr))
	}

	<-ctx.Done()
	fmt.Println("\nShutting down...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return srv.Close(shutCtx)
}

func cmdPeers(cfgPath string, args []string) error {
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("peers", flag.ContinueOnError)
	wait := fs.Duration("wait", 1500*time.Millisecond, "mDNS browse duration")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), *wait+2*time.Second)
	defer cancel()

	reg := core.NewPeerRegistry()
	_ = core.BrowseMDNS(ctx, cfg, reg)
	if tPeers, err := core.DiscoverTailnet(ctx, cfg.TailscaledSocket, cfg.ListenPort); err == nil {
		for _, p := range tPeers {
			reg.Upsert(p)
		}
	}
	time.Sleep(*wait)

	peers := reg.List()
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(peers)
	}
	if len(peers) == 0 {
		fmt.Println("No peers discovered.")
		return nil
	}
	for _, p := range peers {
		ep, _ := p.BestEndpoint()
		fmt.Printf("%-20s  [%-11s]  %-24s  (%s)\n", p.DisplayName, ep.Kind, ep.Addr, p.DeviceID)
	}
	return nil
}

func cmdSend(cfgPath string, args []string) error {
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	var toFlags stringList
	fs.Var(&toFlags, "to", "Target peer name, device ID, host:port, or tc... address (repeatable)")
	pin := fs.String("pin", "", "Receiver PIN if required")
	textFlag := fs.String("text", "", "Send a text string instead of files")
	fromStdin := fs.Bool("stdin", false, "Read text payload from stdin")
	modeStr := fs.String("mode", "", "Override transfer mode: direct, hub-relay, stripe-and-swap")
	sessionID := fs.String("session", "", "Explicit session ID to resume an interrupted transfer")
	derpURL := fs.String("derpmap-url", cfg.DERPMapURL, "Self-hosted DERP map URL for Tailcat targets")
	discoverWait := fs.Duration("discover-wait", 1500*time.Millisecond, "mDNS browse wait when resolving peer names")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg.DERPMapURL = *derpURL

	files := fs.Args()
	textPayload := *textFlag
	if *fromStdin || (len(files) == 1 && files[0] == "-") {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("read stdin: %w", err)
		}
		textPayload = string(b)
		files = nil
	}
	if len(toFlags) == 0 || (len(files) == 0 && textPayload == "") {
		return errors.New("usage: meshsend send --to <peer|host:port|tc...> [--text <msg> | --stdin | <file1> ...]")
	}

	// Build peer registry from Tailnet and (if any target needs name resolution) mDNS.
	ctx := context.Background()
	reg := core.NewPeerRegistry()
	if tPeers, err := core.DiscoverTailnet(ctx, cfg.TailscaledSocket, cfg.ListenPort); err == nil {
		for _, p := range tPeers {
			reg.Upsert(p)
		}
	}
	if needsMDNSLookup(toFlags, reg) {
		bCtx, cancel := context.WithTimeout(ctx, *discoverWait)
		_ = core.BrowseMDNS(bCtx, cfg, reg)
		time.Sleep(*discoverWait)
		cancel()
	}

	targets := make([]core.Peer, 0, len(toFlags))
	for _, raw := range toFlags {
		if p, ok := reg.Find(raw); ok {
			targets = append(targets, p)
			continue
		}
		if tc, ok := core.ParseTailcatURI(raw); ok {
			targets = append(targets, core.Peer{
				DeviceID:    tc,
				DisplayName: tc,
				TailcatAddr: tc,
				Endpoints:   []core.Endpoint{{Kind: core.RouteTailcatP2P, Addr: tc}},
			})
			continue
		}
		addr := raw
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, strconv.Itoa(cfg.ListenPort))
		}
		kind := core.RouteLAN
		if host, _, err := net.SplitHostPort(addr); err == nil {
			if ip := net.ParseIP(host); ip != nil && strings.HasPrefix(ip.String(), "100.") {
				kind = core.RouteTailnet
			}
		}
		targets = append(targets, core.Peer{
			DeviceID:    addr,
			DisplayName: raw,
			Endpoints:   []core.Endpoint{{Kind: kind, Addr: addr}},
		})
	}

	opts := core.SendOptions{
		SessionID: *sessionID,
		PIN:       *pin,
		ForceMode: core.TransferMode(*modeStr),
		OnProgress: func(p core.Progress) {
			fmt.Printf("\r[%s] %s: %d/%d chunks (%d/%d bytes)",
				p.Mode, p.Target, p.ChunksDone, p.TotalChunks, p.BytesSent, p.TotalBytes)
		},
	}

	if textPayload != "" {
		if err := core.SendText(ctx, cfg, textPayload, targets, opts); err != nil {
			return err
		}
		fmt.Println("Text sent.")
		return nil
	}

	if err := core.SendFiles(ctx, cfg, files, targets, opts); err != nil {
		fmt.Println()
		return err
	}
	fmt.Println("\nTransfer complete.")
	return nil
}

// cmdSendPrompt is invoked safely by OS file-context menus without shell interpolation.
func cmdSendPrompt(cfgPath string, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: meshsend send-prompt <file> [file...]")
	}
	_ = cmdPeers(cfgPath, nil)
	fmt.Print("\nEnter target peer name, IP, or Tailcat URI: ")
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return err
	}
	target := strings.TrimSpace(line)
	if target == "" {
		return errors.New("cancelled: no target entered")
	}
	sendArgs := append([]string{"--to", target}, args...)
	err = cmdSend(cfgPath, sendArgs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	}
	fmt.Print("Press Enter to close...")
	_, _ = reader.ReadString('\n')
	return err
}

func needsMDNSLookup(targets []string, reg *core.PeerRegistry) bool {
	for _, raw := range targets {
		if _, ok := reg.Find(raw); ok {
			continue
		}
		if _, ok := core.ParseTailcatURI(raw); ok {
			continue
		}
		if net.ParseIP(raw) != nil {
			continue
		}
		if host, _, err := net.SplitHostPort(raw); err == nil && net.ParseIP(host) != nil {
			continue
		}
		return true
	}
	return false
}

func cmdGenkey(cfgPath string) error {
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	priv, pub, err := core.GenerateTailcatKey()
	if err != nil {
		return err
	}
	cfg.TailcatPrivateKey = priv
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		return err
	}
	fmt.Printf("Saved Tailcat private key to %s\n", cfgPathOrDefault(cfgPath))
	fmt.Printf("Public key (share for --allow): %s\n", pub)
	return nil
}

func cfgPathOrDefault(p string) string {
	if p != "" {
		return p
	}
	return core.DefaultConfigPath()
}

func cmdConfig(cfgPath string, args []string) error {
	if cfgPath == "" {
		cfgPath = core.DefaultConfigPath()
	}
	if len(args) == 0 || args[0] == "show" {
		cfg, err := core.LoadConfig(cfgPath)
		if err != nil {
			return err
		}
		b, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	if args[0] == "path" {
		fmt.Println(cfgPath)
		return nil
	}
	if args[0] == "set" && len(args) == 3 {
		cfg, err := core.LoadConfig(cfgPath)
		if err != nil {
			return err
		}
		k, v := args[1], args[2]
		switch k {
		case "display_name":
			cfg.DisplayName = v
		case "listen_port":
			n, err := strconv.Atoi(v)
			if err != nil {
				return err
			}
			cfg.ListenPort = n
		case "output_dir":
			cfg.OutputDir = v
		case "chunk_size":
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return err
			}
			cfg.ChunkSize = n
		case "wired":
			cfg.Wired = v == "true" || v == "1"
		case "pin":
			cfg.PIN = v
		case "derpmap_url":
			cfg.DERPMapURL = v
		case "tailcat_addr":
			cfg.TailcatAddr = v
		case "tailscaled_socket":
			cfg.TailscaledSocket = v
		case "auto_accept":
			cfg.AutoAccept = v == "true" || v == "1"
		default:
			return fmt.Errorf("unknown config key %q", k)
		}
		if err := core.SaveConfig(cfgPath, cfg); err != nil {
			return err
		}
		fmt.Printf("Updated %s = %s (%s)\n", k, v, cfgPath)
		return nil
	}
	return errors.New("usage: meshsend config [show | path | set <key> <value>]")
}
