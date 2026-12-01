package mitm

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func makeTestClientCert(t *testing.T, caCN, clientCN string) (*x509.CertPool, []byte, [][]byte) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: caCN},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(caCert)

	cliKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cliTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: clientCN},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	cliDER, err := x509.CreateCertificate(rand.Reader, cliTmpl, caCert, &cliKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(cliKey)
	if err != nil {
		t.Fatal(err)
	}
	return pool, keyDER, [][]byte{cliDER}
}

func TestClientCertForwardedToMTLSUpstream(t *testing.T) {
	pool, keyDER, certDERs := makeTestClientCert(t, "Test Client CA", "test-mtls-client")
	otherPool, _, _ := makeTestClientCert(t, "Unrelated CA", "other-client")

	// Server simulating Cloudflare mTLS (VerifyClientCertIfGiven + 403 when missing).
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "missing client certificate", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte("hello " + r.TLS.PeerCertificates[0].Subject.CommonName))
	}))
	srv.TLS = &tls.Config{
		ClientAuth: tls.VerifyClientCertIfGiven,
		ClientCAs:  pool,
	}
	srv.StartTLS()
	defer srv.Close()

	// Server with an unrelated Client CA: must NOT receive our captured cert.
	other := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
			http.Error(w, "unexpected client cert leaked", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("no-cert-ok"))
	}))
	other.TLS = &tls.Config{
		ClientAuth: tls.VerifyClientCertIfGiven,
		ClientCAs:  otherPool,
	}
	other.StartTLS()
	defer other.Close()

	p, _, client := start(t)
	p.SetInspect(true)

	// Before capturing the client cert, the mTLS server rejects with 403.
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("initial GET: %v", err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status before cert = %d, want 403", resp.StatusCode)
	}

	// Register the captured cert; duplicate registration is a no-op.
	subj, err := p.AddClientCertDER(keyDER, certDERs)
	if err != nil {
		t.Fatalf("AddClientCertDER: %v", err)
	}
	if subj != "CN=test-mtls-client" {
		t.Fatalf("subject = %q, want CN=test-mtls-client", subj)
	}
	if _, err := p.AddClientCertDER(keyDER, certDERs); err != nil {
		t.Fatalf("duplicate AddClientCertDER: %v", err)
	}

	// Now the proxy presents the matching client cert and gets 200.
	resp, err = client.Get(srv.URL)
	if err != nil {
		t.Fatalf("mTLS GET: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "hello test-mtls-client" {
		t.Fatalf("got %d %q, want 200 %q", resp.StatusCode, body, "hello test-mtls-client")
	}

	// Unrelated mTLS server does not receive our client cert.
	resp, err = client.Get(other.URL)
	if err != nil {
		t.Fatalf("other GET: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "no-cert-ok" {
		t.Fatalf("other got %d %q, want 200 %q", resp.StatusCode, body, "no-cert-ok")
	}
}
