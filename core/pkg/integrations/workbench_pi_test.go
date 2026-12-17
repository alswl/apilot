package integrations

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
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
	events := make(chan bool, 2)
	approved.Sending = func(active bool) { events <- active }
	var got string
	if app := os.Getenv("APILOT_TEST_PI_APP"); app != "" {
		pi, bundled, resolveErr := workbenchPiRuntime(app)
		if resolveErr != nil || !bundled || pi == WorkbenchPiPath {
			t.Fatal("the fixture needs a bundled Pi")
		}
		got, err = runWorkbenchPi(ctx, transport, configured, "synthetic-key", approved, app, workbenchPiHostSupported())
	} else {
		got, err = RunWorkbenchPi(ctx, transport, configured, "synthetic-key", approved)
	}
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
	if len(events) != 2 || !<-events || <-events {
		t.Fatal("expected the sending indicator to bracket the upstream transaction")
	}
	t.Log("pinned Pi returned the fixed marker through real local TLS and bracketed outbound sending")
}

func TestWorkbenchBYOKPiBundleFailsClosed(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "apilot")
	app := filepath.Join(root, "Apilot.app", "Contents", "MacOS", "Apilot")
	if err := os.MkdirAll(filepath.Dir(app), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bare, app} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if runtime, bundled, err := workbenchPiRuntime(bare); err != nil || bundled || runtime != WorkbenchPiPath {
		t.Fatal("bare development host should resolve the fixed fallback")
	}
	if _, bundled, err := workbenchPiRuntime(app); err == nil || !bundled {
		t.Fatal("App with missing runtime must fail without fallback")
	}
	pi := filepath.Join(root, "Apilot.app", "Contents", "Resources", "pi-runtime", "pi")
	if err := os.MkdirAll(filepath.Dir(pi), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(bare, pi); err != nil {
		t.Fatal(err)
	}
	if _, bundled, err := workbenchPiRuntime(app); err == nil || !bundled {
		t.Fatal("App must reject a runtime symlink outside its resources")
	}
}

func TestWorkbenchBYOKPiMacOSGate(t *testing.T) {
	for _, tc := range []struct {
		version   string
		supported bool
	}{
		{"12.0", false}, {"12.7.6", false}, {"13.0", true}, {"27.2.1", true},
		{"", false}, {"13.invalid", false}, {"+13.0", false}, {"13.", false},
	} {
		t.Run(tc.version, func(t *testing.T) {
			if got := workbenchPiMacOSSupported(tc.version); got != tc.supported {
				t.Fatalf("macOS %q supported = %t, want %t", tc.version, got, tc.supported)
			}
		})
	}

	root := t.TempDir()
	app := filepath.Join(root, "Apilot.app", "Contents", "MacOS", "Apilot")
	pi := filepath.Join(root, "Apilot.app", "Contents", "Resources", "pi-runtime", "pi")
	for _, dir := range []string{filepath.Dir(app), filepath.Dir(pi)} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(app, nil, 0600); err != nil {
		t.Fatal(err)
	}
	// Mark the first attempt to execute Pi. Using a mismatched version prevents
	// the fixture from ever opening a loopback grant or using the transport.
	marker := filepath.Join(root, "probed")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s' \"$1\" > %s\nprintf 'invalid-test-version\\n'\n", strconv.Quote(marker))
	if err := os.WriteFile(pi, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	transport := byokFixtureTransport(func(*http.Request) (*http.Response, error) {
		t.Error("version fixture must not reach provider transport")
		return nil, BYOKEgressDenied
	})
	for _, version := range []string{"12.7.6", "13.0"} {
		t.Run(version+"/version_probe", func(t *testing.T) {
			_, err := runWorkbenchPi(t.Context(), transport, WorkbenchBYOKTarget{}, "synthetic-key",
				WorkbenchBYOKRequest{}, app, workbenchPiMacOSSupported(version))
			if err != BYOKRuntimeUnavailable {
				t.Fatalf("runtime error = %v", err)
			}
			probed, err := os.ReadFile(marker)
			if version == "12.7.6" {
				if !os.IsNotExist(err) {
					t.Fatalf("Pi started on simulated macOS 12, marker=%q err=%v", probed, err)
				}
			} else if err != nil || string(probed) != "--version" {
				t.Fatalf("Pi version probe on simulated macOS 13: marker=%q err=%v", probed, err)
			}
		})
	}
}
