package integrations

import "testing"

func TestWorkbenchBYOKAcceptsCompatibleProvider(t *testing.T) {
	for _, config := range []struct{ endpoint, model string }{
		{"https://inference.example/v1", "deepseek-flash"},
		{"https://api.deepseek.com", "vendor-chat-2"},
		{"https://inference.example/tenant/v1", "organization/vendor-chat-2"},
	} {
		if _, err := ParseWorkbenchBYOKTarget("", config.endpoint, config.model, ""); err != nil {
			t.Errorf("rejected a valid compatible configuration: %s / %s", config.endpoint, config.model)
		}
	}
}

func TestWorkbenchBYOKTargetNormalization(t *testing.T) {
	for _, tt := range []struct {
		origin string
		want   string
	}{
		{"HTTPS://Inference.Example.:443/team/v1/", "https://inference.example/team/v1"},
		{"https://inference.example", "https://inference.example"},
		{"https://api.openai.com", "https://api.openai.com/v1"},
		{"https://inference.example:8443/v1", "https://inference.example:8443/v1"},
		{"https://api.deepseek.com", "https://api.deepseek.com"},
		{"https://api.deepseek.com/v1/", "https://api.deepseek.com/v1"},
	} {
		target, err := ParseWorkbenchBYOKTarget("", tt.origin, "vendor/model:alias", "")
		if err != nil || target.Config().Endpoint != tt.want {
			t.Errorf("normalize %s: got %s / %v, want %s", tt.origin, target.Config().Endpoint, err, tt.want)
		}
	}
	for _, endpoint := range []string{
		"http://inference.example", "//inference.example", "https:inference.example",
		"https://name:secret@inference.example", "https://inference.example?", "https://inference.example/v1?q=x",
		"https://inference.example#", "https://inference.example#fragment", "https://inference.example:0",
		"https://inference.example:65536", "https://127.0.0.1", "https://[::1]", "https://169.254.169.254",
		"https://10.1.1.1", "https://inference.example/v1/../other", "https://inference.example/v1/%2e%2e",
		"https://inference.example/v1%2fother", "https://inference.example/v1/chat/completions",
	} {
		if _, err := ParseWorkbenchBYOKTarget("fixture", endpoint, "valid-model", ""); err == nil {
			t.Errorf("accepted unsafe or ambiguous target %q", endpoint)
		}
	}
	for _, model := range []string{"", " ", "a\n", "model with spaces"} {
		if _, err := ParseWorkbenchBYOKTarget("fixture", "https://inference.example", model, ""); err == nil {
			t.Errorf("accepted malformed model %q", model)
		}
	}
}
