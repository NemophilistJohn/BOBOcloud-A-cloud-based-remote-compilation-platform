// Package tlsidentity keeps the enrollment identity stable while rotating the
// short-lived TLS serving key. A configured CA-issued certificate remains under
// its operator's control; only self-signed identities are managed here.
package tlsidentity

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"bobocloud-server/internal/safefile"
)

const Lifetime = 90 * 24 * time.Hour
const RenewBefore = 30 * 24 * time.Hour

type Identity struct {
	mu              sync.Mutex
	current         atomic.Pointer[tls.Certificate]
	issuer          *x509.Certificate
	signer          crypto.Signer
	host, statePath string
	managed         bool
}

type state struct {
	Version     int    `json:"version"`
	Identity    string `json:"identity"`
	Host        string `json:"host"`
	Certificate string `json:"certificate"`
	Key         string `json:"key"`
}

func serial() (*big.Int, error) { return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128)) }
func hostNames(cert *x509.Certificate, host string) {
	if ip := net.ParseIP(host); ip != nil {
		cert.IPAddresses = []net.IP{ip}
	} else {
		cert.DNSNames = []string{host}
	}
}

// NewRoot returns a ten-year, per-installation root. Never send keyPEM to a client.
func NewRoot(host string, now time.Time) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	n, err := serial()
	if err != nil {
		return nil, nil, err
	}
	cert := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: host}, NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(10, 0, 0),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature}
	hostNames(cert, host)
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), nil
}

func readPrivate(path string) ([]byte, error) {
	return safefile.ReadSmallRegular(filepath.Dir(path), filepath.Base(path), 128*1024)
}

func checkPermissions(path string, forbidden os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&forbidden != 0) {
		return errors.New("unsafe TLS secret permissions")
	}
	return nil
}

func valid(cert *x509.Certificate, now time.Time) error {
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return errors.New("TLS certificate is outside its validity period")
	}
	return nil
}

func Open(certPath, keyPath, statePath, host string, now time.Time) (*Identity, error) {
	certPEM, err := readPrivate(certPath)
	if err != nil {
		return nil, err
	}
	keyPEM, err := readPrivate(keyPath)
	if err != nil {
		return nil, err
	}
	if err = checkPermissions(keyPath, 0007); err != nil {
		return nil, err
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	issuer, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	if host == "" {
		if len(issuer.DNSNames) > 0 {
			host = issuer.DNSNames[0]
		} else if len(issuer.IPAddresses) > 0 {
			host = issuer.IPAddresses[0].String()
		}
	}
	if host == "" {
		return nil, errors.New("TLS public host is required")
	}
	if err = valid(issuer, now); err != nil {
		return nil, err
	}
	i := &Identity{issuer: issuer, host: host, statePath: statePath}
	// Legacy BOBOCloud self-signed end-entity certificates are retained byte for
	// byte as explicitly pinned identity anchors. Their original expiry is NOT extended.
	i.managed = string(issuer.RawIssuer) == string(issuer.RawSubject) && issuer.CheckSignature(issuer.SignatureAlgorithm, issuer.RawTBSCertificate, issuer.Signature) == nil
	if !i.managed {
		if err = issuer.VerifyHostname(host); err != nil {
			return nil, err
		}
		pair.Leaf = issuer
		i.current.Store(&pair)
		return i, nil
	}
	if err = issuer.VerifyHostname(host); err != nil {
		return nil, err
	}
	i.signer = pair.PrivateKey.(crypto.Signer)
	data, err := readPrivate(statePath)
	if err == nil {
		if err = checkPermissions(statePath, 0077); err != nil {
			return nil, err
		}
		var saved state
		if err = json.Unmarshal(data, &saved); err != nil {
			return nil, fmt.Errorf("decode TLS service state: %w", err)
		}
		if saved.Version != 1 || saved.Identity != i.Fingerprint() || saved.Host != host {
			return nil, errors.New("TLS service state does not match the configured identity")
		}
		leaf, loadErr := tls.X509KeyPair([]byte(saved.Certificate), []byte(saved.Key))
		if loadErr != nil {
			return nil, loadErr
		}
		if len(leaf.Certificate) != 2 || string(leaf.Certificate[1]) != string(issuer.Raw) {
			return nil, errors.New("invalid TLS service chain")
		}
		leaf.Leaf, err = x509.ParseCertificate(leaf.Certificate[0])
		if err != nil {
			return nil, err
		}
		if err = issuer.CheckSignature(leaf.Leaf.SignatureAlgorithm, leaf.Leaf.RawTBSCertificate, leaf.Leaf.Signature); err != nil {
			return nil, err
		}
		if err = leaf.Leaf.VerifyHostname(host); err != nil {
			return nil, err
		}
		if leaf.Leaf.NotAfter.After(issuer.NotAfter) || leaf.Leaf.IsCA {
			return nil, errors.New("invalid TLS service validity or authority")
		}
		i.current.Store(&leaf)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err = i.Renew(now); err != nil {
		if current := i.current.Load(); current == nil || valid(current.Leaf, now) != nil {
			return nil, err
		}
		slog.Error("TLS startup renewal failed; retaining the valid serving certificate", "error", err)
	}
	return i, nil
}

func (i *Identity) Fingerprint() string {
	sum := sha256.Sum256(i.issuer.Raw)
	return hex.EncodeToString(sum[:])
}
func (i *Identity) Managed() bool { return i.managed }

// Renew persists both certificate and key in one atomic file before publishing
// the new in-memory pair. Failed writes leave the last working pair untouched.
func (i *Identity) Renew(now time.Time) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if err := valid(i.issuer, now); err != nil {
		return err
	}
	if !i.managed {
		return nil
	}
	old := i.current.Load()
	if old != nil && string(old.Leaf.RawSubject) != string(old.Leaf.RawIssuer) && valid(old.Leaf, now) == nil && (old.Leaf.NotAfter.Sub(now) > RenewBefore || !old.Leaf.NotAfter.Before(i.issuer.NotAfter)) {
		return nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	n, err := serial()
	if err != nil {
		return err
	}
	until := now.Add(Lifetime)
	if until.After(i.issuer.NotAfter) {
		until = i.issuer.NotAfter
	}
	leaf := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: i.host, OrganizationalUnit: []string{"BOBOCLOUD serving certificate"}}, NotBefore: now.Add(-5 * time.Minute), NotAfter: until,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	// Retain configured aliases as well as the enrollment endpoint. Rotation
	// must not strand clients using another SAN of the same pinned identity.
	leaf.DNSNames = append([]string(nil), i.issuer.DNSNames...)
	leaf.IPAddresses = append([]net.IP(nil), i.issuer.IPAddresses...)
	if !i.issuer.IsCA {
		// Legacy non-CA issuers can disappear from the runtime's parsed chain.
		// Carry the public anchor inside the signed leaf; its original pin,
		// signature and validity still have to be verified by the client.
		leaf.ExtraExtensions = []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 3}, Value: i.issuer.Raw}}
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, i.issuer, &key.PublicKey, i.signer)
	if err != nil {
		return err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	chain := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: i.issuer.Raw})...)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})
	pair, err := tls.X509KeyPair(chain, keyPEM)
	if err != nil {
		return err
	}
	pair.Leaf, err = x509.ParseCertificate(der)
	if err != nil {
		return err
	}
	data, err := json.Marshal(state{1, i.Fingerprint(), i.host, string(chain), string(keyPEM)})
	if err != nil {
		return err
	}
	if err = writeAtomic(i.statePath, data); err != nil {
		return err
	}
	i.current.Store(&pair)
	return nil
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if _, err := safefile.RealDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("unsafe TLS service state")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tls-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = f.Chmod(0600)
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (i *Identity) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	pair := i.current.Load()
	if pair == nil {
		return nil, errors.New("TLS service certificate unavailable")
	}
	now := time.Now()
	if err := valid(i.issuer, now); err != nil {
		return nil, err
	}
	if err := valid(pair.Leaf, now); err != nil {
		return nil, err
	}
	return pair, nil
}

// All API/WebSocket/DAP listeners share this identity. Existing connections do
// not renegotiate; fresh handshakes atomically see the latest serving pair.
func (i *Identity) Config() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: i.GetCertificate, SessionTicketsDisabled: true}
}

func (i *Identity) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := i.Renew(now); err != nil {
				slog.Error("TLS renewal failed; retaining the last serving certificate", "error", err)
			}
		}
	}
}
