package main

import (
	"crypto/tls"
	"os"
	"regexp"
	"sync"
	"time"
)

var prefixPattern = regexp.MustCompile("^/[A-Za-z0-9_-]{1,128}$")

func validPrefix(path string) bool { return path == "" || prefixPattern.MatchString(path) }

// Rotation replaces the containing symlink atomically. Retain the last valid
// chain if the replacement is incomplete or its key does not match.
func certificateLoader(cert, key string) (func(*tls.ClientHelloInfo) (*tls.Certificate, error), error) {
	current, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, err
	}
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
					current = next
					last = info
				}
			}
		}
		return &current, nil
	}, nil
}
