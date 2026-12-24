package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	kubewardenProtocol "github.com/kubewarden/policy-sdk-go/protocol"
)

const validSettings = `{
	"allowedKeyAlgorithms": ["ecdsa-p256"],
	"allowedSignatureAlgorithms": ["ecdsa-sha256"]
}`

func newCertificatePEM(t *testing.T, commonName string) []byte {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("cannot generate key: %v", err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("cannot create certificate: %v", err)
	}

	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func runValidate(t *testing.T, secret any, settings string) kubewardenProtocol.ValidationResponse {
	t.Helper()

	object, err := json.Marshal(secret)
	if err != nil {
		t.Fatalf("cannot marshal secret: %v", err)
	}

	input := `{"request": {"object": ` + string(object) + `}, "settings": ` + settings + `}`

	responseJSON, err := validate([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var response kubewardenProtocol.ValidationResponse

	err = json.Unmarshal(responseJSON, &response)
	if err != nil {
		t.Fatalf("cannot unmarshal response: %v", err)
	}

	return response
}

func tlsSecret(certificates []byte) Secret {
	return Secret{
		Type: typeTLS,
		Data: map[string][]byte{
			"tls.crt": certificates,
			"tls.key": []byte("not parsed by the policy"),
		},
	}
}

func TestValidateAccept(t *testing.T) {
	leaf := newCertificatePEM(t, "leaf")
	intermediate := newCertificatePEM(t, "intermediate")
	invalidIntermediate := append(append([]byte{}, leaf...),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not a certificate")})...)

	tests := []struct {
		name   string
		secret Secret
	}{
		{
			name:   "non TLS secret",
			secret: Secret{Type: "Opaque", Data: map[string][]byte{"tls.crt": []byte("garbage")}},
		},
		{
			name:   "secret without type",
			secret: Secret{Data: map[string][]byte{"tls.crt": []byte("garbage")}},
		},
		{
			name:   "single certificate",
			secret: tlsSecret(leaf),
		},
		{
			name:   "leaf followed by an intermediate",
			secret: tlsSecret(append(append([]byte{}, leaf...), intermediate...)),
		},
		{
			name:   "leaf followed by an invalid intermediate is ignored",
			secret: tlsSecret(invalidIntermediate),
		},
		{
			name: "invalid ca.crt is ignored",
			secret: Secret{
				Type: typeTLS,
				Data: map[string][]byte{"tls.crt": leaf, "ca.crt": []byte("garbage")},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := runValidate(t, test.secret, validSettings)
			if !response.Accepted {
				t.Errorf("expected the request to be accepted, got: %v", response.Message)
			}
		})
	}
}

func TestValidateReject(t *testing.T) {
	leaf := newCertificatePEM(t, "leaf")
	privateKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("secret key bytes")})
	invalidLeaf := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not a certificate")})

	tests := []struct {
		name            string
		secret          Secret
		messageContains string
	}{
		{
			name:            "missing tls.crt",
			secret:          Secret{Type: typeTLS, Data: map[string][]byte{}},
			messageContains: "tls.crt: missing or empty",
		},
		{
			name:            "empty tls.crt",
			secret:          tlsSecret(nil),
			messageContains: "tls.crt: missing or empty",
		},
		{
			name:            "no PEM data",
			secret:          tlsSecret([]byte("this is not PEM")),
			messageContains: "tls.crt: cannot find a PEM block",
		},
		{
			name:            "private key instead of certificate",
			secret:          tlsSecret(append(append([]byte{}, privateKey...), leaf...)),
			messageContains: `the first PEM block has type "PRIVATE KEY"`,
		},
		{
			name:            "invalid leaf certificate",
			secret:          tlsSecret(append(append([]byte{}, invalidLeaf...), leaf...)),
			messageContains: "tls.crt: cannot parse the leaf certificate",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := runValidate(t, test.secret, validSettings)
			if response.Accepted {
				t.Fatal("expected the request to be rejected")
			}

			if response.Code == nil || *response.Code != http.StatusForbidden {
				t.Errorf("expected code %d, got %v", http.StatusForbidden, response.Code)
			}

			if response.Message == nil || !strings.Contains(*response.Message, test.messageContains) {
				t.Errorf("expected message containing %q, got %v", test.messageContains, response.Message)
			}

			if response.Message != nil && strings.Contains(*response.Message, "secret key bytes") {
				t.Errorf("the message must not contain Secret data: %s", *response.Message)
			}
		})
	}
}

func TestValidateRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name            string
		input           string
		code            uint16
		messageContains string
	}{
		{
			name:            "invalid request",
			input:           `not json`,
			code:            http.StatusBadRequest,
			messageContains: "Error deserializing validation request",
		},
		{
			name:            "invalid settings",
			input:           `{"request": {"object": {"type": "Opaque"}}, "settings": {}}`,
			code:            http.StatusInternalServerError,
			messageContains: "Invalid settings",
		},
		{
			name:            "invalid secret",
			input:           `{"request": {"object": {"type": 1}}, "settings": ` + validSettings + `}`,
			code:            http.StatusBadRequest,
			messageContains: "Error deserializing the Secret",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			responseJSON, err := validate([]byte(test.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			var response kubewardenProtocol.ValidationResponse

			err = json.Unmarshal(responseJSON, &response)
			if err != nil {
				t.Fatalf("cannot unmarshal response: %v", err)
			}

			if response.Accepted {
				t.Fatal("expected the request to be rejected")
			}

			if response.Code == nil || *response.Code != test.code {
				t.Errorf("expected code %d, got %v", test.code, response.Code)
			}

			if response.Message == nil || !strings.Contains(*response.Message, test.messageContains) {
				t.Errorf("expected message containing %q, got %v", test.messageContains, response.Message)
			}
		})
	}
}

func TestValidateAcceptsRequestWithoutObject(t *testing.T) {
	responseJSON, err := validate([]byte(`{"request": {}, "settings": ` + validSettings + `}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var response kubewardenProtocol.ValidationResponse

	err = json.Unmarshal(responseJSON, &response)
	if err != nil {
		t.Fatalf("cannot unmarshal response: %v", err)
	}

	if !response.Accepted {
		t.Errorf("expected the request to be accepted, got: %v", response.Message)
	}
}
