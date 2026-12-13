package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"math/big"
	"net"
	"time"
)

// GenerateEphemeralTLSConfig creates an in-memory self-signed ECDSA P-256 TLS 1.3
// server config for LAN Direct connections, returning the config and cert SHA-256 fingerprint.
func GenerateEphemeralTLSConfig() (*tls.Config, string, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, "", err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "meshsend-ephemeral"},
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(der)
	fp := hex.EncodeToString(sum[:])

	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
	}, fp, nil
}

// ClientTLSConfig returns a TLS 1.3 client config for MeshSend's ephemeral LAN certs.
// If expectedFP (SHA-256 hex of leaf DER cert) is non-empty, it pins the server certificate
// to prevent LAN MitM attacks.
func ClientTLSConfig() *tls.Config {
	return ClientTLSConfigWithPin("")
}

// ClientTLSConfigWithPin returns a TLS 1.3 client config that verifies the peer's
// leaf certificate SHA-256 fingerprint when expectedFP is non-empty.
func ClientTLSConfigWithPin(expectedFP string) *tls.Config {
	cfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, //nolint:gosec // ephemeral self-signed certs verified via VerifyPeerCertificate when pinned
	}
	if expectedFP != "" {
		want := expectedFP
		cfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("peer presented no TLS certificate")
			}
			sum := sha256.Sum256(rawCerts[0])
			if hex.EncodeToString(sum[:]) != want {
				return errors.New("TLS certificate fingerprint mismatch")
			}
			return nil
		}
	}
	return cfg
}
