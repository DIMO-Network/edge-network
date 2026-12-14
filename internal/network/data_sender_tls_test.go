package network

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeClientPair writes a self-signed client certificate and its key to dir and
// returns the two paths. notAfter sets the expiry; the key is fresh every call,
// so two calls give a pair that does not match.
func writeClientPair(t *testing.T, dir, name string, notAfter time.Time) (certPath, keyPath string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "unit-test"},
		NotBefore:    notAfter.Add(-24 * time.Hour),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(priv)
	require.NoError(t, err)

	certPath = filepath.Join(dir, name+".crt")
	keyPath = filepath.Join(dir, name+".key")
	require.NoError(t, os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600))
	return certPath, keyPath
}

// The broker answers an empty Certificate message with certificate_required, so
// the TLS config must never hold a zero certificate: it must ask for one per
// handshake (issue #125).
func TestClientTLSConfigPresentsNoStoredCertificate(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := writeClientPair(t, dir, "client", time.Now().Add(time.Hour))

	cfg := clientTLSConfig(certPath, keyPath, x509.NewCertPool())

	assert.Empty(t, cfg.Certificates, "a stored certificate cannot follow a renewal on disk")
	require.NotNil(t, cfg.GetClientCertificate, "the handshake must load the pair from disk")
}

func TestClientCertificateLoadsAValidPair(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := writeClientPair(t, dir, "client", time.Now().Add(time.Hour))

	cert, err := clientCertificate(certPath, keyPath, time.Now)(&tls.CertificateRequestInfo{})
	require.NoError(t, err)
	require.NotNil(t, cert)
	require.NotNil(t, cert.Leaf)
	assert.Equal(t, "unit-test", cert.Leaf.Subject.CommonName)
}

func TestClientCertificateFailsWhenThePairCannotBeLoaded(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := writeClientPair(t, dir, "client", time.Now().Add(time.Hour))

	t.Run("missing file", func(t *testing.T) {
		_, err := clientCertificate(filepath.Join(dir, "absent.crt"), keyPath, time.Now)(&tls.CertificateRequestInfo{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "load client certificate")
	})

	t.Run("key does not match the certificate", func(t *testing.T) {
		_, otherKey := writeClientPair(t, t.TempDir(), "other", time.Now().Add(time.Hour))
		_, err := clientCertificate(certPath, otherKey, time.Now)(&tls.CertificateRequestInfo{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "load client certificate")
	})
}

// An expired pair must abort the connect with its own error, naming the expiry.
func TestClientCertificateFailsWhenExpired(t *testing.T) {
	dir := t.TempDir()
	notAfter := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	certPath, keyPath := writeClientPair(t, dir, "client", notAfter)

	_, err := clientCertificate(certPath, keyPath, time.Now)(&tls.CertificateRequestInfo{})
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "expired at "+notAfter.Format(time.RFC3339)),
		"want the expiry in the error, got %q", err.Error())
}

// A renewal on disk is picked up by the next handshake without a restart.
func TestClientCertificateFollowsARenewal(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := writeClientPair(t, dir, "client", time.Now().Add(time.Hour))
	load := clientCertificate(certPath, keyPath, time.Now)

	first, err := load(&tls.CertificateRequestInfo{})
	require.NoError(t, err)

	renewedPath, renewedKey := writeClientPair(t, dir, "client", time.Now().Add(48*time.Hour))
	renewed, err := load(&tls.CertificateRequestInfo{})
	require.NoError(t, err)

	assert.NotEqual(t, first.Certificate[0], renewed.Certificate[0], "the renewed pair must be the one presented")
	assert.Equal(t, renewedPath, certPath)
	assert.Equal(t, renewedKey, keyPath)
}
