package mitm

import (
	"bytes"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"reflect"
	"unsafe"

	"github.com/lqqyt2423/go-mitmproxy/proxy"
)

func hookClientCerts(p *Proxy, pp *proxy.Proxy) error {
	c := attackerClient(pp)
	if c == nil {
		return errors.New("go-mitmproxy attacker has no client field")
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr == nil {
		return errors.New("go-mitmproxy attacker client has no http.Transport")
	}
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: p.cfg.Insecure} //nolint:gosec // test-only option matching go-mitmproxy's SslInsecure
	}
	tr.TLSClientConfig.GetClientCertificate = p.getClientCertificate
	p.upstreamClient = c
	return nil
}

func attackerClient(pp *proxy.Proxy) *http.Client {
	if pp == nil {
		return nil
	}
	af := reflect.ValueOf(pp).Elem().FieldByName("attacker")
	if !af.IsValid() || af.Kind() != reflect.Pointer || af.IsNil() {
		return nil
	}
	cf := af.Elem().FieldByName("client")
	if !cf.IsValid() || cf.Type() != reflect.TypeFor[*http.Client]() {
		return nil
	}
	return *(**http.Client)(unsafe.Pointer(cf.UnsafeAddr())) //nolint:gosec // unexported http.Client in go-mitmproxy
}

// AddClientCertDER registers a DER-encoded private key (PKCS#8, PKCS#1 or EC)
// and certificate chain captured from the app so the proxy can present it to
// upstream mTLS servers whose CertificateRequest accepts its issuer.
func (p *Proxy) AddClientCertDER(keyDER []byte, certDERs [][]byte) (string, error) {
	cert, err := parseClientCertDER(keyDER, certDERs)
	if err != nil {
		return "", err
	}
	p.certsMu.Lock()
	dup := false
	for _, existing := range p.clientCerts {
		if len(existing.Certificate) > 0 && bytes.Equal(existing.Certificate[0], cert.Certificate[0]) {
			dup = true
			break
		}
	}
	if !dup {
		p.clientCerts = append(p.clientCerts, cert)
		p.hasCerts.Store(true)
	}
	p.certsMu.Unlock()
	if !dup {
		if p.upstreamClient != nil {
			p.upstreamClient.CloseIdleConnections()
		}
		if p.wsClient != nil {
			p.wsClient.CloseIdleConnections()
		}
	}
	return cert.Leaf.Subject.String(), nil
}

func (p *Proxy) getClientCertificate(info *tls.CertificateRequestInfo) (*tls.Certificate, error) {
	p.certsMu.RLock()
	defer p.certsMu.RUnlock()
	for i := range p.clientCerts {
		c := p.clientCerts[i]
		if info.SupportsCertificate(&c) == nil {
			return &c, nil
		}
	}
	return &tls.Certificate{}, nil
}

func parseClientCertDER(keyDER []byte, certDERs [][]byte) (tls.Certificate, error) {
	if len(keyDER) == 0 || len(certDERs) == 0 || len(certDERs[0]) == 0 {
		return tls.Certificate{}, errors.New("empty client certificate or key")
	}
	key, err := parsePrivateKeyDER(keyDER)
	if err != nil {
		return tls.Certificate{}, err
	}
	chain := make([][]byte, 0, len(certDERs))
	var leaf *x509.Certificate
	for i, der := range certDERs {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return tls.Certificate{}, err
		}
		if i == 0 {
			leaf = c
		}
		cp := make([]byte, len(der))
		copy(cp, der)
		chain = append(chain, cp)
	}
	return tls.Certificate{
		Certificate: chain,
		PrivateKey:  key,
		Leaf:        leaf,
	}, nil
}

func parsePrivateKeyDER(der []byte) (crypto.PrivateKey, error) {
	if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		return k, nil
	}
	if k, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return k, nil
	}
	if k, err := x509.ParseECPrivateKey(der); err == nil {
		return k, nil
	}
	return nil, errors.New("unsupported private key encoding")
}
