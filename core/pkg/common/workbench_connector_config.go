package common

import (
	"encoding/json"
	"slices"

	"github.com/alswl/apilot/connectors/protocol"
)

const (
	WorkbenchConnectorOptionsConfigLimit = 4096
	// WorkbenchConnectorOptionsSearchLimit matches the HTTP search parameter's maxLength in Unicode code points.
	WorkbenchConnectorOptionsSearchLimit = 200
)

type connectorJSONSchema struct {
	ReadOnly   json.RawMessage                `json:"readOnly"`
	WriteOnly  bool                           `json:"writeOnly"`
	Format     string                         `json:"format"`
	Properties map[string]connectorJSONSchema `json:"properties"`
	Items      json.RawMessage                `json:"items"`
	AllOf      []connectorJSONSchema          `json:"allOf"`
	AnyOf      []connectorJSONSchema          `json:"anyOf"`
	OneOf      []connectorJSONSchema          `json:"oneOf"`
}

// ConnectorScopeConfigEditable reports whether the scope editor has a declared
// selector or an ordinary field, including fields edited through the JSON form.
func ConnectorScopeConfigEditable(config protocol.ConfigSchema) bool {
	if len(config.Types) > 0 {
		return true
	}
	var schema connectorJSONSchema
	if json.Unmarshal(config.Schema, &schema) != nil || string(schema.ReadOnly) == "true" || schema.containsCredential(nil) {
		return false
	}
	ordinary := func(key string) bool {
		field := config.Fields[key]
		return field.Control != "password" && field.Control != "secret" &&
			!schema.containsCredential(map[string]any{key: nil})
	}
	properties := make(map[string]bool)
	schema.scopePropertyReadOnly(properties)
	for key, readOnly := range properties {
		if !readOnly && ordinary(key) {
			return true
		}
	}
	for key, field := range config.Fields {
		if _, declared := properties[key]; !declared && field.DynamicOptions && ordinary(key) {
			return true
		}
	}
	return false
}

func (s connectorJSONSchema) scopePropertyReadOnly(properties map[string]bool) {
	for key, field := range s.Properties {
		properties[key] = properties[key] || string(s.ReadOnly) == "true" || string(field.ReadOnly) == "true"
	}
	for _, branches := range [][]connectorJSONSchema{s.AllOf, s.AnyOf, s.OneOf} {
		for _, branch := range branches {
			branch.scopePropertyReadOnly(properties)
		}
	}
}

// ConnectorConfigAllowsOrdinaryValues rejects fields declared as credentials.
func ConnectorConfigAllowsOrdinaryValues(config *protocol.ConfigSchema, data map[string]any) bool {
	if config == nil {
		return true
	}
	for key, field := range config.Fields {
		if _, present := data[key]; present && (field.Control == "password" || field.Control == "secret") {
			return false
		}
	}
	var schema connectorJSONSchema
	if json.Unmarshal(config.Schema, &schema) != nil {
		return true
	}
	return !schema.containsCredential(data)
}

func (s connectorJSONSchema) containsCredential(value any) bool {
	if s.WriteOnly || s.Format == "password" {
		return true
	}
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			if field, ok := s.Properties[key]; ok && field.containsCredential(item) {
				return true
			}
		}
	case []any:
		var item connectorJSONSchema
		if len(s.Items) > 0 && json.Unmarshal(s.Items, &item) == nil && slices.ContainsFunc(value, item.containsCredential) {
			return true
		}
	}
	for _, alternatives := range [][]connectorJSONSchema{s.AllOf, s.AnyOf, s.OneOf} {
		if slices.ContainsFunc(alternatives, func(branch connectorJSONSchema) bool { return branch.containsCredential(value) }) {
			return true
		}
	}
	return false
}
