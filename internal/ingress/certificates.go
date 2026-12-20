package ingress

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var pemName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}\.pem$`)

// Only declared PEM targets get a placeholder. A misspelled route alias must fail nginx -t.
func writeTestCertificates(dir string, secrets []mount) error {
	var pair []byte
	for _, secret := range secrets {
		name := secret.Target
		if name == "" {
			name = secret.Source
		}
		if !strings.HasSuffix(name, ".pem") {
			continue
		}
		name = strings.TrimPrefix(name, "/run/secrets/")
		if !pemName.MatchString(name) {
			return fmt.Errorf("invalid exporter PEM target %q", name)
		}
		if pair == nil {
			var err error
			pair, err = temporaryPair()
			if err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(dir, name), pair, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func temporaryPair() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    now.Add(-time.Minute),
		NotAfter:     now.Add(time.Hour),
		DNSNames:     []string{"example.org"},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, key.Public(), key)
	if err != nil {
		return nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})...), nil
}
