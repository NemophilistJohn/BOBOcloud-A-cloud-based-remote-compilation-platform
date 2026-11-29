package tlsidentity

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func fixture(t *testing.T, legacy bool) (string, string, string, time.Time) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	dir := t.TempDir()
	cert, key, err := NewRoot("127.0.0.1", now.AddDate(-1, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if legacy {
		pair, e := tls.X509KeyPair(cert, key)
		if e != nil {
			t.Fatal(e)
		}
		n, e := serial()
		if e != nil {
			t.Fatal(e)
		}
		old := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: "127.0.0.1"}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(3, 0, 0), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature}
		der, e := x509.CreateCertificate(rand.Reader, old, old, pair.PrivateKey.(*ecdsa.PrivateKey).Public(), pair.PrivateKey)
		if e != nil {
			t.Fatal(e)
		}
		cert = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	cp, kp, sp := filepath.Join(dir, "root.crt"), filepath.Join(dir, "root.key"), filepath.Join(dir, "service.json")
	if err = os.WriteFile(cp, cert, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(kp, key, 0600); err != nil {
		t.Fatal(err)
	}
	return cp, kp, sp, now
}

func TestRenewalKeepsIdentityAndOfflineTrust(t *testing.T) {
	cp, kp, sp, now := fixture(t, false)
	i, err := Open(cp, kp, sp, "127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	rootBefore, _ := os.ReadFile(cp)
	keyBefore, _ := os.ReadFile(kp)
	first := i.current.Load()
	if string(first.Leaf.RawSubject) == string(first.Leaf.RawIssuer) {
		t.Fatal("serving leaf must be distinguishable from the self-issued identity by OpenSSL")
	}
	roots := x509.NewCertPool()
	roots.AddCert(i.issuer)
	if _, err = first.Leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "127.0.0.1", CurrentTime: now}); err != nil {
		t.Fatal(err)
	}
	if err = i.Renew(now.Add(59 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if i.current.Load() != first {
		t.Fatal("renewed too early")
	}
	if err = i.Renew(now.Add(61 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if string(i.current.Load().Certificate[0]) == string(first.Certificate[0]) {
		t.Fatal("certificate not renewed")
	}
	if i.current.Load().PrivateKey.(*ecdsa.PrivateKey).Equal(first.PrivateKey) {
		t.Fatal("serving key reused")
	}
	// Simulate a server shut down for years and a client retaining only its
	// original root. No intermediate renewals or migration window are required.
	later := now.AddDate(4, 0, 0)
	restarted, err := Open(cp, kp, sp, "127.0.0.1", later)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = restarted.current.Load().Leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "127.0.0.1", CurrentTime: later}); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(cp)
	afterKey, _ := os.ReadFile(kp)
	if string(rootBefore) != string(after) || string(keyBefore) != string(afterKey) {
		t.Fatal("root changed")
	}
}

func TestLegacyIdentityAndFailurePreservation(t *testing.T) {
	cp, kp, sp, now := fixture(t, true)
	i, err := Open(cp, kp, sp, "127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	leaf := i.current.Load()
	if i.issuer.IsCA {
		t.Fatal("fixture must exercise non-CA legacy identity")
	}
	if err = i.issuer.CheckSignature(leaf.Leaf.SignatureAlgorithm, leaf.Leaf.RawTBSCertificate, leaf.Leaf.Signature); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(sp); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(sp, 0700); err != nil {
		t.Fatal(err)
	}
	if err = i.Renew(now.Add(61 * 24 * time.Hour)); err == nil {
		t.Fatal("unsafe state accepted")
	}
	if i.current.Load() != leaf {
		t.Fatal("failed persistence replaced live key")
	}
	if _, err = Open(cp, kp, sp, "127.0.0.1", now); err == nil {
		t.Fatal("unsafe state accepted on restart")
	}
	if err = i.Renew(now.AddDate(4, 0, 0)); err == nil {
		t.Fatal("expired identity was silently replaced")
	}
}

func TestAtomicRenewalConcurrentHandshakes(t *testing.T) {
	cp, kp, sp, now := fixture(t, false)
	i, err := Open(cp, kp, sp, "127.0.0.1", now.Add(-61*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for n := 0; n < 12; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				pair, err := i.GetCertificate(nil)
				if err != nil || pair == nil || len(pair.Certificate) != 2 {
					t.Errorf("incomplete published pair: %v", err)
				}
			}
		}()
	}
	if err = i.Renew(now); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
}

func TestPersistedStateIsBoundAndCorruptionFailsClosed(t *testing.T) {
	cp, kp, sp, now := fixture(t, false)
	i, err := Open(cp, kp, sp, "127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	before := i.current.Load().Certificate[0]
	again, err := Open(cp, kp, sp, "127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(again.current.Load().Certificate[0]) {
		t.Fatal("restart churned certificate")
	}
	if err = os.WriteFile(sp, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(cp, kp, sp, "127.0.0.1", now); err == nil {
		t.Fatal("corruption silently reset")
	}
	if _, err = Open(cp, kp, sp, "different.test", now); err == nil {
		t.Fatal("wrong hostname accepted")
	}
}

func TestLiveTLSRotationPreservesOpenConnections(t *testing.T) {
	cp, kp, sp, now := fixture(t, false)
	i, err := Open(cp, kp, sp, "127.0.0.1", now.Add(-61*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", i.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		var workers sync.WaitGroup
		defer workers.Wait()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				_, _ = io.Copy(conn, conn)
			}()
		}
	}()
	roots := x509.NewCertPool()
	roots.AddCert(i.issuer)
	dial := func() *tls.Conn {
		t.Helper()
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", listener.Addr().String(), &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		return conn
	}
	first := dial()
	firstLeaf := first.ConnectionState().PeerCertificates[0]
	if err = i.Renew(now); err != nil {
		t.Fatal(err)
	}
	second := dial()
	if firstLeaf.Equal(second.ConnectionState().PeerCertificates[0]) {
		t.Fatal("new handshake did not receive the renewed certificate")
	}
	if _, err = first.Write([]byte("still connected")); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, len("still connected"))
	if _, err = io.ReadFull(first, data); err != nil || string(data) != "still connected" {
		t.Fatalf("existing connection interrupted: %q %v", data, err)
	}
	_ = first.Close()
	_ = second.Close()
	_ = listener.Close()
	<-done
}

func TestValidityAndRenewalWorkerCancellation(t *testing.T) {
	cp, kp, sp, now := fixture(t, false)
	i, err := Open(cp, kp, sp, "127.0.0.1", now.Add(-Lifetime-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = i.GetCertificate(nil); err == nil {
		t.Fatal("expired serving certificate accepted")
	}
	if err = i.Renew(now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = i.GetCertificate(nil); err == nil {
		t.Fatal("future serving certificate accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { i.Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("TLS renewal worker did not stop")
	}
}

func TestUnsafeSecretPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file permissions")
	}
	cp, kp, sp, now := fixture(t, false)
	if err := os.Chmod(kp, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(cp, kp, sp, "127.0.0.1", now); err == nil {
		t.Fatal("world-readable issuer key accepted")
	}
	if err := os.Chmod(kp, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(cp, kp, sp, "127.0.0.1", now); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sp, 0640); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(cp, kp, sp, "127.0.0.1", now); err == nil {
		t.Fatal("group-readable serving secret accepted")
	}
}

func TestExternallyIssuedCertificateRemainsOperatorManaged(t *testing.T) {
	cp, kp, sp, now := fixture(t, false)
	rootPEM, _ := os.ReadFile(cp)
	rootKey, _ := os.ReadFile(kp)
	rootPair, err := tls.X509KeyPair(rootPEM, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootPair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	otherPEM, otherKey, err := NewRoot("127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	other, err := tls.X509KeyPair(otherPEM, otherKey)
	if err != nil {
		t.Fatal(err)
	}
	n, err := serial()
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: "127.0.0.1"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(Lifetime), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, root, other.PrivateKey.(*ecdsa.PrivateKey).Public(), rootPair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	externalPEM := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), rootPEM...)
	if err = os.WriteFile(cp, externalPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(kp, otherKey, 0600); err != nil {
		t.Fatal(err)
	}
	i, err := Open(cp, kp, sp, "127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	if i.Managed() {
		t.Fatal("externally issued certificate treated as a root")
	}
	if err = i.Renew(now.Add(61 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	pair, err := i.GetCertificate(nil)
	if err != nil || string(pair.Certificate[0]) != string(der) {
		t.Fatalf("external serving certificate replaced: %v", err)
	}
	if _, err = os.Stat(sp); !os.IsNotExist(err) {
		t.Fatalf("external certificate created managed state: %v", err)
	}
}

func TestRenewalPreservesConfiguredHostAliases(t *testing.T) {
	cp, kp, sp, now := fixture(t, false)
	certPEM, _ := os.ReadFile(cp)
	keyPEM, _ := os.ReadFile(kp)
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	root.DNSNames = []string{"cloud.example"}
	der, err := x509.CreateCertificate(rand.Reader, root, root, root.PublicKey, pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(cp, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	i, err := Open(cp, kp, sp, "127.0.0.1", now)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"127.0.0.1", "cloud.example"} {
		if err = i.current.Load().Leaf.VerifyHostname(host); err != nil {
			t.Fatal(err)
		}
	}
}
