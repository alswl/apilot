package integrations

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type byokFixtureTransport func(*http.Request) (*http.Response, error)

func (f byokFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWorkbenchBYOKPiHTTPFixture(t *testing.T) {
	if os.Getenv("APILOT_TEST_PI") != "1" {
		t.Skip("set APILOT_TEST_PI=1 to verify the pinned host Pi with a local TLS fixture")
	}
	seen := make(chan []byte, 1)
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-key" || r.URL.Path != "/chat/completions" {
			w.WriteHeader(401)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		seen <- data
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"fixture","object":"chat.completion.chunk","created":1,"model":"deepseek-flash","choices":[{"index":0,"delta":{"role":"assistant","content":"M3_PI_CONNECTION_OK"},"finish_reason":null}]}

data: {"id":"fixture","object":"chat.completion.chunk","created":1,"model":"deepseek-flash","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]

`)
	}))
	defer fixture.Close()
	target, err := url.Parse(fixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := byokFixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.deepseek.com" {
			t.Error("unexpected destination before fixture substitution")
		}
		r = r.Clone(r.Context())
		r.URL.Host = target.Host
		return fixture.Client().Transport.RoundTrip(r)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	approved := WorkbenchBYOKRequest{Messages: []WorkbenchBYOKMessage{
		{Role: "system", Content: "Return exactly the requested marker. Do not use tools."},
		{Role: "user", Content: "Return M3_PI_CONNECTION_OK."},
	}}
	configured, err := ParseWorkbenchBYOKTarget("deepseek", "https://api.deepseek.com", "deepseek-flash", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := RunWorkbenchPi(ctx, transport, configured, "synthetic-key", approved)
	if err != nil || got != "M3_PI_CONNECTION_OK" {
		t.Fatalf("pinned Pi fixture: marker matched=%t err=%v", got == "M3_PI_CONNECTION_OK", err)
	}
	select {
	case data := <-seen:
		for _, forbidden := range []string{"synthetic-key", "tools", "context", "system_prompt", "api_key"} {
			// The fixed system instruction is allowed to use the word tools.
			if strings.Contains(string(data), `"`+forbidden+`"`) {
				t.Errorf("unexpected fixture field %q", forbidden)
			}
		}
	default:
		t.Fatal("Pi did not pass through the host HTTP boundary")
	}
	t.Log("pinned Pi returned the fixed marker through a real local TLS fixture")
}
