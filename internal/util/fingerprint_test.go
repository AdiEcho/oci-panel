package util

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"strings"
	"testing"
)

func newTestPrivateKeyPEM(t *testing.T, pkcs8 bool) (pemBytes []byte, expected string) {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	sum := md5.Sum(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02x", b)
	}
	expected = strings.Join(parts, ":")

	if pkcs8 {
		block, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatalf("marshal pkcs8: %v", err)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: block}), expected
	}

	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), expected
}

func TestFingerprintFromPrivateKeyPEM(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pkcs8 bool
	}{
		{name: "pkcs1"},
		{name: "pkcs8", pkcs8: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pemBytes, expected := newTestPrivateKeyPEM(t, tc.pkcs8)

			got, err := FingerprintFromPrivateKeyPEM(pemBytes)
			if err != nil {
				t.Fatalf("FingerprintFromPrivateKeyPEM: %v", err)
			}
			if got != expected {
				t.Fatalf("fingerprint = %q, want %q", got, expected)
			}
		})
	}
}

func TestFingerprintFromPrivateKeyPEMRejectsInvalidInput(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	publicKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})

	for name, input := range map[string][]byte{
		"empty":   nil,
		"not pem": []byte("not a pem document"),
		"public":  publicKeyPEM,
		"garbage": pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: []byte("garbage")}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := FingerprintFromPrivateKeyPEM(input); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestSameFingerprint(t *testing.T) {
	const canonical = "87:d8:1a:2b:3c"
	for _, candidate := range []string{
		"87:d8:1a:2b:3c",
		"87:D8:1A:2B:3C",
		"87d81a2b3c",
		" 87:d8:1a:2b:3c ",
		"87-d8-1a-2b-3c",
	} {
		if !SameFingerprint(canonical, candidate) {
			t.Fatalf("SameFingerprint(%q, %q) = false, want true", canonical, candidate)
		}
	}
	if SameFingerprint(canonical, "87:d8:1a:2b:3d") {
		t.Fatal("different fingerprints reported as equal")
	}
}
