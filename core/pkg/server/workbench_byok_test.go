package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
	"github.com/alswl/apilot/core/pkg/config"
	"github.com/alswl/apilot/core/pkg/dal"
	"github.com/alswl/apilot/core/pkg/integrations"
	"github.com/alswl/apilot/core/pkg/services"
)

type byokTestTransport func(*http.Request) (*http.Response, error)

func (f byokTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type byokTestLog struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (log *byokTestLog) Write(data []byte) (int, error) {
	log.mu.Lock()
	defer log.mu.Unlock()
	return log.data.Write(data)
}

func (log *byokTestLog) String() string {
	log.mu.Lock()
	defer log.mu.Unlock()
	return log.data.String()
}

func TestWorkbenchBYOKUnixAPI(t *testing.T) {
	if os.Getenv("APILOT_TEST_PI") != "1" {
		t.Skip("set APILOT_TEST_PI=1 to verify the pinned host Pi with a local TLS fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "apilot-byok-http-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(dir, "untrusted-parent-configuration"))
	t.Setenv("NODE_OPTIONS", "--require=/nonexistent/apilot-untrusted-fixture.js")
	const rejectedKey = "synthetic-invalid-token"
	const validKey = "synthetic-valid-token"
	const privateResponse = "PRIVATE_PROVIDER_ERROR"
	const invalidOutputKey = "synthetic-invalid-output-token"
	const privateTitle = "PRIVATE_VAULT_TITLE"
	const normalReply = "Connection ready."
	const probePrompt = "Briefly acknowledge this connection check."
	const emptyStreamKey = "synthetic-empty-stream"
	const errorFrameKey = "synthetic-error-frame"
	const missingDoneKey = "synthetic-missing-done"
	const lengthStopKey = "synthetic-length-stop"
	const customKey = "synthetic-custom-token"
	const customRejected = "synthetic-custom-invalid"
	const customRedirect = "synthetic-custom-redirect"
	const customHost = "inference.example"
	const customPath = "/tenant/openai/v1/chat/completions"
	const customModel = "organization/vendor-chat-2"
	markers := []string{rejectedKey, validKey, privateResponse, privateTitle, "blocking-token", "redirect-token",
		invalidOutputKey, customKey, customRejected, customRedirect, normalReply, emptyStreamKey, errorFrameKey, missingDoneKey, lengthStopKey}
	observed := make(chan string, 8)
	type providerRequest struct {
		Model               string                              `json:"model"`
		Messages            []integrations.WorkbenchBYOKMessage `json:"messages"`
		Stream              bool                                `json:"stream"`
		ReasoningEffort     string                              `json:"reasoning_effort"`
		MaxCompletionTokens int                                 `json:"max_completion_tokens"`
		MaxTokens           int                                 `json:"max_tokens"`
	}
	var providerFixture *httptest.Server
	providerFixture = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		custom := r.URL.Path == customPath
		if (!custom && r.URL.Path != "/chat/completions") || r.Method != http.MethodPost {
			t.Error("fixture received an unapproved path or method")
			w.WriteHeader(400)
			return
		}
		var body providerRequest
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&body) != nil || !body.Stream || len(body.Messages) != 2 ||
			body.Messages[0].Role != "system" || body.Messages[1].Role != "user" || strings.Contains(body.Messages[0].Content, "Current working directory:") {
			t.Error("fixture received a non-whitelisted inference payload")
			w.WriteHeader(400)
			return
		}
		auth := r.Header.Get("Authorization")
		if custom {
			if body.Model != customModel || body.MaxCompletionTokens != 256 || body.MaxTokens != 0 || body.ReasoningEffort != "" ||
				!strings.HasPrefix(auth, "Bearer synthetic-custom-") {
				t.Error("custom Provider received an incompatible model, parameter or credential")
				w.WriteHeader(400)
				return
			}
		} else if body.Model != "deepseek-flash" || body.MaxTokens != 256 || body.MaxCompletionTokens != 0 ||
			body.ReasoningEffort != "none" || strings.HasPrefix(auth, "Bearer synthetic-custom-") {
			t.Error("DeepSeek fixture received incompatible request settings")
			w.WriteHeader(400)
			return
		}
		prompt := body.Messages[1].Content
		observed <- prompt
		response, finish, done := normalReply, "stop", true
		switch auth {
		case "Bearer " + rejectedKey, "Bearer " + customRejected:
			w.WriteHeader(401)
			_, _ = io.WriteString(w, privateResponse+" "+rejectedKey)
			return
		case "Bearer " + customRedirect:
			http.Redirect(w, r, "https://redirect.example/collect", 307)
			return
		case "Bearer redirect-token":
			http.Redirect(w, r, providerFixture.URL+"/unapproved", 307)
			return
		case "Bearer blocking-token":
			<-r.Context().Done()
			return
		case "Bearer " + invalidOutputKey:
			response = privateResponse
		case "Bearer " + emptyStreamKey:
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			return
		case "Bearer " + errorFrameKey:
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(w, `data: {"choices":[{"index":0,"delta":{"content":%q}}]}`+"\n\n", normalReply)
			_, _ = fmt.Fprintf(w, `data: {"error":{"message":%q},"choices":[]}`+"\n\n", privateResponse)
			return
		case "Bearer " + missingDoneKey:
			done = false
		case "Bearer " + lengthStopKey:
			finish = "length"
		case "Bearer " + validKey, "Bearer " + customKey:
			if prompt == "Current state: open. Requested state: done." {
				response = "done"
			} else if prompt != probePrompt {
				t.Error("fixture received unapproved task data")
				w.WriteHeader(400)
				return
			}
		default:
			t.Error("fixture received incorrect Provider authentication")
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, `data: {"id":"fixture","object":"chat.completion.chunk","created":1,"model":%q,"choices":[{"index":0,"delta":{"role":"assistant","content":%q},"finish_reason":null}]}

data: {"id":"fixture","object":"chat.completion.chunk","created":1,"model":%q,"choices":[{"index":0,"delta":{},"finish_reason":%q}]}

`, body.Model, response, body.Model, finish)
		if done {
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}))
	defer providerFixture.Close()
	fixtureURL, err := url.Parse(providerFixture.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := byokTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" ||
			!(req.URL.Host == "api.deepseek.com" && req.URL.Path == "/chat/completions" ||
				req.URL.Host == customHost && req.URL.Path == customPath) {
			t.Error("request escaped the configured HTTPS origin or base path")
			return nil, errors.New("fixture rejected unexpected destination")
		}
		local := req.Clone(req.Context())
		local.URL.Host = fixtureURL.Host
		return providerFixture.Client().Transport.RoundTrip(local)
	})
	log := &byokTestLog{}
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(oldLogger)
	profile := filepath.Join(dir, "profile")
	service, err := services.NewWithWorkbenchBYOKDependencies(profile, func(path string) (services.Store, error) { return dal.Open(path) },
		services.BuiltinWorkbenchPluginRegistry(), services.ObsidianSyncOptions{}, services.WorkbenchGitHubDependencies{},
		services.WorkbenchBYOKDependencies{Credentials: integrations.NewWorkbenchCredentialFiles(filepath.Join(dir, "credentials")), Transport: transport, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if err = os.MkdirAll(filepath.Join(dir, "credentials"), 0700); err != nil {
		t.Fatal(err)
	}
	socket := config.HTTPSocketPath(profile)
	api, err := listenWorkbenchHTTP(service, socket, profile)
	if err != nil {
		t.Fatal(err)
	}
	defer api.close()
	client := agentControlSocketClient(t, socket)
	request := func(method, path string, body any, want int, dst any) []byte {
		t.Helper()
		var data []byte
		if body != nil {
			data, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req, e := http.NewRequestWithContext(ctx, method, "http://apilot"+path, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		res, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		answer, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != want {
			t.Fatalf("%s %s: status %d want %d read=%v", method, path, res.StatusCode, want, e)
		}
		for _, secrets := range markers {
			if bytes.Contains(answer, []byte(secrets)) {
				t.Fatal("BYOK API echoed restricted data")
			}
		}
		if dst != nil {
			if e = json.Unmarshal(answer, dst); e != nil {
				t.Fatal(e)
			}
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("BYOK response cache policy missing")
		}
		return answer
	}
	configure := func(key string) {
		var status common.WorkbenchBYOKStatus
		data := request(http.MethodPut, workbenchBYOKConfigPath, common.WorkbenchBYOKConfigInput{Endpoint: "https://api.deepseek.com", Model: "deepseek-flash", Credential: key}, 200, &status)
		if status.State != "configured" || status.Endpoint != "https://api.deepseek.com" || bytes.Contains(data, []byte("credential")) {
			t.Fatal("unexpected configuration projection")
		}
	}
	start := func(input common.WorkbenchBYOKRunInput) common.WorkbenchBYOKRun {
		var run common.WorkbenchBYOKRun
		request(http.MethodPost, workbenchBYOKRunsPath, input, 200, &run)
		if run.Status != "running" || run.ID == "" {
			t.Fatal("missing initial running status")
		}
		return run
	}
	finish := func(run common.WorkbenchBYOKRun, state, code string) common.WorkbenchBYOKRun {
		for {
			request(http.MethodGet, workbenchBYOKRunsPath+"/"+run.ID, nil, 200, &run)
			if run.Status != "running" && run.Status != "cancelling" {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if run.Status != state || run.Code != code {
			t.Fatalf("status=%s code=%s; expected %s/%s", run.Status, run.Code, state, code)
		}
		return run
	}
	waitOutbound := func(want string) {
		t.Helper()
		select {
		case prompt := <-observed:
			if prompt != want {
				t.Fatal("Provider prompt did not equal the approved fields")
			}
		case <-ctx.Done():
			t.Fatal("no Provider request observed")
		}
	}
	request(http.MethodPut, workbenchBYOKConfigPath, map[string]any{"endpoint": "https://account@api.deepseek.com", "model": "deepseek-flash", "credential": rejectedKey}, 400, nil)
	request(http.MethodPut, workbenchBYOKConfigPath, map[string]any{"endpoint": "https://api.deepseek.com", "model": "deepseek-flash", "credential": strings.Repeat(rejectedKey, 80)}, 422, nil)
	request(http.MethodPost, workbenchBYOKRunsPath, common.WorkbenchBYOKRunInput{Purpose: "connection_check"}, 403, nil)
	configure(rejectedKey)
	probe := common.WorkbenchBYOKRunInput{Purpose: "connection_check", AllowEgress: true}
	finish(start(probe), "failed", "credential_invalid")
	waitOutbound(probePrompt)
	var status common.WorkbenchBYOKStatus
	request(http.MethodGet, workbenchBYOKConfigPath, nil, 200, &status)
	if status.State != "credential_invalid" {
		t.Fatal("invalid credential was not exposed as a repairable status")
	}

	configure(validKey)
	eventReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://apilot"+workbenchPath+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	events, err := client.Do(eventReq)
	if err != nil {
		t.Fatal(err)
	}
	defer events.Body.Close()
	scan := bufio.NewScanner(events.Body)
	if !scan.Scan() || !strings.Contains(scan.Text(), `"type":"snapshot"`) {
		t.Fatal("missing initial status event")
	}
	run := start(probe)
	for scan.Scan() {
		if strings.Contains(scan.Text(), `"type":"changed"`) {
			break
		}
	}
	if scan.Err() != nil || !strings.Contains(scan.Text(), `"type":"changed"`) {
		t.Fatal("missing status change event")
	}
	finish(run, "succeeded", "connection_verified")
	waitOutbound(probePrompt)

	for _, key := range []string{emptyStreamKey, errorFrameKey, missingDoneKey, lengthStopKey} {
		configure(key)
		finish(start(probe), "failed", "invalid_response")
		waitOutbound(probePrompt)
	}
	t.Log("connection check accepted an arbitrary completed reply; rejected empty, error, incomplete and token-limited streams")
	configure("redirect-token")
	finish(start(probe), "failed", "provider_rejected")
	waitOutbound(probePrompt)
	configure("blocking-token")
	run = start(probe)
	waitOutbound(probePrompt)
	request(http.MethodDelete, workbenchBYOKRunsPath+"/"+run.ID, nil, 200, nil)
	finish(run, "cancelled", "cancelled")
	run = start(probe)
	waitOutbound(probePrompt)
	finish(run, "timed_out", "timed_out")

	configure(validKey)
	vault := filepath.Join(dir, "vault")
	if err := os.Mkdir(vault, 0700); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(vault, "tasks.md")
	original := "- [ ] " + privateTitle + " 🆔 byok-fixture\n"
	if err := os.WriteFile(note, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	bridge := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("BYOK attempted a direct source mutation")
			w.WriteHeader(405)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/vault/")
		if filepath.Base(name) != name {
			w.WriteHeader(404)
			return
		}
		body, err := os.ReadFile(filepath.Join(vault, name))
		if err != nil {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("X-Apilot-Conditional-Write", "vault-process-v1")
		w.Header().Set("ETag", `"fixture"`)
		_, _ = w.Write(body)
	}))
	defer bridge.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: bridge.Certificate().Raw})
	enabled := true
	conn, err := service.ConfigureWorkbench(common.WorkbenchConnection{Kind: common.WorkbenchObsidianTasks, Name: "BYOK fixture", Vault: vault},
		common.WorkbenchBridgeInput{Endpoint: bridge.URL, Token: "synthetic-bridge-token", Certificate: string(cert), WriteEnabled: &enabled})
	if err != nil {
		t.Fatal(err)
	}
	var object string
	for object == "" {
		page, err := service.WorkbenchTasks(common.WorkbenchQuery{Connection: conn})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) == 1 {
			object = page.Items[0].ID
			break
		}
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(10 * time.Millisecond)
	}
	delegation, err := service.CreateWorkbenchAgentDelegation([]string{object})
	if err != nil {
		t.Fatal(err)
	}
	taskState := common.WorkbenchBYOKRunInput{Purpose: "task_state", AllowEgress: true, DelegationID: delegation, ObjectID: "outside-delegation", DesiredState: "done"}
	request(http.MethodPost, workbenchBYOKRunsPath, taskState, 403, nil)
	taskState.ObjectID = object
	configure(invalidOutputKey)
	invalid := finish(start(taskState), "failed", "invalid_response")
	waitOutbound("Current state: open. Requested state: done.")
	if invalid.ProposalID != "" {
		t.Fatal("untyped model output created a task proposal")
	}
	configure(validKey)
	run = finish(start(taskState), "succeeded", "")
	waitOutbound("Current state: open. Requested state: done.")
	proposal, err := service.WorkbenchAgentProposal(delegation, run.ProposalID)
	if err != nil || proposal.Proposal.Status != "review" || proposal.Outcomes[0].Status != "not_started" {
		t.Fatalf("inference did not stop at review: %v", err)
	}
	after, err := os.ReadFile(note)
	if err != nil || string(after) != original {
		t.Fatal("inference mutated the vault")
	}
	custom := common.WorkbenchBYOKConfigInput{Provider: "fixture_vendor", Endpoint: "HTTPS://Inference.Example:443/tenant/openai/v1/", Model: customModel, TokenLimitField: "max_completion_tokens"}
	request(http.MethodPut, workbenchBYOKConfigPath, custom, 400, nil)
	request(http.MethodGet, workbenchBYOKConfigPath, nil, 200, &status)
	if status.Provider != "deepseek" || status.Endpoint != "https://api.deepseek.com" {
		t.Fatal("switching origin without a new credential changed the selected Provider")
	}
	custom.Credential = customRejected
	request(http.MethodPut, workbenchBYOKConfigPath, custom, 200, &status)
	if status.Provider != custom.Provider || status.Model != customModel ||
		status.Endpoint != "https://"+customHost+"/tenant/openai/v1" || status.TokenLimitField != "max_completion_tokens" {
		t.Fatalf("configured target was not normalized: %+v", status)
	}
	finish(start(probe), "failed", "credential_invalid")
	waitOutbound(probePrompt)
	custom.Credential = customRedirect
	request(http.MethodPut, workbenchBYOKConfigPath, custom, 200, nil)
	finish(start(probe), "failed", "provider_rejected")
	waitOutbound(probePrompt)
	custom.Credential = customKey
	request(http.MethodPut, workbenchBYOKConfigPath, custom, 200, nil)
	finish(start(probe), "succeeded", "connection_verified")
	waitOutbound(probePrompt)
	t.Log("custom HTTPS origin, model, parameter profile and credential reached the TLS fixture; cross-origin redirect was blocked")
	for _, marker := range markers {
		if strings.Contains(log.String(), marker) {
			t.Fatal("host log disclosed restricted data")
		}
		for _, file := range []string{"apilot.db", "apilot.db-wal"} {
			data, err := os.ReadFile(filepath.Join(profile, file))
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte(marker)) && marker != privateTitle {
				t.Fatal("SQLite retained a Provider secret or response")
			}
		}
	}
	request(http.MethodDelete, workbenchBYOKConfigPath, nil, 200, &status)
	if status.State != "unconfigured" {
		t.Fatal("cleared profile still has a configured Provider")
	}
	refs, err := integrations.NewWorkbenchCredentialFiles(filepath.Join(dir, "credentials")).List(ctx)
	if err != nil || len(refs) != 0 {
		t.Fatal("synthetic credential survived profile cleanup")
	}
	t.Log("real Pi plus loopback TLS Provider fixture: setup, invalid credential and repair, redirect block, cancellation, timeout, events, allowlist, redaction and review-only proposal")
}
