// tls.go — TLS and mTLS credential helpers.
//
// ── TLS credential types in grpc-go ──────────────────────────────────────────
//
// credentials.NewServerTLSFromFile(certFile, keyFile)
//   Server-side TLS (one-way). Server presents its cert; client verifies it.
//   Client does NOT present a cert.
//
// credentials.NewClientTLSFromFile(caFile, serverNameOverride)
//   Client-side TLS. Client verifies the server cert against caFile.
//   serverNameOverride: set to "" in production; set to the cert's CN in tests
//   when the hostname doesn't match (e.g. connecting to "localhost" but CN is
//   "myserver.internal").
//
// credentials.NewTLS(tlsConfig)
//   Most flexible — pass a *tls.Config directly. Used for mTLS where you need
//   to set ClientAuth: tls.RequireAndVerifyClientCert on the server and provide
//   a client certificate on the client side.
//
// ── mTLS flow ─────────────────────────────────────────────────────────────────
//
//   1. Client → Server : TLS ClientHello
//   2. Server → Client : server.crt  (client verifies against ca.crt)
//   3. Client → Server : client.crt  (server verifies against ca.crt)
//   4. Both sides agree on a symmetric session key → encrypted channel open
//
// ── Why mTLS for service-to-service? ─────────────────────────────────────────
//
// JWT proves WHO is making a call (user identity).
// mTLS proves WHICH SERVICE is making a call (machine identity).
// In a service mesh both are used: mTLS at the transport layer, JWT at the
// application layer for user-level authorisation.
package config

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"

	"google.golang.org/grpc/credentials"
)

// CertsDir is resolved relative to the repo root.
// Adjust if you run the server from a different working directory.
const CertsDir = "../../certs"

// ServerTLSCredentials loads server.crt + server.key for one-way TLS.
// The client only verifies the server — no client cert required.
func ServerTLSCredentials() (credentials.TransportCredentials, error) {
	cert, err := tls.LoadX509KeyPair(
		CertsDir+"/server.crt",
		CertsDir+"/server.key",
	)
	if err != nil {
		return nil, fmt.Errorf("load server cert: %w", err)
	}
	return credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
	}), nil
}

// ServerMTLSCredentials loads server certs AND requires clients to present
// a certificate signed by the project CA (mutual TLS).
func ServerMTLSCredentials() (credentials.TransportCredentials, error) {
	cert, err := tls.LoadX509KeyPair(
		CertsDir+"/server.crt",
		CertsDir+"/server.key",
	)
	if err != nil {
		return nil, fmt.Errorf("load server cert: %w", err)
	}
	caPool, err := loadCA()
	if err != nil {
		return nil, err
	}
	return credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientCAs:    caPool,
		// RequireAndVerifyClientCert: connection rejected if client has no cert
		// or its cert is not signed by one of ClientCAs.
		ClientAuth: tls.RequireAndVerifyClientCert,
		MinVersion: tls.VersionTLS13,
	}), nil
}

// ClientTLSCredentials loads the CA cert so the client can verify the server.
// No client cert — for one-way TLS.
func ClientTLSCredentials() (credentials.TransportCredentials, error) {
	caPool, err := loadCA()
	if err != nil {
		return nil, err
	}
	return credentials.NewTLS(&tls.Config{
		RootCAs:    caPool,
		MinVersion: tls.VersionTLS13,
		// ServerName must match a SAN on the server cert.
		// Our server cert has SAN "localhost", so connecting to localhost works.
		ServerName: "localhost",
	}), nil
}

// ClientMTLSCredentials loads both the CA cert (to verify the server) and the
// client cert (to prove identity to a mTLS server).
func ClientMTLSCredentials() (credentials.TransportCredentials, error) {
	cert, err := tls.LoadX509KeyPair(
		CertsDir+"/client.crt",
		CertsDir+"/client.key",
	)
	if err != nil {
		return nil, fmt.Errorf("load client cert: %w", err)
	}
	caPool, err := loadCA()
	if err != nil {
		return nil, err
	}
	return credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      caPool,
		ServerName:   "localhost",
		MinVersion:   tls.VersionTLS13,
	}), nil
}

func loadCA() (*x509.CertPool, error) {
	caCert, err := os.ReadFile(CertsDir + "/ca.crt")
	if err != nil {
		return nil, fmt.Errorf("read ca.crt: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caCert) {
		return nil, fmt.Errorf("failed to parse ca.crt")
	}
	return pool, nil
}
