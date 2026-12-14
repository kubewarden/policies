package main

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	kubewarden "github.com/kubewarden/policy-sdk-go"
	kubewardenProtocol "github.com/kubewarden/policy-sdk-go/protocol"
)

const (
	typeTLS        = "kubernetes.io/tls"
	tlsCertDataKey = "tls.crt"
	pemCertificate = "CERTIFICATE"
)

// Secret is the subset of the Kubernetes Secret used by the policy. The
// private key and the CA bundle are intentionally not decoded.
type Secret struct {
	Type string            `json:"type"`
	Data map[string][]byte `json:"data"`
}

func validate(input []byte) ([]byte, error) {
	validationRequest := kubewardenProtocol.ValidationRequest{}

	err := json.Unmarshal(input, &validationRequest)
	if err != nil {
		return kubewarden.RejectRequest(
			kubewarden.Message(fmt.Sprintf("Error deserializing validation request: %v", err)),
			kubewarden.Code(http.StatusBadRequest))
	}

	settings, err := parseSettings(validationRequest.Settings)
	if err == nil {
		err = settings.Validate()
	}

	if err != nil {
		return kubewarden.RejectRequest(
			kubewarden.Message(fmt.Sprintf("Invalid settings: %v", err)),
			kubewarden.Code(http.StatusInternalServerError))
	}

	return validateAdmissionRequest(settings, validationRequest.Request)
}

func validateAdmissionRequest(
	settings Settings,
	request kubewardenProtocol.KubernetesAdmissionRequest,
) ([]byte, error) {
	if len(request.Object) == 0 {
		return kubewarden.AcceptRequest()
	}

	var secret Secret

	err := json.Unmarshal(request.Object, &secret)
	if err != nil {
		return kubewarden.RejectRequest(
			kubewarden.Message(fmt.Sprintf("Error deserializing the Secret: %v", err)),
			kubewarden.Code(http.StatusBadRequest))
	}

	if secret.Type != typeTLS {
		return kubewarden.AcceptRequest()
	}

	violations := checkTLSSecret(settings, secret)
	if len(violations) > 0 {
		return kubewarden.RejectRequest(
			kubewarden.Message(strings.Join(violations, "; ")),
			kubewarden.Code(http.StatusForbidden))
	}

	return kubewarden.AcceptRequest()
}

// checkTLSSecret returns the list of problems found in the leaf certificate
// of the Secret. Only the leaf certificate, the first one of `tls.crt`, is
// inspected: the other certificates of the chain are chosen by the issuer and
// are not under the control of the owner of the Secret.
func checkTLSSecret(settings Settings, secret Secret) []string {
	leaf, err := parseLeafCertificate(secret.Data[tlsCertDataKey])
	if err != nil {
		return []string{tlsCertDataKey + ": " + err.Error()}
	}

	violations := checkLeafCertificate(settings, leaf)
	for index, violation := range violations {
		violations[index] = tlsCertDataKey + ": " + violation
	}

	return violations
}

func parseLeafCertificate(data []byte) (*x509.Certificate, error) {
	if len(data) == 0 {
		return nil, errors.New("missing or empty, a leaf certificate is required")
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("cannot find a PEM block in the leaf certificate")
	}

	if block.Type != pemCertificate {
		return nil, fmt.Errorf("the first PEM block has type %q, expected %q", block.Type, pemCertificate)
	}

	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("cannot parse the leaf certificate: %w", err)
	}

	return certificate, nil
}

// checkLeafCertificate returns the violations of the settings found in the
// leaf certificate: its key algorithm, and its signature algorithm when the
// setting is present, are checked against the allowlists. All the violations
// are returned, not only the first one.
func checkLeafCertificate(settings Settings, leaf *x509.Certificate) []string {
	var violations []string

	key := keyAlgorithm(leaf)

	switch {
	case !slices.Contains(settings.AllowedKeyAlgorithms, key):
		violations = append(violations, fmt.Sprintf("key algorithm %s is not allowed, allowed key algorithms are: %s",
			key, allowedKeyAlgorithmsDescription(settings)))
	case key == keyAlgorithmRSA:
		publicKey, ok := leaf.PublicKey.(*rsa.PublicKey)
		if ok && publicKey.N.BitLen() < settings.MinimumRsaKeySize {
			violations = append(violations, fmt.Sprintf("RSA key size is %d bits, the minimum is %d bits",
				publicKey.N.BitLen(), settings.MinimumRsaKeySize))
		}
	}

	if !settings.checksSignature() {
		return violations
	}

	signature := signatureAlgorithm(leaf)
	if !slices.Contains(settings.AllowedSignatureAlgorithms, signature) {
		violations = append(violations, fmt.Sprintf(
			"signature algorithm %s is not allowed, allowed signature algorithms are: %s",
			signature, strings.Join(settings.AllowedSignatureAlgorithms, ", ")))
	}

	return violations
}

// allowedKeyAlgorithmsDescription lists the allowed key algorithms, in the
// order of the settings. RSA is shown with its minimum size.
func allowedKeyAlgorithmsDescription(settings Settings) string {
	descriptions := make([]string, 0, len(settings.AllowedKeyAlgorithms))

	for _, algorithm := range settings.AllowedKeyAlgorithms {
		if algorithm == keyAlgorithmRSA {
			algorithm = fmt.Sprintf("%s (at least %d bits)", keyAlgorithmRSA, settings.MinimumRsaKeySize)
		}

		descriptions = append(descriptions, algorithm)
	}

	return strings.Join(descriptions, ", ")
}
