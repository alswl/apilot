package common

import (
	"encoding/json"
	"testing"

	"github.com/alswl/apilot/connectors/protocol"
)

func TestConnectorScopeConfigEditable(t *testing.T) {
	tests := []struct {
		name, schema string
		types        []string
		fields       map[string]protocol.ConfigField
		want         bool
	}{
		{name: "empty", schema: `{"type":"object","properties":{}}`},
		{name: "type only", schema: `{"type":"object"}`, types: []string{protocol.ScopeProject}, want: true},
		{name: "ordinary fields", schema: `{"type":"object","properties":{"flag":{"type":"boolean"},"mode":{"type":"string","enum":["a","b"]}}}`, want: true},
		{name: "legacy JSON", schema: `{"type":"object","allOf":[{"properties":{"filters":{"type":"array"}}}]}`, want: true},
		{name: "legacy options", schema: `{"type":"object"}`, fields: map[string]protocol.ConfigField{"target": {DynamicOptions: true}}, want: true},
		{name: "metadata only", schema: `{"type":"object"}`, fields: map[string]protocol.ConfigField{"note": {Title: "Note"}}},
		{name: "credential and read-only fields", schema: `{"type":"object","properties":{"write_only":{"writeOnly":true},"password":{"format":"password"},"read_only":{"readOnly":true},"secret":{}}}`,
			fields: map[string]protocol.ConfigField{"secret": {Control: "secret"}, "read_only": {DynamicOptions: true}}},
		{name: "credential alongside ordinary field", schema: `{"type":"object","properties":{"key":{"type":"string"},"mode":{"type":"number"}}}`,
			fields: map[string]protocol.ConfigField{"key": {Control: "password"}}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			config := protocol.ConfigSchema{Schema: json.RawMessage(tc.schema), Types: tc.types, Fields: tc.fields}
			if got := ConnectorScopeConfigEditable(config); got != tc.want {
				t.Fatalf("editable = %v, want %v", got, tc.want)
			}
		})
	}
}
