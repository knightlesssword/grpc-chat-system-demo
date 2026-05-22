// gen_certs/main.go — generates self-signed CA, server, and client certificates.
//
// Run from repo root:
//   go run ./scripts/gen_certs/
//
// Output (written to certs/ at repo root):
//   ca.crt      — CA certificate (public, shared with everyone)
//   ca.key      — CA private key  (keep secret; only used to sign other certs)
//   server.crt  — server certificate signed by the CA
//   server.key  — server private key
//   client.crt  — client certificate for mTLS (signed by same CA)
//   client.key  — client private key for mTLS
//
// ── TLS vs mTLS ───────────────────────────────────────────────────────────────
//
// TLS (one-way):
//   Client verifies the server's certificate against the CA.
//   Server does NOT verify the client.
//   Used when: the server is public-facing (anyone can call it).
//
// mTLS (mutual TLS / two-way):
//   Both sides present certificates signed by the same CA.
//   Server verifies the client certificate.
//   Client verifies the server certificate.
//   Used when: only known services should be able to call this server
//   (internal service mesh, machine-to-machine authentication).
//
// ── Certificate chain ─────────────────────────────────────────────────────────
//
//   CA  →  signs  →  server.crt   (server proves it is who it says it is)
//   CA  →  signs  →  client.crt   (client proves it is a known service)
//
// Both the Go and Python services load the CA cert to verify the other side.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"flag"
	"log"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

func main() {
	// Run from repo root: go run ./scripts/gen_certs/ -out certs
	outDir := flag.String("out", "certs", "directory to write certs into")
	flag.Parse()

	if err := os.MkdirAll(*outDir, 0755); err != nil {
		log.Fatalf("mkdir %s: %v", *outDir, err)
	}
	// Reassign so the rest of the function uses the resolved path cleanly.
	absOut, _ := filepath.Abs(*outDir)
	outDir = &absOut

	// ── CA ────────────────────────────────────────────────────────────────────
	caKey, caCert, caBytes := generateCA()
	writePEM(filepath.Join(outDir, "ca.key"), "EC PRIVATE KEY", ecKeyBytes(caKey))
	writePEM(filepath.Join(outDir, "ca.crt"), "CERTIFICATE", caBytes)
	log.Println("✓ ca.crt + ca.key")

	// ── Server cert ───────────────────────────────────────────────────────────
	srvKey, srvBytes := generateCert(caCert, caKey, "localhost",
		[]string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	)
	writePEM(filepath.Join(outDir, "server.key"), "EC PRIVATE KEY", ecKeyBytes(srvKey))
	writePEM(filepath.Join(outDir, "server.crt"), "CERTIFICATE", srvBytes)
	log.Println("✓ server.crt + server.key")

	// ── Client cert (for mTLS) ────────────────────────────────────────────────
	cliKey, cliBytes := generateCert(caCert, caKey, "grpc-client", nil, nil)
	writePEM(filepath.Join(outDir, "client.key"), "EC PRIVATE KEY", ecKeyBytes(cliKey))
	writePEM(filepath.Join(outDir, "client.crt"), "CERTIFICATE", cliBytes)
	log.Println("✓ client.crt + client.key")

	log.Printf("Certificates written to %s/", outDir)
}

func generateCA() (*ecdsa.PrivateKey, *x509.Certificate, []byte) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatalf("generate CA key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "LearnGRPC-CA"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour), // 10 years
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
	}
	certBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		log.Fatalf("create CA cert: %v", err)
	}
	cert, _ := x509.ParseCertificate(certBytes)
	return key, cert, certBytes
}

func generateCert(ca *x509.Certificate, caKey *ecdsa.PrivateKey, cn string, dns []string, ips []net.IP) (*ecdsa.PrivateKey, []byte) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatalf("generate key for %s: %v", cn, err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(2 * 365 * 24 * time.Hour), // 2 years
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     dns,
		IPAddresses:  ips,
	}
	certBytes, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		log.Fatalf("create cert for %s: %v", cn, err)
	}
	return key, certBytes
}

func ecKeyBytes(key *ecdsa.PrivateKey) []byte {
	b, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		log.Fatalf("marshal EC key: %v", err)
	}
	return b
}

func writePEM(path, pemType string, data []byte) {
	f, err := os.Create(path)
	if err != nil {
		log.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := pem.Encode(f, &pem.Block{Type: pemType, Bytes: data}); err != nil {
		log.Fatalf("encode %s: %v", path, err)
	}
}
