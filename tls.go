package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
	"regexp"
	"sync"
	"time"
)

var prefixPattern = regexp.MustCompile("^/[A-Za-z0-9_-]{1,128}$")

func validPrefix(path string) bool { return path == "" || prefixPattern.MatchString(path) }

// Use the same key parser as the server. Verify locally against system roots,
// including intermediates supplied in the full chain, without contacting a CA.
func verifyPanelCertificate(domain, cert, key string) (*x509.Certificate, error) {
	if domain == "" {
		return nil, errors.New("missing TLS domain")
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	if leaf.IsCA {
		return nil, errors.New("refusing to deploy a CA private key")
	}
	chain := x509.NewCertPool()
	for _, der := range pair.Certificate[1:] {
		issuer, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, err
		}
		chain.AddCert(issuer)
	}
	_, err = leaf.Verify(x509.VerifyOptions{DNSName: domain, Intermediates: chain})
	return leaf, err
}

// Rotation replaces the containing symlink atomically. Retain the last valid
// chain if the replacement is incomplete or its key does not match.
func certificateLoader(cert, key string) (func(*tls.ClientHelloInfo) (*tls.Certificate, error), error) {
	current, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, err
	}
	cached := &current
	var mu sync.Mutex
	var last os.FileInfo
	var checked time.Time
	return func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(checked) > time.Second {
			checked = time.Now()
			info, e := os.Stat(cert)
			if e == nil && (last == nil || !os.SameFile(last, info) || !last.ModTime().Equal(info.ModTime())) {
				if next, e := tls.LoadX509KeyPair(cert, key); e == nil {
					// An in-flight handshake may still be using the previous pair.
					cached = &next
					last = info
				}
			}
		}
		return cached, nil
	}, nil
}
