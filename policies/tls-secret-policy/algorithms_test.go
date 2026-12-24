package main

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// dsaCertificate is a self-signed certificate with a DSA key, generated with
// openssl because Go cannot create DSA certificates.
const dsaCertificate = `-----BEGIN CERTIFICATE-----
MIIC3jCCAoygAwIBAgIUNDVeh5p7wxPdh5mR8Xq3qTUHqfUwCwYJYIZIAWUDBAMC
MBMxETAPBgNVBAMMCGRzYS50ZXN0MCAXDTI2MTIxMTEyMDcyN1oYDzIxMjYxMTE3
MTIwNzI3WjATMREwDwYDVQQDDAhkc2EudGVzdDCCAb8wggEzBgcqhkjOOAQBMIIB
JgKBgQDfQN6SP75ka0plalPCuPEuoXqTHvkDObtuC0QZ/LFqHFh4sDl1YONrGRDp
3l4x+AuUo51M3jrQ1ioA5ofTPG2eJTpavW2nbtIWz8Tlg7NbwV5LVRJqXRtjMLTA
GtmcTXHxMuMVLK1ttcRdVQQXGMcUpW9J52uoWxTN2+SogCp4vQIdAJkEfuw+AtU1
Rb6fH3vfl3AwINXdkCDb8DOX6zECgYAaKZg2qESjfm//3Y/HTd6BZ4SZ2qlKGE11
9l8c/8UL0Let8tQy8xcFklHMkbO9wAz7jIPqFUcq2VvdT6I6e7Tw4rGP68K18jW9
rxIRW+R7uHO18FgnKduXVOeRikW4VVrElLCq30EBmf0+RkFuYb6hoo1LOMKAeVki
tLDULPDA4gOBhQACgYEAs8bznSaglie60bcjkPNWzkjTVHjq9xCms9dl+g6ZXhc4
D80DTUwjoep2s50r9Bgluqj67sjGuwAeEQSR+Xx5HPW8FcTXbYqEpv1qLICxA54Q
KTEM9E0u+eaLWuRg0quXweOil6ZEFJ7iI9qWna1t1bCCr55EED6OlNIYVhtojTSj
UzBRMB0GA1UdDgQWBBRYqx/9Pckl8g4heo/zhiY3AZQWXDAfBgNVHSMEGDAWgBRY
qx/9Pckl8g4heo/zhiY3AZQWXDAPBgNVHRMBAf8EBTADAQH/MAsGCWCGSAFlAwQD
AgM/ADA8Ahx1YlCYceqUqj01Hi+UYO2iQRXwyPloLg2o2tbUAhwmx3S859gomkeP
0BLVhT9GiND7SltQkrehGonR
-----END CERTIFICATE-----
`

//nolint:gochecknoglobals // keys are expensive to generate, they are created once per test run.
var (
	rsa2048Key = sync.OnceValue(func() crypto.Signer { return mustRSAKey(2048) })
	rsa3072Key = sync.OnceValue(func() crypto.Signer { return mustRSAKey(3072) })
)

func mustRSAKey(bits int) crypto.Signer {
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		panic(err)
	}

	return key
}

func ecdsaKey(t *testing.T, curve elliptic.Curve) crypto.Signer {
	t.Helper()

	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatalf("cannot generate ECDSA key: %v", err)
	}

	return key
}

func ed25519Key(t *testing.T) crypto.Signer {
	t.Helper()

	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("cannot generate Ed25519 key: %v", err)
	}

	return key
}

func mldsaKey(t *testing.T, params mldsa.Parameters) crypto.Signer {
	t.Helper()

	key, err := mldsa.GenerateKey(params)
	if err != nil {
		t.Fatalf("cannot generate ML-DSA key: %v", err)
	}

	return key
}

// newCertificate creates a certificate for the subject key, signed by the
// issuer key. A zero signature algorithm lets Go choose the default one.
func newCertificate(
	t *testing.T, subject, issuer crypto.Signer, signatureAlgorithm x509.SignatureAlgorithm,
) *x509.Certificate {
	t.Helper()

	issuerTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "issuer"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	template := &x509.Certificate{
		SerialNumber:       big.NewInt(2),
		Subject:            pkix.Name{CommonName: "leaf"},
		NotBefore:          time.Now().Add(-time.Hour),
		NotAfter:           time.Now().Add(time.Hour),
		SignatureAlgorithm: signatureAlgorithm,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, issuerTemplate, subject.Public(), issuer)
	if err != nil {
		t.Fatalf("cannot create certificate: %v", err)
	}

	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("cannot parse certificate: %v", err)
	}

	return certificate
}

func TestAlgorithmNames(t *testing.T) {
	tests := []struct {
		name      string
		subject   func(*testing.T) crypto.Signer
		issuer    func(*testing.T) crypto.Signer
		signature x509.SignatureAlgorithm
		wantKey   string
		wantSig   string
	}{
		{
			name:      "RSA key with PKCS#1 SHA-1",
			subject:   func(*testing.T) crypto.Signer { return rsa2048Key() },
			issuer:    func(*testing.T) crypto.Signer { return rsa2048Key() },
			signature: x509.SHA1WithRSA,
			wantKey:   "rsa", wantSig: "rsa-pkcs1-sha1",
		},
		{
			name:      "RSA key with PKCS#1 SHA-256",
			subject:   func(*testing.T) crypto.Signer { return rsa2048Key() },
			issuer:    func(*testing.T) crypto.Signer { return rsa2048Key() },
			signature: x509.SHA256WithRSA,
			wantKey:   "rsa", wantSig: "rsa-pkcs1-sha256",
		},
		{
			name:      "RSA key with PKCS#1 SHA-384",
			subject:   func(*testing.T) crypto.Signer { return rsa2048Key() },
			issuer:    func(*testing.T) crypto.Signer { return rsa2048Key() },
			signature: x509.SHA384WithRSA,
			wantKey:   "rsa", wantSig: "rsa-pkcs1-sha384",
		},
		{
			name:      "RSA key with PKCS#1 SHA-512",
			subject:   func(*testing.T) crypto.Signer { return rsa2048Key() },
			issuer:    func(*testing.T) crypto.Signer { return rsa2048Key() },
			signature: x509.SHA512WithRSA,
			wantKey:   "rsa", wantSig: "rsa-pkcs1-sha512",
		},
		{
			name:      "RSA key with PSS SHA-256",
			subject:   func(*testing.T) crypto.Signer { return rsa2048Key() },
			issuer:    func(*testing.T) crypto.Signer { return rsa2048Key() },
			signature: x509.SHA256WithRSAPSS,
			wantKey:   "rsa", wantSig: "rsa-pss-sha256",
		},
		{
			name:      "RSA key with PSS SHA-384",
			subject:   func(*testing.T) crypto.Signer { return rsa2048Key() },
			issuer:    func(*testing.T) crypto.Signer { return rsa2048Key() },
			signature: x509.SHA384WithRSAPSS,
			wantKey:   "rsa", wantSig: "rsa-pss-sha384",
		},
		{
			name:      "RSA key with PSS SHA-512",
			subject:   func(*testing.T) crypto.Signer { return rsa2048Key() },
			issuer:    func(*testing.T) crypto.Signer { return rsa2048Key() },
			signature: x509.SHA512WithRSAPSS,
			wantKey:   "rsa", wantSig: "rsa-pss-sha512",
		},
		{
			name:      "ECDSA P-224 key with ECDSA SHA-1",
			subject:   func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P224()) },
			issuer:    func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P224()) },
			signature: x509.ECDSAWithSHA1,
			wantKey:   "ecdsa-p224", wantSig: "ecdsa-sha1",
		},
		{
			name:      "ECDSA P-256 key with ECDSA SHA-256",
			subject:   func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P256()) },
			issuer:    func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P256()) },
			signature: x509.ECDSAWithSHA256,
			wantKey:   "ecdsa-p256", wantSig: "ecdsa-sha256",
		},
		{
			name:      "ECDSA P-384 key with ECDSA SHA-384",
			subject:   func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P384()) },
			issuer:    func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P384()) },
			signature: x509.ECDSAWithSHA384,
			wantKey:   "ecdsa-p384", wantSig: "ecdsa-sha384",
		},
		{
			name:      "ECDSA P-521 key with ECDSA SHA-512",
			subject:   func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P521()) },
			issuer:    func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P521()) },
			signature: x509.ECDSAWithSHA512,
			wantKey:   "ecdsa-p521", wantSig: "ecdsa-sha512",
		},
		{
			name:      "Ed25519 key with Ed25519",
			subject:   ed25519Key,
			issuer:    ed25519Key,
			signature: x509.PureEd25519,
			wantKey:   "ed25519", wantSig: "ed25519",
		},
		{
			name:      "ML-DSA-44 key with ML-DSA-44",
			subject:   func(t *testing.T) crypto.Signer { return mldsaKey(t, mldsa.MLDSA44()) },
			issuer:    func(t *testing.T) crypto.Signer { return mldsaKey(t, mldsa.MLDSA44()) },
			signature: x509.MLDSA44,
			wantKey:   "ml-dsa-44", wantSig: "ml-dsa-44",
		},
		{
			name:      "ML-DSA-65 key with ML-DSA-65",
			subject:   func(t *testing.T) crypto.Signer { return mldsaKey(t, mldsa.MLDSA65()) },
			issuer:    func(t *testing.T) crypto.Signer { return mldsaKey(t, mldsa.MLDSA65()) },
			signature: x509.MLDSA65,
			wantKey:   "ml-dsa-65", wantSig: "ml-dsa-65",
		},
		{
			name:      "ML-DSA-87 key with ML-DSA-87",
			subject:   func(t *testing.T) crypto.Signer { return mldsaKey(t, mldsa.MLDSA87()) },
			issuer:    func(t *testing.T) crypto.Signer { return mldsaKey(t, mldsa.MLDSA87()) },
			signature: x509.MLDSA87,
			wantKey:   "ml-dsa-87", wantSig: "ml-dsa-87",
		},
		{
			name:      "key and signature algorithms are independent",
			subject:   func(*testing.T) crypto.Signer { return rsa3072Key() },
			issuer:    func(t *testing.T) crypto.Signer { return ecdsaKey(t, elliptic.P256()) },
			signature: x509.ECDSAWithSHA256,
			wantKey:   "rsa", wantSig: "ecdsa-sha256",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			certificate := newCertificate(t, test.subject(t), test.issuer(t), test.signature)

			if got := keyAlgorithm(certificate); got != test.wantKey {
				t.Errorf("key algorithm: expected %q, got %q", test.wantKey, got)
			}

			if got := signatureAlgorithm(certificate); got != test.wantSig {
				t.Errorf("signature algorithm: expected %q, got %q", test.wantSig, got)
			}
		})
	}
}

func TestSettingsNamesMatchTheCertificateAlgorithms(t *testing.T) {
	keys := []crypto.Signer{
		rsa2048Key(),
		ecdsaKey(t, elliptic.P224()),
		ecdsaKey(t, elliptic.P256()),
		ecdsaKey(t, elliptic.P384()),
		ecdsaKey(t, elliptic.P521()),
		ed25519Key(t),
		mldsaKey(t, mldsa.MLDSA44()),
		mldsaKey(t, mldsa.MLDSA65()),
		mldsaKey(t, mldsa.MLDSA87()),
	}

	var keyNames []string

	for _, key := range keys {
		keyNames = append(keyNames, keyAlgorithm(newCertificate(t, key, key, x509.UnknownSignatureAlgorithm)))
	}

	for _, name := range knownKeyAlgorithms() {
		if !slices.Contains(keyNames, name) {
			t.Errorf("key algorithm %q is accepted by the settings but never produced", name)
		}
	}

	var signatureNames []string

	for _, name := range signatureAlgorithmNames {
		signatureNames = append(signatureNames, name)
	}

	for _, name := range knownSignatureAlgorithms() {
		if !slices.Contains(signatureNames, name) {
			t.Errorf("signature algorithm %q is accepted by the settings but never produced", name)
		}
	}

	for _, name := range []string{keyAlgorithmDSA, "dsa-sha1", "dsa-sha256", "rsa-pkcs1-md2", "rsa-pkcs1-md5"} {
		if slices.Contains(knownKeyAlgorithms(), name) || slices.Contains(knownSignatureAlgorithms(), name) {
			t.Errorf("%q must never be accepted by the settings", name)
		}
	}
}

// TestUnknownAlgorithms rewrites the Ed25519 OID of a self-signed certificate
// with the X25519 one. The result is a certificate that parses, but whose key
// and signature algorithms are not known to the policy.
func TestUnknownAlgorithms(t *testing.T) {
	key := ed25519Key(t)
	original := newCertificate(t, key, key, x509.PureEd25519)

	ed25519OID := []byte{0x06, 0x03, 0x2b, 0x65, 0x70}
	x25519OID := []byte{0x06, 0x03, 0x2b, 0x65, 0x6e}

	certificate, err := x509.ParseCertificate(bytes.ReplaceAll(original.Raw, ed25519OID, x25519OID))
	if err != nil {
		t.Fatalf("cannot parse certificate: %v", err)
	}

	const expected = "unknown (OID 1.3.101.110)"

	if got := keyAlgorithm(certificate); got != expected {
		t.Errorf("unexpected key algorithm %q", got)
	}

	if got := signatureAlgorithm(certificate); got != expected {
		t.Errorf("unexpected signature algorithm %q", got)
	}

	settings := Settings{
		AllowedKeyAlgorithms:       []string{"ed25519"},
		AllowedSignatureAlgorithms: []string{"ed25519"},
	}

	violations := checkLeafCertificate(settings, certificate)
	wanted := []string{
		"key algorithm " + expected + " is not allowed, allowed key algorithms are: ed25519",
		"signature algorithm " + expected + " is not allowed, allowed signature algorithms are: ed25519",
	}

	if !slices.Equal(violations, wanted) {
		t.Errorf("expected violations %q, got %q", wanted, violations)
	}
}

func TestDSACertificate(t *testing.T) {
	block, _ := pem.Decode([]byte(dsaCertificate))
	if block == nil {
		t.Fatal("cannot decode the DSA certificate")
	}

	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("cannot parse the DSA certificate: %v", err)
	}

	if got := keyAlgorithm(certificate); got != keyAlgorithmDSA {
		t.Errorf("unexpected key algorithm %q", got)
	}

	if got := signatureAlgorithm(certificate); got != "dsa-sha256" {
		t.Errorf("unexpected signature algorithm %q", got)
	}
}

const (
	allowedRecommendedKeys       = "allowed key algorithms are: rsa (at least 3072 bits), ecdsa-p256, ecdsa-p384"
	allowedRecommendedSignatures = "allowed signature algorithms are: rsa-pkcs1-sha256, ecdsa-sha256, ecdsa-sha384"
)

func TestCheckLeafCertificate(t *testing.T) {
	recommended := Settings{
		AllowedKeyAlgorithms:       []string{"rsa", "ecdsa-p256", "ecdsa-p384"},
		MinimumRsaKeySize:          3072,
		AllowedSignatureAlgorithms: []string{"rsa-pkcs1-sha256", "ecdsa-sha256", "ecdsa-sha384"},
	}

	tests := []struct {
		name       string
		subject    crypto.Signer
		issuer     crypto.Signer
		signature  x509.SignatureAlgorithm
		settings   Settings
		violations []string
	}{
		{
			name:      "everything allowed",
			subject:   ecdsaKey(t, elliptic.P256()),
			issuer:    ecdsaKey(t, elliptic.P256()),
			signature: x509.ECDSAWithSHA256,
			settings:  recommended,
		},
		{
			name:       "key algorithm not allowed",
			subject:    ed25519Key(t),
			issuer:     ecdsaKey(t, elliptic.P256()),
			signature:  x509.ECDSAWithSHA256,
			settings:   recommended,
			violations: []string{"key algorithm ed25519 is not allowed, " + allowedRecommendedKeys},
		},
		{
			name:       "signature algorithm not allowed",
			subject:    ecdsaKey(t, elliptic.P256()),
			issuer:     ecdsaKey(t, elliptic.P256()),
			signature:  x509.ECDSAWithSHA512,
			settings:   recommended,
			violations: []string{"signature algorithm ecdsa-sha512 is not allowed, " + allowedRecommendedSignatures},
		},
		{
			name:      "key and signature algorithms not allowed are reported together",
			subject:   ecdsaKey(t, elliptic.P521()),
			issuer:    ecdsaKey(t, elliptic.P521()),
			signature: x509.ECDSAWithSHA512,
			settings:  recommended,
			violations: []string{
				"key algorithm ecdsa-p521 is not allowed, " + allowedRecommendedKeys,
				"signature algorithm ecdsa-sha512 is not allowed, " + allowedRecommendedSignatures,
			},
		},
		{
			name:       "RSA key smaller than the minimum",
			subject:    rsa2048Key(),
			issuer:     rsa2048Key(),
			signature:  x509.SHA256WithRSA,
			settings:   recommended,
			violations: []string{"RSA key size is 2048 bits, the minimum is 3072 bits"},
		},
		{
			name:      "RSA key with exactly the minimum size",
			subject:   rsa3072Key(),
			issuer:    rsa3072Key(),
			signature: x509.SHA256WithRSA,
			settings:  recommended,
		},
		{
			name:      "small RSA key and not allowed signature are reported together",
			subject:   rsa2048Key(),
			issuer:    rsa2048Key(),
			signature: x509.SHA1WithRSA,
			settings:  recommended,
			violations: []string{
				"RSA key size is 2048 bits, the minimum is 3072 bits",
				"signature algorithm rsa-pkcs1-sha1 is not allowed, " + allowedRecommendedSignatures,
			},
		},
		{
			name:      "RSA key not allowed is not reported as too small",
			subject:   rsa2048Key(),
			issuer:    rsa2048Key(),
			signature: x509.SHA256WithRSA,
			settings: Settings{
				AllowedKeyAlgorithms:       []string{"ecdsa-p384"},
				AllowedSignatureAlgorithms: []string{"rsa-pkcs1-sha256"},
			},
			violations: []string{"key algorithm rsa is not allowed, allowed key algorithms are: ecdsa-p384"},
		},
		{
			name:      "signature not checked when the setting is missing",
			subject:   ecdsaKey(t, elliptic.P256()),
			issuer:    rsa2048Key(),
			signature: x509.SHA1WithRSA,
			settings: Settings{
				AllowedKeyAlgorithms: []string{"ecdsa-p256"},
			},
		},
		{
			name:      "key still checked when the signature is not",
			subject:   ecdsaKey(t, elliptic.P256()),
			issuer:    ecdsaKey(t, elliptic.P256()),
			signature: x509.ECDSAWithSHA256,
			settings: Settings{
				AllowedKeyAlgorithms: []string{"ecdsa-p384"},
			},
			violations: []string{"key algorithm ecdsa-p256 is not allowed, allowed key algorithms are: ecdsa-p384"},
		},
		{
			name:      "key signed by a different type of issuer",
			subject:   rsa3072Key(),
			issuer:    ecdsaKey(t, elliptic.P384()),
			signature: x509.ECDSAWithSHA384,
			settings:  recommended,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			certificate := newCertificate(t, test.subject, test.issuer, test.signature)

			violations := checkLeafCertificate(test.settings, certificate)
			if !slices.Equal(violations, test.violations) {
				t.Errorf("expected violations %q, got %q", test.violations, violations)
			}
		})
	}
}

func TestCheckLeafCertificateRejectsUnknownAndDSA(t *testing.T) {
	block, _ := pem.Decode([]byte(dsaCertificate))

	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("cannot parse the DSA certificate: %v", err)
	}

	settings := Settings{
		AllowedKeyAlgorithms:       []string{"rsa", "ecdsa-p384"},
		MinimumRsaKeySize:          4096,
		AllowedSignatureAlgorithms: []string{"rsa-pss-sha384", "ecdsa-sha384"},
	}

	violations := strings.Join(checkLeafCertificate(settings, certificate), "; ")
	expected := "key algorithm dsa is not allowed, allowed key algorithms are: rsa (at least 4096 bits), ecdsa-p384; " +
		"signature algorithm dsa-sha256 is not allowed, allowed signature algorithms are: rsa-pss-sha384, ecdsa-sha384"

	if violations != expected {
		t.Errorf("expected %q, got %q", expected, violations)
	}

	settings.AllowedSignatureAlgorithms = nil

	violations = strings.Join(checkLeafCertificate(settings, certificate), "; ")
	expected = "key algorithm dsa is not allowed, allowed key algorithms are: rsa (at least 4096 bits), ecdsa-p384"

	if violations != expected {
		t.Errorf("without the signature check, expected %q, got %q", expected, violations)
	}
}

func TestValidateRejectsDisallowedAlgorithms(t *testing.T) {
	strict := `{
		"allowedKeyAlgorithms": ["ecdsa-p384"],
		"allowedSignatureAlgorithms": ["ecdsa-sha384"]
	}`

	response := runValidate(t, tlsSecret(newCertificatePEM(t, "leaf")), strict)
	if response.Accepted {
		t.Fatal("expected the request to be rejected")
	}

	expected := "tls.crt: key algorithm ecdsa-p256 is not allowed, allowed key algorithms are: ecdsa-p384; " +
		"tls.crt: signature algorithm ecdsa-sha256 is not allowed, allowed signature algorithms are: ecdsa-sha384"
	if response.Message == nil || *response.Message != expected {
		t.Errorf("expected message %q, got %q", expected, deref(response.Message))
	}
}

// deref returns the value of the given string pointer, or "<nil>" if the pointer is nil.
// It is used to simplify the comparison of response messages in tests.
func deref(message *string) string {
	if message == nil {
		return "<nil>"
	}

	return *message
}
