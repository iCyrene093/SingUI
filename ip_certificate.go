package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/mholt/acmez/v3"
	"github.com/mholt/acmez/v3/acme"
)

const letsEncryptDirectory = "https://acme-v02.api.letsencrypt.org/directory"

// An order contains just one IP. Serve only its HTTP-01 resource while the CA
// is checking it, independently of the panel's HTTPS listener.
type ipChallenge struct {
	network, address string
	server           *http.Server
}

func (s *ipChallenge) Present(ctx context.Context, ch acme.Challenge) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, s.network, s.address)
	if err != nil {
		return fmt.Errorf("IP 证书验证需要可用的 HTTP 监听端口: %w", err)
	}
	s.server = &http.Server{
		ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != ch.HTTP01ResourcePath() {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			io.WriteString(w, ch.KeyAuthorization)
		}),
	}
	go s.server.Serve(ln)
	return nil
}

func (s *ipChallenge) CleanUp(context.Context, acme.Challenge) error {
	if s.server != nil {
		return s.server.Close()
	}
	return nil
}

func freshECKey() (*ecdsa.PrivateKey, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}), nil
}

func ipAccountKey(path string) (*ecdsa.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key, encoded, err := freshECKey()
		if err != nil {
			return nil, err
		}
		if err = os.WriteFile(path, encoded, 0600); err != nil {
			return nil, err
		}
		return key, nil
	}
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("ACME 账户密钥损坏")
	}
	return x509.ParseECPrivateKey(block.Bytes)
}

// The installer supplies temporary output paths and deploys the validated
// pair as one atomic switch. Reuse the account key across renewals.
func issueIPCertificate(directory, address, host, accountPath, email, certPath, keyPath string) error {
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return errors.New("申请 IP 证书需要公网 IPv4 或 IPv6 地址")
	}
	network := "tcp4"
	if ip.To4() == nil {
		network = "tcp6"
	}
	solver := &ipChallenge{network: network, address: address}
	client := acmez.Client{Client: &acme.Client{Directory: directory}, ChallengeSolvers: map[string]acmez.Solver{acme.ChallengeTypeHTTP01: solver}}
	accountKey, err := ipAccountKey(accountPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	account := acme.Account{PrivateKey: accountKey, TermsOfServiceAgreed: true}
	if email != "" {
		account.Contact = []string{"mailto:" + email}
	}
	// RFC 8555 section 7.3 returns the existing account for a registered key.
	account, err = client.NewAccount(ctx, account)
	if err != nil {
		return err
	}
	key, keyPEM, err := freshECKey()
	if err != nil {
		return err
	}
	csr, err := acmez.NewCSR(key, []string{ip.String()})
	if err != nil {
		return err
	}
	params, err := acmez.OrderParametersFromCSR(account, csr)
	if err != nil {
		return err
	}
	params.Profile = "shortlived"
	chains, err := client.ObtainCertificate(ctx, params)
	if err != nil {
		return err
	}
	if len(chains) == 0 {
		return errors.New("ACME 未返回证书链")
	}
	if err = os.WriteFile(keyPath, keyPEM, 0600); err != nil {
		return err
	}
	return os.WriteFile(certPath, chains[0].ChainPEM, 0600)
}
