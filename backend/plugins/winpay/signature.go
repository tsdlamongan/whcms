package winpay

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
)

// digest hashes METHOD:path:sha256(minified body):timestamp.
func digest(method, path string, body []byte, timestamp string) []byte {
	var compact bytes.Buffer
	if json.Compact(&compact, body) == nil {
		body = compact.Bytes()
	}
	bodyHash := sha256.Sum256(body)
	sum := sha256.Sum256([]byte(method + ":" + path + ":" + hex.EncodeToString(bodyHash[:]) + ":" + timestamp))
	return sum[:]
}

func sign(key *rsa.PrivateKey, method, path string, body []byte, timestamp string) (string, error) {
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest(method, path, body, timestamp))
	return base64.StdEncoding.EncodeToString(sig), err
}

func verify(key *rsa.PublicKey, method, path string, body []byte, timestamp, signature string) bool {
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return false
	}
	sum := digest(method, path, body, timestamp)
	if key.N.BitLen() < 1024 {
		return verifyShortKey(key, sum, sig)
	}
	return rsa.VerifyPKCS1v15(key, crypto.SHA256, sum, sig) == nil
}

// verifyShortKey is PKCS #1 v1.5 for a 128-byte key whose top bits are zero.
// WinPay's sandbox key has 1023 bits, and crypto/rsa refuses less than 1024.
func verifyShortKey(key *rsa.PublicKey, sum, sig []byte) bool {
	const size = 128
	s := new(big.Int).SetBytes(sig)
	if key.Size() != size || len(sig) != size || s.Cmp(key.N) >= 0 {
		return false
	}
	want := append([]byte{0, 1}, bytes.Repeat([]byte{0xff}, size-3-len(sha256Prefix)-len(sum))...)
	want = append(append(append(want, 0), sha256Prefix...), sum...)
	got := s.Exp(s, big.NewInt(int64(key.E)), key.N).FillBytes(make([]byte, size))
	return bytes.Equal(got, want)
}

// sha256Prefix is the ASN.1 header in front of a SHA-256 hash (RFC 8017, section 9.2).
var sha256Prefix = []byte{
	0x30, 0x31, 0x30, 0x0d, 0x06, 0x09, 0x60, 0x86, 0x48, 0x01, 0x65, 0x03, 0x04, 0x02, 0x01, 0x05, 0x00, 0x04, 0x20,
}

var notKeyData = regexp.MustCompile(`-----[A-Z ]+-----|\\n|\s+`)

// der reads a PEM key, also when an env file or a form flattened its line
// breaks, or the bare base64 that WinPay sends by email.
func der(key string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(notKeyData.ReplaceAllString(key, ""))
}

func privateKey(s string) (*rsa.PrivateKey, error) {
	b, err := der(s)
	if err != nil {
		return nil, err
	}
	if key, err := x509.ParsePKCS1PrivateKey(b); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(b)
	if err != nil {
		return nil, err
	}
	if key, ok := parsed.(*rsa.PrivateKey); ok {
		return key, nil
	}
	return nil, errors.New("not an RSA key")
}

func publicKey(s string) (*rsa.PublicKey, error) {
	b, err := der(s)
	if err != nil {
		return nil, err
	}
	parsed, err := x509.ParsePKIXPublicKey(b)
	if err != nil {
		return nil, err
	}
	if key, ok := parsed.(*rsa.PublicKey); ok {
		return key, nil
	}
	return nil, errors.New("not an RSA key")
}
