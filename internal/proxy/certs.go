package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"sync"
	"time"
)

// CertAuthority manages a root CA and generates per-host TLS certificates
// for MITM interception. Certificates are cached to avoid regeneration.
type CertAuthority struct {
	rootCert *x509.Certificate
	rootKey  *ecdsa.PrivateKey
	certPEM  []byte // DER-encoded root certificate for export

	mu    sync.RWMutex
	cache map[string]*tls.Certificate
}

// NewCertAuthority generates an ephemeral root CA for the proxy session.
// The CA certificate can be imported into the browser's trust store to
// suppress TLS warnings during testing.
func NewCertAuthority() (*CertAuthority, error) {
	// Generate the CA private key (P-256 for speed)
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}

	serialNumber, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))

	caTemplate := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{"Intercept Proxy"},
			CommonName:   "Intercept Root CA",
		},
		NotBefore:             time.Now().Add(-1 * time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour), // 10 years
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
	}

	// Self-sign the CA certificate
	caCertDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, err
	}

	caCert, err := x509.ParseCertificate(caCertDER)
	if err != nil {
		return nil, err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caCertDER})

	return &CertAuthority{
		rootCert: caCert,
		rootKey:  caKey,
		certPEM:  certPEM,
		cache:    make(map[string]*tls.Certificate),
	}, nil
}

// CACertPEM returns the root CA certificate in PEM format.
// Clients can import this to trust the proxy.
func (ca *CertAuthority) CACertPEM() []byte {
	return ca.certPEM
}

// GenerateCert creates or returns a cached TLS certificate for the given hostname.
// The certificate is signed by the root CA and valid for 24 hours.
func (ca *CertAuthority) GenerateCert(hostname string) (*tls.Certificate, error) {
	// Check cache first
	ca.mu.RLock()
	if cert, ok := ca.cache[hostname]; ok {
		ca.mu.RUnlock()
		return cert, nil
	}
	ca.mu.RUnlock()

	// Generate a new key pair for this host
	hostKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}

	serialNumber, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))

	template := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{"Intercept Proxy"},
			CommonName:   hostname,
		},
		DNSNames:  []string{hostname},
		NotBefore: time.Now().Add(-1 * time.Hour),
		NotAfter:  time.Now().Add(24 * time.Hour),
		KeyUsage:  x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
		},
	}

	// Sign with our CA
	certDER, err := x509.CreateCertificate(rand.Reader, template, ca.rootCert, &hostKey.PublicKey, ca.rootKey)
	if err != nil {
		return nil, err
	}

	tlsCert := &tls.Certificate{
		Certificate: [][]byte{certDER},
		PrivateKey:  hostKey,
	}

	// Cache it
	ca.mu.Lock()
	ca.cache[hostname] = tlsCert
	// Evict old entries if cache grows too large
	if len(ca.cache) > 1000 {
		// Simple eviction: clear half the cache
		count := 0
		for k := range ca.cache {
			if count > 500 {
				break
			}
			delete(ca.cache, k)
			count++
		}
	}
	ca.mu.Unlock()

	return tlsCert, nil
}
