package util

import (
	"crypto/md5"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

// FingerprintFromPrivateKeyPEM returns the OCI API key fingerprint for a
// PEM-encoded RSA private key: the MD5 of the DER-encoded PKIX public key,
// written as lowercase colon-separated hex (for example 87:d8:...).
//
// OCI rejects requests whose Authorization keyId carries a fingerprint that
// does not belong to the uploaded key, so this lets the panel fail before the
// round trip with an actionable message.
func FingerprintFromPrivateKeyPEM(pemBytes []byte) (string, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return "", errors.New("私钥不是有效的 PEM 格式")
	}

	var key *rsa.PrivateKey
	if parsed, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = parsed
	} else if parsedAny, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := parsedAny.(*rsa.PrivateKey)
		if !ok {
			return "", errors.New("私钥不是 RSA 密钥")
		}
		key = rsaKey
	} else {
		return "", errors.New("私钥不是有效的 RSA 私钥（请确认上传的是私钥文件）")
	}

	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", fmt.Errorf("encode public key: %w", err)
	}
	sum := md5.Sum(der)

	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02x", b)
	}
	return strings.Join(parts, ":"), nil
}

// SameFingerprint reports whether two OCI fingerprints are equal, ignoring
// case, colons, spaces and dashes. Users often paste fingerprints copied from
// the console with different separators.
func SameFingerprint(a, b string) bool {
	return normalizeFingerprint(a) == normalizeFingerprint(b)
}

func normalizeFingerprint(s string) string {
	replacer := strings.NewReplacer(":", "", " ", "", "-", "")
	return strings.ToLower(replacer.Replace(strings.TrimSpace(s)))
}
