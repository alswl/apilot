package services

import "testing"

func TestConnectorSyncDiagnosticCode(t *testing.T) {
	for _, tt := range []struct {
		name  string
		value string
		valid bool
	}{
		{name: "not found", value: "404", valid: true},
		{name: "gone", value: "410", valid: true},
		{name: "fixture identifier", value: "fixture_source_unavailable", valid: true},
		{name: "free text", value: "404 from private endpoint"},
		{name: "URL", value: "https://example.invalid/private"},
		{name: "newline", value: "404\n"},
		{name: "absent"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := connectorDiagnosticCode.MatchString(tt.value); got != tt.valid {
				t.Errorf("diagnostic %q accepted = %t, want %t", tt.value, got, tt.valid)
			}
		})
	}
}
