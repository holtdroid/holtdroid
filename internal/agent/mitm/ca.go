package mitm

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5" //nolint:gosec // Android names system CAs by OpenSSL's old subject hash, which is MD5.
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"sync"
	"time"
)

// DefaultLeafTTL is how long a minted leaf certificate is valid (60 days):
// well under Chromium's 200-day limit for system-store CAs (ERR_CERT_VALIDITY_TOO_LONG).
const DefaultLeafTTL = 60 * 24 * time.Hour

// CA is a session's own certificate authority: made at start, kept in
// memory, and minting a leaf for every name the device connects to.
type CA struct {
	key     *ecdsa.PrivateKey
	cert    *x509.Certificate
	leafTTL time.Duration

	mu     sync.Mutex
	leaves map[string]*tls.Certificate
}

func NewCA(name string, leafTTL ...time.Duration) (*CA, error) {
	ttl := DefaultLeafTTL
	if len(leafTTL) > 0 && leafTTL[0] > 0 {
		ttl = leafTTL[0]
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: name, Organization: []string{"Holtdroid"}},
		NotBefore:             now.Add(-48 * time.Hour),
		NotAfter:              now.Add(max(2*365*24*time.Hour, ttl+48*time.Hour)),
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &CA{key: key, cert: cert, leafTTL: ttl, leaves: map[string]*tls.Certificate{}}, nil
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	return n
}

func (c *CA) GetRootCA() *x509.Certificate { return c.cert }

func (c *CA) PEM() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.cert.Raw})
}

// AndroidName is the file name Android's system store expects: OpenSSL's
// subject_hash_old in hex and ".0".
func (c *CA) AndroidName() string {
	sum := md5.Sum(c.cert.RawSubject) //nolint:gosec // see the import
	return fmt.Sprintf("%08x.0", binary.LittleEndian.Uint32(sum[:4]))
}

// GetCert returns a leaf for name, which is the SNI and may be empty or an
// address.
func (c *CA) GetCert(name string) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if leaf, ok := c.leaves[name]; ok {
		return leaf, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	back := min(24*time.Hour, c.leafTTL/2)
	tmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: name, Organization: []string{"Holtdroid"}},
		NotBefore:    now.Add(-back),
		NotAfter:     now.Add(c.leafTTL - back),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(name); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else if name != "" {
		tmpl.DNSNames = []string{name}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, c.cert, &key.PublicKey, c.key)
	if err != nil {
		return nil, err
	}
	leaf := &tls.Certificate{Certificate: [][]byte{der, c.cert.Raw}, PrivateKey: key}
	if len(c.leaves) > 1000 {
		clear(c.leaves)
	}
	c.leaves[name] = leaf
	return leaf, nil
}
