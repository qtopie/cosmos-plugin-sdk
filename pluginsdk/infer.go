package pluginsdk

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// AgentToolDescriptor describes an agent tool exposed by a plugin for LLM / MCP inspection.
type AgentToolDescriptor struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema string `json:"input_schema"`
}

// AgentTool bundles tool metadata with a type-safe direct execution closure.
type AgentTool struct {
	Name        string
	Description string
	InputSchema string
	Handler     func(ctx context.Context, inputJSON []byte) ([]byte, error)
}

// AgentPlugin is an optional interface implemented by plugins that expose Agent tools.
type AgentPlugin interface {
	Plugin
	AgentTools() []AgentTool
}

// InferTool uses Go generics and reflect.TypeFor to inspect the Req struct,
// automatically derive a standard JSON Schema, and generate a direct-call execution handler.
func InferTool[Req any, Resp any](
	name, description string,
	fn func(context.Context, Req) (Resp, error),
) AgentTool {
	reqType := reflect.TypeFor[Req]()
	schemaStr := generateJSONSchema(reqType)

	return AgentTool{
		Name:        name,
		Description: description,
		InputSchema: schemaStr,
		Handler: func(ctx context.Context, inputJSON []byte) ([]byte, error) {
			var req Req
			trimmed := strings.TrimSpace(string(inputJSON))
			if len(trimmed) > 0 && trimmed != "{}" {
				if err := json.Unmarshal(inputJSON, &req); err != nil {
					return nil, fmt.Errorf("failed to unmarshal arguments for tool %q: %w", name, err)
				}
			}
			resp, err := fn(ctx, req)
			if err != nil {
				return nil, err
			}
			return json.Marshal(resp)
		},
	}
}

// InferToolNoInput is for parameter-less agent tools.
func InferToolNoInput[Resp any](
	name, description string,
	fn func(context.Context) (Resp, error),
) AgentTool {
	return AgentTool{
		Name:        name,
		Description: description,
		InputSchema: `{"type":"object","properties":{}}`,
		Handler: func(ctx context.Context, _ []byte) ([]byte, error) {
			resp, err := fn(ctx)
			if err != nil {
				return nil, err
			}
			return json.Marshal(resp)
		},
	}
}

// DispatchAgentMethod routes a method invocation to an AgentPlugin's registered tools.
func DispatchAgentMethod(plugin any, ctx context.Context, methodName string, argsJSON string) (string, error) {
	ap, ok := plugin.(AgentPlugin)
	if !ok {
		return "", fmt.Errorf("plugin does not implement AgentPlugin")
	}

	for _, tool := range ap.AgentTools() {
		if tool.Name == methodName {
			resBytes, err := tool.Handler(ctx, []byte(argsJSON))
			if err != nil {
				return "", err
			}
			return string(resBytes), nil
		}
	}

	return "", fmt.Errorf("method %q not found", methodName)
}

// EnhanceUIManifest automatically populates AgentTools and Methods into UIManifest.
func EnhanceUIManifest(plugin any, manifest *UIManifest) *UIManifest {
	if manifest == nil {
		return nil
	}

	ap, ok := plugin.(AgentPlugin)
	if !ok {
		return manifest
	}

	existingMethods := make(map[string]bool)
	for _, m := range manifest.Methods {
		existingMethods[m] = true
	}

	for _, t := range ap.AgentTools() {
		manifest.AgentTools = append(manifest.AgentTools, AgentToolDescriptor{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
		})
		if !existingMethods[t.Name] {
			manifest.Methods = append(manifest.Methods, t.Name)
			existingMethods[t.Name] = true
		}
	}

	return manifest
}

// generateJSONSchema derives standard JSON Schema from reflect.Type
func generateJSONSchema(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct {
		return fmt.Sprintf(`{"type":%q}`, jsonTypeString(t.Kind()))
	}

	properties := make(map[string]map[string]interface{})
	var required []string

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		jsonTag := field.Tag.Get("json")
		if jsonTag == "-" {
			continue
		}

		fieldName := field.Name
		isOmitempty := false
		if jsonTag != "" {
			parts := strings.Split(jsonTag, ",")
			if parts[0] != "" {
				fieldName = parts[0]
			}
			for _, p := range parts[1:] {
				if p == "omitempty" {
					isOmitempty = true
				}
			}
		}

		// Field description: priority: desc > description > jsonschema
		desc := field.Tag.Get("desc")
		if desc == "" {
			desc = field.Tag.Get("description")
		}
		if desc == "" {
			if jsTag := field.Tag.Get("jsonschema"); jsTag != "" {
				for _, part := range strings.Split(jsTag, ",") {
					if strings.HasPrefix(part, "description=") {
						desc = strings.TrimPrefix(part, "description=")
					}
				}
			}
		}
		if desc == "" {
			if agentTag := field.Tag.Get("agent"); agentTag != "" {
				for _, part := range strings.Split(agentTag, ",") {
					if strings.HasPrefix(part, "desc=") {
						desc = strings.TrimPrefix(part, "desc=")
					}
				}
			}
		}

		fieldDef := map[string]interface{}{
			"type": jsonTypeString(field.Type.Kind()),
		}
		if desc != "" {
			fieldDef["description"] = desc
		}

		// Default value
		defVal := field.Tag.Get("default")
		if defVal == "" {
			if agentTag := field.Tag.Get("agent"); agentTag != "" {
				for _, part := range strings.Split(agentTag, ",") {
					if strings.HasPrefix(part, "default=") {
						defVal = strings.TrimPrefix(part, "default=")
					}
				}
			}
		}
		if defVal != "" {
			switch field.Type.Kind() {
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				if v, err := strconv.ParseInt(defVal, 10, 64); err == nil {
					fieldDef["default"] = v
				}
			case reflect.Bool:
				if v, err := strconv.ParseBool(defVal); err == nil {
					fieldDef["default"] = v
				}
			default:
				fieldDef["default"] = defVal
			}
		}

		properties[fieldName] = fieldDef
		if !isOmitempty && field.Type.Kind() != reflect.Pointer && defVal == "" {
			required = append(required, fieldName)
		}
	}

	schemaMap := map[string]interface{}{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		schemaMap["required"] = required
	}

	schemaBytes, _ := json.Marshal(schemaMap)
	return string(schemaBytes)
}

func jsonTypeString(k reflect.Kind) string {
	switch k {
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.String:
		return "string"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Struct, reflect.Map:
		return "object"
	default:
		return "string"
	}
}
