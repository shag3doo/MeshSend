package core

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"
)

const tailcatServicePort = uint16(DefaultPort)

// GenerateTailcatKey generates a persistent WireGuard node keypair for Tailcat
// (private key stored in config, public key shared with peers' --allow lists).
func GenerateTailcatKey() (privText, pubText string, err error) {
	priv := key.NewNode()
	privB, err := priv.MarshalText()
	if err != nil {
		return "", "", err
	}
	pubB, err := priv.Public().MarshalText()
	if err != nil {
		return "", "", err
	}
	return string(privB), string(pubB), nil
}

// StartTailcatListener starts a Tailcat WireGuard/DERP listener on tailcatServicePort
// and returns the server handle, net.Listener, and generated tc... address.
func StartTailcatListener(ctx context.Context, cfg *Config) (*tailcat.Server, net.Listener, string, error) {
	srv := &tailcat.Server{
		DERPMapURL: cfg.DERPMapURL,
		Logf:       logger.Discard,
	}
	if cfg.TailcatPrivateKey != "" {
		var priv key.NodePrivate
		if err := priv.UnmarshalText([]byte(cfg.TailcatPrivateKey)); err != nil {
			return nil, nil, "", fmt.Errorf("invalid tailcat_private_key: %w", err)
		}
		srv.Key = priv
	}
	if len(cfg.AllowList) > 0 {
		var allow tailcat.KeySet
		for _, raw := range cfg.AllowList {
			var pub key.NodePublic
			if err := pub.UnmarshalText([]byte(raw)); err != nil {
				return nil, nil, "", fmt.Errorf("invalid allow key %q: %w", raw, err)
			}
			allow.Add(pub)
		}
		srv.AllowClient = allow.Contains
	}
	ln, err := srv.Listen(ctx, "tcp", fmt.Sprintf(":%d", tailcatServicePort))
	if err != nil {
		_ = srv.Close()
		return nil, nil, "", fmt.Errorf("tailcat listen: %w", err)
	}
	return srv, ln, string(srv.TailcatAddr()), nil
}

// NewTailcatHTTPClient creates an HTTP/1.1 client that dials a remote tc... address
// over Tailcat's WireGuard P2P / DERP tunnel.
func NewTailcatHTTPClient(tcAddr string, cfg *Config) (*http.Client, func() error, error) {
	c := &tailcat.Client{
		Server:     tailcat.Addr(tcAddr),
		DERPMapURL: cfg.DERPMapURL,
		Logf:       logger.Discard,
	}
	if cfg != nil && cfg.TailcatPrivateKey != "" {
		var priv key.NodePrivate
		if err := priv.UnmarshalText([]byte(cfg.TailcatPrivateKey)); err != nil {
			return nil, nil, fmt.Errorf("invalid tailcat_private_key: %w", err)
		}
		c.Key = priv
	}
	httpClient := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return c.DialTCPPort(ctx, tailcatServicePort)
			},
		},
		Timeout: 5 * time.Minute,
	}
	return httpClient, c.Close, nil
}
