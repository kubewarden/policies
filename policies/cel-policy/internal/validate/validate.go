//nolint:lll,govet // This file contains long lines and splitting them would not make the code more readable.Also, we shadow the err variable in some places, but it's not a problem.
package validate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"github.com/kubewarden/policies/policies/cel-policy/internal/cel"
	"github.com/kubewarden/policies/policies/cel-policy/internal/settings"
	kubewarden "github.com/kubewarden/policy-sdk-go"
	"github.com/kubewarden/policy-sdk-go/protocol"
)

const (
	httpBadRequestStatusCode     = 400
	httpForbiddenStatusCode      = 403
	httpEntityTooLargeStatusCode = 413
	httpUnauthorizedStatusCode   = 401
)

type ValidationRequest struct {
	Request  json.RawMessage   `json:"request"`
	Settings settings.Settings `json:"settings"`
}

func Validate(payload []byte) ([]byte, error) {
	validationRequest := ValidationRequest{}

	if err := json.Unmarshal(payload, &validationRequest); err != nil {
		return kubewarden.RejectRequest(
			kubewarden.Message(fmt.Sprintf("Error deserializing validation request: %v", err)),
			kubewarden.Code(httpBadRequestStatusCode))
	}

	request := protocol.KubernetesAdmissionRequest{}
	if err := json.Unmarshal(validationRequest.Request, &request); err != nil {
		return kubewarden.RejectRequest(
			kubewarden.Message(fmt.Sprintf("Error deserializing request: %v", err)),
			kubewarden.Code(httpBadRequestStatusCode))
	}

	compiler, err := cel.NewCompiler()
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL compiler: %w", err)
	}

	// `object` is null on DELETE requests (and on CONNECT requests without
	// a body). In that case expose it as CEL `null`, like Kubernetes
	// ValidatingAdmissionPolicy does, instead of failing the evaluation.
	var object map[string]any
	if !isNullOrAbsent(request.Object) {
		err = json.Unmarshal(request.Object, &object)
		if err != nil {
			return nil, fmt.Errorf("cannot unmarshal request object %w", err)
		}
	}

	// `oldObject` keeps its historical behavior: an empty map when absent.
	oldObject := map[string]any{}
	if !isNullOrAbsent(request.OldObject) {
		err = json.Unmarshal(request.OldObject, &oldObject)
		if err != nil {
			return nil, fmt.Errorf("cannot unmarshal request oldObject %w", err)
		}
	}

	requestMap := map[string]any{}
	if err = json.Unmarshal(validationRequest.Request, &requestMap); err != nil {
		return nil, fmt.Errorf("cannot unmarshal request %w", err)
	}

	vars := map[string]any{
		"object":    nullIfAbsent(object),
		"oldObject": oldObject,
		"request":   requestMap,
		"namespaceObject": func() ref.Val {
			// lazy load namespaceObject
			if namespaceName := requestNamespace(request); namespaceName != "" {
				return getNamespaceObject(namespaceName)
			}

			return types.NullValue
		},
	}

	paramsList, err := getEvaluationParams(validationRequest, requestMap)
	if err != nil {
		return handleFailureInParamsRetrieval(validationRequest, err.Error())
	}

	if err = evalVariables(compiler, vars, validationRequest.Settings.Variables); err != nil {
		return nil, fmt.Errorf("failed to evaluate variables: %w", err)
	}

	if len(paramsList) > 0 {
		response, err := evalValidationsAgainstParamsList(
			compiler,
			vars,
			paramsList,
			validationRequest.Settings.Validations)
		if err != nil {
			return nil, err
		}
		return json.Marshal(response)
	}

	response, err := evalValidations(compiler, vars, validationRequest.Settings.Validations)
	if err != nil {
		return nil, err
	}
	return json.Marshal(response)
}

// isNullOrAbsent returns true when the raw JSON value is missing or is the
// JSON `null` literal.
func isNullOrAbsent(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// nullIfAbsent maps a nil object to the CEL null value, so expressions such
// as `object == null` work as they do in Kubernetes ValidatingAdmissionPolicy.
func nullIfAbsent(object map[string]any) any {
	if object == nil {
		return types.NullValue
	}
	return object
}

// requestNamespace returns the namespace used to populate `namespaceObject`.
// Like Kubernetes ValidatingAdmissionPolicy, it comes from the admission
// request rather than from the object, so it is also available when `object`
// is null (DELETE) or has no metadata (e.g. CONNECT on pods/exec).
// Requests about a Namespace carry the Namespace's own name in the namespace
// field, so they are treated as cluster scoped, as Kubernetes does.
func requestNamespace(request protocol.KubernetesAdmissionRequest) string {
	if request.Kind.Group == "" && request.Kind.Version == "v1" && request.Kind.Kind == "Namespace" {
		return ""
	}
	return request.Namespace
}

func evalVariables(compiler *cel.Compiler, vars map[string]any, variables []settings.Variable) error {
	for _, variable := range variables {
		ast, err := compiler.CompileCELExpression(variable.Expression)
		if err != nil {
			return err
		}

		if err = compiler.AddVariable(variable.Name, ast.OutputType()); err != nil {
			return err
		}
		// lazy load variables
		vars[fmt.Sprintf("variables.%s", variable.Name)] = func() ref.Val {
			val, err := compiler.EvalCELExpression(vars, ast)
			if err != nil {
				return types.WrapErr(err)
			}

			return val
		}
	}

	return nil
}

func evalValidations(
	compiler *cel.Compiler,
	vars map[string]any,
	validations []settings.Validation,
) (*protocol.ValidationResponse, error) {
	for _, validation := range validations {
		response, err := evaluateValidation(compiler, vars, validation)
		if err != nil {
			return nil, err
		}

		if !response.Accepted {
			return response, nil
		}
	}
	return buildAcceptResponse(), nil
}

// evaluateValidation evaluates a single validation expression.
// If the expression evaluates to false, it returns a rejection message and code.
// If the expression evaluates to true, it returns empty message and code 0.
func evaluateValidation(
	compiler *cel.Compiler,
	vars map[string]any,
	validation settings.Validation,
) (*protocol.ValidationResponse, error) {
	ast, err := compiler.CompileCELExpression(validation.Expression)
	if err != nil {
		return nil, fmt.Errorf("failed to compile expression: %w", err)
	}

	val, err := compiler.EvalCELExpression(vars, ast)
	if err != nil {
		return nil, fmt.Errorf("failed to evaluate expression: %w", err)
	}

	if val == types.False {
		reason := reasonToStatusCode(validation.Reason)

		if validation.MessageExpression != "" {
			message, err := evalMessageExpression(compiler, vars, validation.MessageExpression)
			if err != nil {
				return nil, fmt.Errorf("failed to evaluate message expression: %w", err)
			}
			return buildRejectResponse(kubewarden.Message(message), reason), nil
		}
		if validation.Message != "" {
			return buildRejectResponse(kubewarden.Message(validation.Message), reason), nil
		}

		return buildRejectResponse(
			kubewarden.Message(fmt.Sprintf("failed expression: %s", strings.TrimSpace(validation.Expression))),
			reason,
		), nil
	}

	return buildAcceptResponse(), nil
}

func evalMessageExpression(compiler *cel.Compiler, vars map[string]any, messageExpression string) (string, error) {
	ast, err := compiler.CompileCELExpression(messageExpression)
	if err != nil {
		return "", err
	}

	val, err := compiler.EvalCELExpression(vars, ast)
	if err != nil {
		return "", err
	}

	message, ok := val.Value().(string)
	if !ok {
		return "", errors.New("message expression must evaluate to string")
	}

	return message, nil
}

func reasonToStatusCode(reason string) kubewarden.Code {
	var statusCode kubewarden.Code
	switch reason {
	case settings.StatusReasonInvalid:
		statusCode = kubewarden.Code(httpBadRequestStatusCode)
	case settings.StatusReasonForbidden:
		statusCode = httpForbiddenStatusCode
	case settings.StatusReasonRequestEntityTooLarge:
		statusCode = httpEntityTooLargeStatusCode
	case settings.StatusReasonUnauthorized:
		statusCode = httpUnauthorizedStatusCode
	default:
		// This should never happen since we validate the settings when loading the policy
		log.Fatalf("unknown reason: %v", reason)
	}

	return statusCode
}

func buildAcceptResponse() *protocol.ValidationResponse {
	return &protocol.ValidationResponse{
		Accepted: true,
	}
}

func buildRejectResponse(message kubewarden.Message, code kubewarden.Code) *protocol.ValidationResponse {
	messageStr := string(message)
	codeUint16 := uint16(code)
	return &protocol.ValidationResponse{
		Accepted: false,
		Message:  &messageStr,
		Code:     &codeUint16,
	}
}
