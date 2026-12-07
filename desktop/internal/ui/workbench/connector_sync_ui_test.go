package workbench

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/services"

	"github.com/egoist/mygo/ui"
)

func TestConnectorRunDetailDiagnostics(t *testing.T) {
	previous := englishUI.Load()
	t.Cleanup(func() { englishUI.Store(previous) })
	for _, locale := range []struct {
		name                string
		english             bool
		stage, category     string
		version, diagnostic string
		retry, relogin      string
	}{
		{"zh-Hans", false, "失败阶段 · 读取来源", "错误类别 · 来源暂不可用",
			"连接器版本", "诊断码", "立即同步", "重新登录原账号"},
		{"en", true, "Failed stage · Reading source", "Error category · Source temporarily unavailable",
			"Connector version", "Diagnostic code", "Sync now", "Sign in to the same account"},
	} {
		t.Run(locale.name, func(t *testing.T) {
			englishUI.Store(locale.english)
			for _, size := range [][2]int{{680, 580}, {1190, 730}} {
				m := connectorUIFixture()
				run := *m.connectorParents[0].Scopes[1].LastRun
				run.FailedStage, run.ErrorKind = "read", "temporary"
				run.ConnectorVersion, run.Diagnostic = "0.0.9", "fixture_source_unavailable"
				m.connectorRuns = &connectorRunPanel{detail: &run}
				view := ui.NewTester(m.connectorRunsDialog, size[0], size[1])
				for _, text := range []string{locale.stage, locale.category, locale.version + " · 0.0.9", locale.diagnostic + " · fixture_source_unavailable"} {
					if !view.HasText(text) {
						t.Fatalf("at %v missing %q in %v", size, text, view.Texts())
					}
				}
				if retry, ok := view.AccessByRole(ui.RoleButton, locale.retry); !ok || retry.Disabled || retry.Offscreen {
					t.Fatalf("at %v retry unavailable: %+v", size, retry)
				}

				run.ConnectorVersion, run.Diagnostic = "", ""
				view.Frame()
				if !view.HasText(locale.stage) || !view.HasText(locale.category) {
					t.Fatal("legacy run lost its failure details")
				}
				for _, text := range view.Texts() {
					if strings.HasPrefix(text, locale.version) || strings.HasPrefix(text, locale.diagnostic) {
						t.Fatalf("legacy run displayed an optional field: %q", text)
					}
				}

				run.Status, run.ErrorKind = "auth_required", "auth_required"
				view.Frame()
				click(t, view, locale.relogin)
				if m.connectorRuns != nil || m.connectorLogin == nil ||
					m.connectorLogin.parent != run.ConnectionID || m.connectorLogin.kind != run.ConnectorID {
					t.Fatal("reauthorization must return to the run's original connector account")
				}
			}
		})
	}
}

func TestConnectorRunDetailRetriesOriginalScope(t *testing.T) {
	data := t.TempDir()
	socket := config.HTTPSocketPath(data)
	if err := os.MkdirAll(filepath.Dir(socket), 0700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan string, 1)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.URL.Path
		http.Error(w, "synthetic retry failure", http.StatusServiceUnavailable)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { _ = server.Close() })

	m := connectorUIFixture()
	m.live = services.NewRemote(config.SocketPath(data))
	run := *m.connectorParents[0].Scopes[1].LastRun
	run.ErrorKind = "temporary"
	m.connectorRuns = &connectorRunPanel{detail: &run}
	view := ui.NewTester(m.connectorRunsDialog, 680, 580)
	click(t, view, tr("立即同步"))
	select {
	case got := <-requests:
		if want := "POST /v1/workbench/connections/" + run.ScopeID + "/sync"; got != want {
			t.Fatalf("retry requested %q, want %q", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no retry request")
	}
}
