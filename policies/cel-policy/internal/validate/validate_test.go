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

func TestValidateRequestsWithoutObject(t *testing.T) {
	podJSON := func(namespace string) json.RawMessage {
		pod, err := json.Marshal(&corev1.Pod{
			Metadata: &metav1.ObjectMeta{
				Name:      "pod-name",
				Namespace: namespace,
			},
		})
		require.NoError(t, err)
		return pod
	}
	podKind := kubewardenProtocol.GroupVersionKind{Version: "v1", Kind: "Pod"}
	namespaceKind := kubewardenProtocol.GroupVersionKind{Version: "v1", Kind: "Namespace"}

	accepted := kubewardenProtocol.ValidationResponse{Accepted: true}

	tests := []struct {
		name       string
		operation  string
		kind       kubewardenProtocol.GroupVersionKind
		namespace  string
		username   string
		expression string
		// The policy server omits fields without values from admission requests.
		omitObject    bool
		omitOldObject bool
		object        json.RawMessage
		oldObject     json.RawMessage
		// namespaceLookup is the Namespace expected to be fetched from the
		// cluster to populate `namespaceObject`, if any.
		namespaceLookup            string
		expectedValidationResponse kubewardenProtocol.ValidationResponse
	}{
		{
			name:                       "DELETE, object absent, allowed user",
			operation:                  "DELETE",
			kind:                       podKind,
			namespace:                  "team-a",
			username:                   "alice",
			expression:                 "request.userInfo.username != 'mallory'",
			omitObject:                 true,
			oldObject:                  podJSON("team-a"),
			expectedValidationResponse: accepted,
		},
		{
			name:                       "DELETE, object is JSON null, allowed user",
			operation:                  "DELETE",
			kind:                       podKind,
			namespace:                  "team-a",
			username:                   "alice",
			expression:                 "request.userInfo.username != 'mallory'",
			oldObject:                  podJSON("team-a"),
			expectedValidationResponse: accepted,
		},
		{
			name:       "DELETE, object absent, denied user",
			operation:  "DELETE",
			kind:       podKind,
			namespace:  "team-a",
			username:   "mallory",
			expression: "request.userInfo.username != 'mallory'",
			omitObject: true,
			oldObject:  podJSON("team-a"),
			expectedValidationResponse: kubewardenProtocol.ValidationResponse{
				Accepted: false,
				Message:  new("denied"),
				Code:     new(uint16(http.StatusBadRequest)),
			},
		},
		{
			name:                       "DELETE, object absent, object is null and oldObject is available",
			operation:                  "DELETE",
			kind:                       podKind,
			namespace:                  "team-a",
			expression:                 "object == null && oldObject.metadata.name == 'pod-name'",
			omitObject:                 true,
			oldObject:                  podJSON("team-a"),
			expectedValidationResponse: accepted,
		},
		{
			name:                       "DELETE, object is JSON null, object is null and oldObject is available",
			operation:                  "DELETE",
			kind:                       podKind,
			namespace:                  "team-a",
			expression:                 "object == null && oldObject.metadata.name == 'pod-name'",
			oldObject:                  podJSON("team-a"),
			expectedValidationResponse: accepted,
		},
		{
			name:                       "DELETE, namespaceObject is taken from the request namespace",
			operation:                  "DELETE",
			kind:                       podKind,
			namespace:                  "team-a",
			expression:                 "namespaceObject.metadata.name == 'team-a'",
			omitObject:                 true,
			oldObject:                  podJSON("team-a"),
			namespaceLookup:            "team-a",
			expectedValidationResponse: accepted,
		},
		{
			name:       "CONNECT pods/exec, namespaceObject is taken from the request namespace",
			operation:  "CONNECT",
			kind:       kubewardenProtocol.GroupVersionKind{Version: "v1", Kind: "PodExecOptions"},
			namespace:  "team-a",
			expression: "object.command[0] == 'sh' && namespaceObject.metadata.name == 'team-a'",
			object: json.RawMessage(
				`{"kind":"PodExecOptions","apiVersion":"v1","command":["sh"],"stdin":true}`,
			),
			namespaceLookup:            "team-a",
			expectedValidationResponse: accepted,
		},
		{
			name:      "DELETE of a Namespace, namespaceObject is null",
			operation: "DELETE",
			kind:      namespaceKind,
			// Kubernetes sets the namespace field to the Namespace's own name
			namespace:  "team-a",
			expression: "object == null && namespaceObject == null",
			omitObject: true,
			oldObject: json.RawMessage(
				`{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"team-a"}}`,
			),
			expectedValidationResponse: accepted,
		},
		{
			name:                       "CREATE, oldObject absent is null",
			operation:                  "CREATE",
			kind:                       podKind,
			namespace:                  "team-a",
			expression:                 "object.metadata.name == 'pod-name' && oldObject == null",
			omitOldObject:              true,
			object:                     podJSON("team-a"),
			expectedValidationResponse: accepted,
		},
		{
			name:                       "CREATE, oldObject JSON null is CEL null",
			operation:                  "CREATE",
			kind:                       podKind,
			namespace:                  "team-a",
			expression:                 "object.metadata.name == 'pod-name' && oldObject == null",
			oldObject:                  json.RawMessage("null"),
			object:                     podJSON("team-a"),
			expectedValidationResponse: accepted,
		},
		{
			name:                       "CREATE, empty oldObject remains an empty map",
			operation:                  "CREATE",
			kind:                       podKind,
			namespace:                  "team-a",
			expression:                 "oldObject != null && oldObject.size() == 0",
			oldObject:                  json.RawMessage("{}"),
			object:                     podJSON("team-a"),
			expectedValidationResponse: accepted,
		},
		{
			name:                       "UPDATE, oldObject is available",
			operation:                  "UPDATE",
			kind:                       podKind,
			namespace:                  "team-a",
			expression:                 "oldObject.metadata.name == 'pod-name'",
			oldObject:                  podJSON("team-a"),
			object:                     podJSON("team-a"),
			expectedValidationResponse: accepted,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previousClient := host.Client
			namespaceObjectData = nil
			t.Cleanup(func() {
				host.Client = previousClient
				namespaceObjectData = nil
			})

			mockWapcClient := &mocks.MockWapcClient{}
			if test.namespaceLookup != "" {
				request, err := json.Marshal(&kubernetes.GetResourceRequest{
					APIVersion: "v1",
					Kind:       "Namespace",
					Name:       test.namespaceLookup,
				})
				require.NoError(t, err)
				namespace, err := json.Marshal(&corev1.Namespace{
					Metadata: &metav1.ObjectMeta{Name: test.namespaceLookup},
				})
				require.NoError(t, err)
				mockWapcClient.On("HostCall", "kubewarden", "kubernetes", "get_resource", request).
					Return(namespace, nil).
					Once()
			}
			host.Client = mockWapcClient

			settings, err := json.Marshal(settings.Settings{
				Validations: []settings.Validation{
					{Expression: test.expression, Message: "denied"},
				},
			})
			require.NoError(t, err)

			validationRequest := kubewardenProtocol.ValidationRequest{
				Request: kubewardenProtocol.KubernetesAdmissionRequest{
					Operation: test.operation,
					Kind:      test.kind,
					Namespace: test.namespace,
					UserInfo:  kubewardenProtocol.UserInfo{Username: test.username},
					Object:    test.object,
					OldObject: test.oldObject,
				},
				Settings: settings,
			}
			payload, err := json.Marshal(validationRequest)
			require.NoError(t, err)

			if test.omitObject {
				payload = removeRequestField(t, payload, "object")
			}
			if test.omitOldObject {
				payload = removeRequestField(t, payload, "oldObject")
			}

			response, err := Validate(payload)
			require.NoError(t, err)

			validationResponse := kubewardenProtocol.ValidationResponse{}
			require.NoError(t, json.Unmarshal(response, &validationResponse))
			assert.Equal(t, test.expectedValidationResponse, validationResponse)
			mockWapcClient.AssertExpectations(t)
		})
	}
}

func removeRequestField(t *testing.T, payload []byte, field string) []byte {
	t.Helper()

	raw := map[string]map[string]json.RawMessage{}
	require.NoError(t, json.Unmarshal(payload, &raw))
	_, found := raw["request"][field]
	require.True(t, found)
	delete(raw["request"], field)

	result, err := json.Marshal(raw)
	require.NoError(t, err)
	return result
}
