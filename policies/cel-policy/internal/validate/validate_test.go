package validate

import (
	"encoding/json"
	"net/http"
	"testing"

	corev1 "github.com/kubewarden/k8s-objects/api/core/v1"
	metav1 "github.com/kubewarden/k8s-objects/apimachinery/pkg/apis/meta/v1"
	"github.com/kubewarden/policies/policies/cel-policy/internal/settings"
	"github.com/kubewarden/policy-sdk-go/pkg/capabilities/kubernetes"
	"github.com/kubewarden/policy-sdk-go/pkg/capabilities/mocks"
	kubewardenProtocol "github.com/kubewarden/policy-sdk-go/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name                       string
		settings                   settings.Settings
		object                     any
		expectedValidationResponse kubewardenProtocol.ValidationResponse
	}{
		{
			name: "test validation with message",
			settings: settings.Settings{
				Validations: []settings.Validation{
					{
						Expression: "object.metadata.name != 'pod-name'",
						Message:    "not true",
					},
				},
			},
			object: &corev1.Pod{
				Metadata: &metav1.ObjectMeta{
					Name:      "pod-name",
					Namespace: "default",
				},
			},
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: false,
				Message:  new("not true"),
				Code:     new(uint16(http.StatusBadRequest)),
			},
		},
		{
			name: "test validation with message expression",
			settings: settings.Settings{
				Validations: []settings.Validation{
					{
						Expression:        "object.metadata.name != 'namespace-name'",
						MessageExpression: "object.metadata.name + ' is not allowed'",
					},
				},
			},
			object: &corev1.Namespace{
				Metadata: &metav1.ObjectMeta{
					Name: "namespace-name",
				},
			},
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: false,
				Message:  new("namespace-name is not allowed"),
				Code:     new(uint16(http.StatusBadRequest)),
			},
		},
		{
			name: "test validation without message",
			settings: settings.Settings{
				Validations: []settings.Validation{
					{
						Expression: "object.metadata.name != 'pod-name'",
					},
				},
			},
			object: &corev1.Pod{
				Metadata: &metav1.ObjectMeta{
					Name:      "pod-name",
					Namespace: "default",
				},
			},
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: false,
				Message:  new("failed expression: object.metadata.name != 'pod-name'"),
				Code:     new(uint16(http.StatusBadRequest)),
			},
		},
		{
			name: "test validation user defined reason message",
			settings: settings.Settings{
				Validations: []settings.Validation{
					{
						Expression: "object.metadata.name != 'pod-name'",
						Reason:     settings.StatusReasonUnauthorized,
						Message:    "failed",
					},
				},
			},
			object: &corev1.Pod{
				Metadata: &metav1.ObjectMeta{
					Name:      "pod-name",
					Namespace: "default",
				},
			},
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: false,
				Message:  new("failed"),
				Code:     new(uint16(http.StatusUnauthorized)),
			},
		},
		{
			name: "test validation user defined reason message",
			settings: settings.Settings{
				Validations: []settings.Validation{
					{
						Expression: "object.metadata.name != 'pod-name'",
						Message:    "failed",
						Reason:     settings.StatusReasonUnauthorized,
					},
				},
			},
			object: &corev1.Pod{
				Metadata: &metav1.ObjectMeta{
					Name:      "pod-name",
					Namespace: "default",
				},
			},
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: false,
				Message:  new("failed"),
				Code:     new(uint16(http.StatusUnauthorized)),
			},
		},
		{
			name: "test validation with variables",
			settings: settings.Settings{
				Variables: []settings.Variable{
					{
						Name:       "forbiddenName",
						Expression: "'pod-name'",
					},
					{
						Name:       "podMeta",
						Expression: "request.object.metadata",
					},
					{
						Name:       "podName",
						Expression: "variables.podMeta.name",
					},
				},
				Validations: []settings.Validation{
					{
						Expression:        "variables.podName != variables.forbiddenName",
						MessageExpression: "variables.forbiddenName + ' is forbidden'",
					},
				},
			},
			object: &corev1.Pod{
				Metadata: &metav1.ObjectMeta{
					Name:      "pod-name",
					Namespace: "default",
				},
			},
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: false,
				Message:  new("pod-name is forbidden"),
				Code:     new(uint16(http.StatusBadRequest)),
			},
		},
		{
			name: "namespaceObject lazy loading",
			settings: settings.Settings{
				Validations: []settings.Validation{
					{
						Expression: "namespaceObject.metadata.labels.foo == 'bar'",
					},
				},
			},
			object: &corev1.Pod{
				Metadata: &metav1.ObjectMeta{
					Name:      "pod-name",
					Namespace: "default",
				},
			},
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: true,
			},
		},
	}

	// Override the host capabilities client with a mock client
	request, err := json.Marshal(&kubernetes.GetResourceRequest{
		APIVersion: "v1",
		Kind:       "Namespace",
		Name:       "default",
	})
	require.NoError(t, err)

	response, err := json.Marshal(&corev1.Namespace{
		Metadata: &metav1.ObjectMeta{
			Name: "default",
			Labels: map[string]string{
				"foo": "bar",
			},
		},
	})
	require.NoError(t, err)

	mockWapcClient := &mocks.MockWapcClient{}
	mockWapcClient.On("HostCall", "kubewarden", "kubernetes", "get_resource", request).Return(response, nil)

	host.Client = mockWapcClient

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			settings, err := json.Marshal(test.settings)
			require.NoError(t, err)

			object, err := json.Marshal(test.object)
			require.NoError(t, err)

			validationRequest := kubewardenProtocol.ValidationRequest{
				Request: kubewardenProtocol.KubernetesAdmissionRequest{
					Namespace: "default",
					Object:    object,
				},
				Settings: settings,
			}
			payload, err := json.Marshal(validationRequest)
			require.NoError(t, err)

			response, err = Validate(payload)
			require.NoError(t, err)

			validationResponse := kubewardenProtocol.ValidationResponse{}
			err = json.Unmarshal(response, &validationResponse)
			require.NoError(t, err)

			assert.Equal(t, test.expectedValidationResponse, validationResponse)
		})
	}
}

func TestValidateDeleteRequest(t *testing.T) {
	oldObject, err := json.Marshal(&corev1.Pod{
		Metadata: &metav1.ObjectMeta{
			Name:      "pod-name",
			Namespace: "default",
		},
	})
	require.NoError(t, err)

	tests := []struct {
		name                       string
		expression                 string
		username                   string
		rawObject                  json.RawMessage
		expectedValidationResponse kubewardenProtocol.ValidationResponse
	}{
		{
			name:       "allowed user, object absent",
			expression: "request.userInfo.username != 'mallory'",
			username:   "alice",
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: true,
			},
		},
		{
			name:       "allowed user, object is JSON null",
			expression: "request.userInfo.username != 'mallory'",
			username:   "alice",
			rawObject:  json.RawMessage("null"),
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: true,
			},
		},
		{
			name:       "denied user, object absent",
			expression: "request.userInfo.username != 'mallory'",
			username:   "mallory",
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: false,
				Message:  new("denied"),
				Code:     new(uint16(http.StatusBadRequest)),
			},
		},
		{
			name:       "object is null and oldObject is available",
			expression: "object == null && oldObject.metadata.name == 'pod-name'",
			username:   "alice",
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: true,
			},
		},
		{
			name:       "namespaceObject falls back to oldObject namespace",
			expression: "namespaceObject.metadata.labels.foo == 'bar'",
			username:   "alice",
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: true,
			},
		},
	}

	request, err := json.Marshal(&kubernetes.GetResourceRequest{
		APIVersion: "v1",
		Kind:       "Namespace",
		Name:       "default",
	})
	require.NoError(t, err)

	namespace, err := json.Marshal(&corev1.Namespace{
		Metadata: &metav1.ObjectMeta{
			Name:   "default",
			Labels: map[string]string{"foo": "bar"},
		},
	})
	require.NoError(t, err)

	mockWapcClient := &mocks.MockWapcClient{}
	mockWapcClient.On("HostCall", "kubewarden", "kubernetes", "get_resource", request).Return(namespace, nil)
	host.Client = mockWapcClient

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			settings, err := json.Marshal(settings.Settings{
				Validations: []settings.Validation{
					{Expression: test.expression, Message: "denied"},
				},
			})
			require.NoError(t, err)

			validationRequest := kubewardenProtocol.ValidationRequest{
				Request: kubewardenProtocol.KubernetesAdmissionRequest{
					Operation: "DELETE",
					Namespace: "default",
					UserInfo:  kubewardenProtocol.UserInfo{Username: test.username},
					Object:    test.rawObject,
					OldObject: oldObject,
				},
				Settings: settings,
			}
			payload, err := json.Marshal(validationRequest)
			require.NoError(t, err)

			if test.rawObject == nil {
				// The policy server omits `object` on DELETE requests,
				// while json.Marshal would serialize it as `null`.
				payload = removeRequestObject(t, payload)
			}

			response, err := Validate(payload)
			require.NoError(t, err)

			validationResponse := kubewardenProtocol.ValidationResponse{}
			require.NoError(t, json.Unmarshal(response, &validationResponse))
			assert.Equal(t, test.expectedValidationResponse, validationResponse)
		})
	}
}

func removeRequestObject(t *testing.T, payload []byte) []byte {
	t.Helper()

	raw := map[string]map[string]json.RawMessage{}
	require.NoError(t, json.Unmarshal(payload, &raw))
	delete(raw["request"], "object")

	result, err := json.Marshal(raw)
	require.NoError(t, err)
	return result
}
