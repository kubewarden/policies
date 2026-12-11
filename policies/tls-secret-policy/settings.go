package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	kubewarden "github.com/kubewarden/policy-sdk-go"
)

const (
	keyAlgorithmRSA = "rsa"

	// These names are used both as key and as signature algorithms.
	algorithmEd25519 = "ed25519"
	algorithmMLDSA44 = "ml-dsa-44"
	algorithmMLDSA65 = "ml-dsa-65"
	algorithmMLDSA87 = "ml-dsa-87"
)

// Settings defines the settings of the policy.
type Settings struct {
	AllowedKeyAlgorithms []string `json:"allowedKeyAlgorithms"`
	MinimumRsaKeySize    int      `json:"minimumRsaKeySize"`
	// AllowedSignatureAlgorithms is optional: when it is missing (nil), the
	// signature algorithm of the certificate is not checked.
	AllowedSignatureAlgorithms []string `json:"allowedSignatureAlgorithms,omitempty"`
}

// checksSignature reports whether the signature algorithm of the certificate
// must be checked.
func (s *Settings) checksSignature() bool {
	return s.AllowedSignatureAlgorithms != nil
}

// knownKeyAlgorithms lists the public key algorithms that can be allowed.
// DSA is deliberately not part of the list, so it can never be allowed.
func knownKeyAlgorithms() []string {
	return []string{
		keyAlgorithmRSA,
		"ecdsa-p224",
		"ecdsa-p256",
		"ecdsa-p384",
		"ecdsa-p521",
		algorithmEd25519,
		algorithmMLDSA44,
		algorithmMLDSA65,
		algorithmMLDSA87,
	}
}

// knownSignatureAlgorithms lists the certificate signature algorithms that
// can be allowed. MD2, MD5 and DSA are deliberately not part of the list, so
// they can never be allowed.
func knownSignatureAlgorithms() []string {
	return []string{
		"rsa-pkcs1-sha1",
		"rsa-pkcs1-sha256",
		"rsa-pkcs1-sha384",
		"rsa-pkcs1-sha512",
		"rsa-pss-sha256",
		"rsa-pss-sha384",
		"rsa-pss-sha512",
		"ecdsa-sha1",
		"ecdsa-sha256",
		"ecdsa-sha384",
		"ecdsa-sha512",
		algorithmEd25519,
		algorithmMLDSA44,
		algorithmMLDSA65,
		algorithmMLDSA87,
	}
}

// parseSettings decodes the settings and rejects unknown fields, so that a
// misspelled setting is reported instead of being silently ignored.
func parseSettings(raw []byte) (Settings, error) {
	var settings Settings

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(&settings)
	if err != nil {
		return Settings{}, fmt.Errorf("cannot unmarshal settings: %w", err)
	}

	return settings, nil
}

// Validate checks that the settings are consistent.
func (s *Settings) Validate() error {
	err := validateAlgorithmList("allowedKeyAlgorithms", s.AllowedKeyAlgorithms, knownKeyAlgorithms())
	if err != nil {
		return err
	}

	if s.checksSignature() {
		if len(s.AllowedSignatureAlgorithms) == 0 {
			return errors.New("allowedSignatureAlgorithms must contain at least one algorithm, " +
				"remove the setting to disable the check of the signature algorithm")
		}

		err = validateAlgorithmList(
			"allowedSignatureAlgorithms", s.AllowedSignatureAlgorithms, knownSignatureAlgorithms())
		if err != nil {
			return err
		}
	}

	if s.MinimumRsaKeySize < 0 {
		return fmt.Errorf("minimumRsaKeySize must not be negative, got %d", s.MinimumRsaKeySize)
	}

	if slices.Contains(s.AllowedKeyAlgorithms, keyAlgorithmRSA) && s.MinimumRsaKeySize == 0 {
		return fmt.Errorf("minimumRsaKeySize must be greater than 0 when %q is an allowed key algorithm",
			keyAlgorithmRSA)
	}

	return nil
}

func validateAlgorithmList(setting string, values, known []string) error {
	if len(values) == 0 {
		return fmt.Errorf("%s must contain at least one algorithm", setting)
	}

	for _, value := range values {
		if !slices.Contains(known, value) {
			return fmt.Errorf("%s contains the unknown algorithm %q, known algorithms are: %s",
				setting, value, strings.Join(known, ", "))
		}
	}

	return nil
}

func validateSettings(input []byte) ([]byte, error) {
	settings, err := parseSettings(input)
	if err != nil {
		return kubewarden.RejectSettings(kubewarden.Message(err.Error()))
	}

	err = settings.Validate()
	if err != nil {
		return kubewarden.RejectSettings(kubewarden.Message(err.Error()))
	}

	return kubewarden.AcceptSettings()
}
