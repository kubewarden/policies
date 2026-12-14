package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	kubewardenProtocol "github.com/kubewarden/policy-sdk-go/protocol"
	"gopkg.in/yaml.v3"
)

func runValidateSettings(t *testing.T, input string) kubewardenProtocol.SettingsValidationResponse {
	t.Helper()

	responseJSON, err := validateSettings([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var response kubewardenProtocol.SettingsValidationResponse

	err = json.Unmarshal(responseJSON, &response)
	if err != nil {
		t.Fatalf("cannot unmarshal response: %v", err)
	}

	return response
}

func TestValidateSettings(t *testing.T) {
	tests := []struct {
		name            string
		settings        string
		valid           bool
		messageContains string
	}{
		{
			name: "valid settings",
			settings: `{
				"allowedKeyAlgorithms": ["rsa", "ecdsa-p384", "ml-dsa-65"],
				"minimumRsaKeySize": 3072,
				"allowedSignatureAlgorithms": ["rsa-pss-sha384", "ecdsa-sha384", "ml-dsa-65"]
			}`,
			valid: true,
		},
		{
			name: "valid settings without RSA do not need a minimum RSA key size",
			settings: `{
				"allowedKeyAlgorithms": ["ecdsa-p384"],
				"allowedSignatureAlgorithms": ["ecdsa-sha384"]
			}`,
			valid: true,
		},
		{
			name:            "empty object",
			settings:        `{}`,
			messageContains: "allowedKeyAlgorithms must contain at least one algorithm",
		},
		{
			name:            "null settings",
			settings:        `null`,
			messageContains: "allowedKeyAlgorithms must contain at least one algorithm",
		},
		{
			name: "empty key algorithms",
			settings: `{
				"allowedKeyAlgorithms": [],
				"allowedSignatureAlgorithms": ["ecdsa-sha384"]
			}`,
			messageContains: "allowedKeyAlgorithms must contain at least one algorithm",
		},
		{
			name: "missing signature algorithms disable the signature check",
			settings: `{
				"allowedKeyAlgorithms": ["ecdsa-p384"]
			}`,
			valid: true,
		},
		{
			name: "null signature algorithms disable the signature check",
			settings: `{
				"allowedKeyAlgorithms": ["ecdsa-p384"],
				"allowedSignatureAlgorithms": null
			}`,
			valid: true,
		},
		{
			name: "empty signature algorithms",
			settings: `{
				"allowedKeyAlgorithms": ["ecdsa-p384"],
				"allowedSignatureAlgorithms": []
			}`,
			messageContains: "remove the setting to disable the check of the signature algorithm",
		},
		{
			name: "unknown key algorithm",
			settings: `{
				"allowedKeyAlgorithms": ["dsa"],
				"allowedSignatureAlgorithms": ["ecdsa-sha384"]
			}`,
			messageContains: `unknown algorithm "dsa"`,
		},
		{
			name: "unknown signature algorithm",
			settings: `{
				"allowedKeyAlgorithms": ["ecdsa-p384"],
				"allowedSignatureAlgorithms": ["rsa-pkcs1-md5"]
			}`,
			messageContains: `unknown algorithm "rsa-pkcs1-md5"`,
		},
		{
			name: "rsa without minimum key size",
			settings: `{
				"allowedKeyAlgorithms": ["rsa"],
				"allowedSignatureAlgorithms": ["rsa-pss-sha256"]
			}`,
			messageContains: "minimumRsaKeySize must be greater than 0",
		},
		{
			name: "negative minimum key size",
			settings: `{
				"allowedKeyAlgorithms": ["ecdsa-p384"],
				"minimumRsaKeySize": -1,
				"allowedSignatureAlgorithms": ["ecdsa-sha384"]
			}`,
			messageContains: "minimumRsaKeySize must not be negative",
		},
		{
			name: "snake case setting names are rejected",
			settings: `{
				"allowed_key_algorithms": ["ecdsa-p384"],
				"allowedSignatureAlgorithms": ["ecdsa-sha384"]
			}`,
			messageContains: "unknown field",
		},
		{
			name:            "wrong type",
			settings:        `{"allowedKeyAlgorithms": "rsa"}`,
			messageContains: "cannot unmarshal settings",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := runValidateSettings(t, test.settings)

			if response.Valid != test.valid {
				t.Fatalf("expected valid=%t, got valid=%t (message: %v)", test.valid, response.Valid, response.Message)
			}

			if test.valid {
				return
			}

			if response.Message == nil || !strings.Contains(*response.Message, test.messageContains) {
				t.Errorf("expected message containing %q, got %v", test.messageContains, response.Message)
			}
		})
	}
}

// The recommended settings shipped with the policy must always be valid.
func TestRecommendedSettingsAreValid(t *testing.T) {
	content, err := os.ReadFile("recommended-settings.yml")
	if err != nil {
		t.Fatalf("cannot read recommended settings: %v", err)
	}

	var settings map[string]any

	err = yaml.Unmarshal(content, &settings)
	if err != nil {
		t.Fatalf("cannot parse recommended settings: %v", err)
	}

	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		t.Fatalf("cannot convert recommended settings to JSON: %v", err)
	}

	response := runValidateSettings(t, string(settingsJSON))
	if !response.Valid {
		t.Errorf("recommended settings are not valid: %v", response.Message)
	}
}
