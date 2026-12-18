package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
	mode := os.Getenv("APILOT_TEST_PI")
	if mode != "1" && mode != "unavailable" {
		t.Skip("set APILOT_TEST_PI=1 for pinned Pi or unavailable for a host that cannot run Pi")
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
	const completeIntent = "Could you mark this task as done?"
	const reopenIntent = "Please reopen this task."
	const completeIntentChinese = "请把这项任务标记为已完成。"
	const reopenIntentChinese = "请重新打开这个任务。"
	const completePrompt = "Current task state: open\nUser intent: Please mark the selected task as finished."
	const reopenPrompt = "Current task state: done\nUser intent: Please put the selected task back into active work."
	const noChangePrompt = "Current task state: open\nUser intent: Please put the selected task back into active work."
	const conflictingKey = "synthetic-conflicting-intent"

	markers := []string{rejectedKey, validKey, privateResponse, privateTitle, "blocking-token", "redirect-token",
		invalidOutputKey, customKey, customRejected, customRedirect, normalReply, emptyStreamKey, errorFrameKey, missingDoneKey, lengthStopKey, conflictingKey}
	observed := make(chan string, 8)
	var providerRequests atomic.Int32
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
		case "Bearer " + conflictingKey:
			if prompt != completePrompt {
				t.Error("missing selected short intent on Provider request")
			}
			response = "reopen"
		case "Bearer " + validKey, "Bearer " + customKey:
			switch prompt {
			case completePrompt:
				response = "complete"
			case reopenPrompt:
				response = "reopen"
			case noChangePrompt:
				response = "clarify"
			case "Current state: open. Requested state: done.":
				response = "done"
			case probePrompt:
			default:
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
		providerRequests.Add(1)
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
			if secrets == privateTitle && strings.HasPrefix(path, workbenchPath+"/tasks?connection=") {
				continue // the authorized local task list is not a Provider disclosure
			}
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
			var current common.WorkbenchBYOKRun
			request(http.MethodGet, workbenchBYOKRunsPath+"/"+run.ID, nil, 200, &current)
			run = current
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
	vault := filepath.Join(dir, "vault")
	if err := os.Mkdir(vault, 0700); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(vault, "tasks.md")
	original := "- [ ] " + privateTitle + " 🆔 byok-fixture\n"
	if err := os.WriteFile(note, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	var noteMu sync.Mutex
	var sourceWrites atomic.Int32
	bridge := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		noteMu.Lock()
		defer noteMu.Unlock()
		name := strings.TrimPrefix(r.URL.Path, "/vault/")
		if filepath.Base(name) != name {
			w.WriteHeader(404)
			return
		}
		path := filepath.Join(vault, name)
		body, err := os.ReadFile(path)
		if err != nil {
			w.WriteHeader(404)
			return
		}
		tag := fmt.Sprintf(`"%x"`, sha256.Sum256(body))
		if r.Method == http.MethodGet {
			w.Header().Set("X-Apilot-Conditional-Write", "vault-process-v1")
			w.Header().Set("ETag", tag)
			_, _ = w.Write(body)
			return
		}
		if r.Method != http.MethodPut || path != note {
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("If-Match") != tag {
			w.WriteHeader(412)
			return
		}
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil || os.WriteFile(path, body, 0600) != nil {
			w.WriteHeader(500)
			return
		}
		sourceWrites.Add(1)
		w.WriteHeader(204)
	}))
	defer bridge.Close()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: bridge.Certificate().Raw})
	enabled := true
	var connection common.WorkbenchSnapshot
	request(http.MethodPut, workbenchPath+"/connections", workbenchConnectionInput{
		Kind: common.WorkbenchObsidianTasks, Name: "BYOK fixture", Vault: vault,
		WorkbenchBridgeInput: common.WorkbenchBridgeInput{Endpoint: bridge.URL, Token: "synthetic-bridge-token", Certificate: string(cert), WriteEnabled: &enabled},
	}, 200, &connection)
	var object string
	for object == "" {
		var page common.WorkbenchPage
		request(http.MethodGet, workbenchPath+"/tasks?connection="+connection.ID, nil, 200, &page)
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
	if mode == "unavailable" {
		configure(validKey)
		denied := []common.WorkbenchBYOKRunInput{
			{Purpose: "connection_check", AllowEgress: true},
			taskState,
			{Purpose: "short_intent", AllowEgress: true, DelegationID: delegation, ObjectID: object, Intent: completeIntent},
		}
		for _, input := range denied {
			unapproved := input
			unapproved.AllowEgress = false
			request(http.MethodPost, workbenchBYOKRunsPath, unapproved, 403, nil)
			if run := finish(start(input), "failed", "runtime_unavailable"); run.ProposalID != "" {
				t.Fatal("unavailable Pi created a proposal")
			}
		}
		var clarification common.WorkbenchBYOKRun
		request(http.MethodPost, workbenchBYOKRunsPath, common.WorkbenchBYOKRunInput{
			Purpose: "short_intent", AllowEgress: true, DelegationID: delegation, Intent: completeIntent,
		}, 200, &clarification)
		if clarification.Status != "needs_input" || clarification.Question == nil {
			t.Fatalf("local clarification did not complete: %+v", clarification)
		}
		if providerRequests.Load() != 0 || sourceWrites.Load() != 0 {
			t.Fatal("unavailable Pi sent a provider request or changed the task source")
		}
		t.Log("connection check, task state and inferred short intent returned runtime_unavailable; local clarification remained available")
		return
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

	modelUsagePath := workbenchPath + "/usage?view=models" + usageWindow(time.Now().UTC().Truncate(24*time.Hour))
	var modelUsage common.WorkbenchUsage
	request(http.MethodGet, modelUsagePath, nil, 200, &modelUsage)
	if modelUsage.Totals.Requests == nil || *modelUsage.Totals.Requests != 0 || len(modelUsage.Groups) != 0 {
		t.Fatalf("connection probes created usage: %+v", modelUsage)
	}
	configure(invalidOutputKey)
	invalid := finish(start(taskState), "failed", "invalid_response")
	waitOutbound("Current state: open. Requested state: done.")
	request(http.MethodGet, modelUsagePath, nil, 200, &modelUsage)
	if modelUsage.Totals.Requests == nil || *modelUsage.Totals.Requests != 1 || modelUsage.Totals.InputTokens.Total != nil {
		t.Fatalf("actual Pi inference was not counted independently of its missing usage: %+v", modelUsage)
	}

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
	t.Run("ShortIntent", func(t *testing.T) {
		configure(validKey)
		var delegated workbenchResultID
		request(http.MethodPost, workbenchPath+"/agent-delegations", map[string]any{"object_ids": []string{object}}, 200, &delegated)
		input := common.WorkbenchBYOKRunInput{Purpose: "short_intent", AllowEgress: true, DelegationID: delegated.ID, Intent: completeIntent}
		question := func(in common.WorkbenchBYOKRunInput) {
			t.Helper()
			var r common.WorkbenchBYOKRun
			request(http.MethodPost, workbenchBYOKRunsPath, in, 200, &r)
			if r.Status != "needs_input" || r.Question == nil || len(r.Question.Options) < 2 || r.ProposalID != "" {
				t.Fatal("missing target or uncertain intent did not stop at a question")
			}
			if strings.HasPrefix(in.Intent, "请") && r.Question.Options[1] != "重开选中的任务" {
				t.Fatal("Chinese clarification should offer a clear reopen action")
			}
		}
		assertState := func(want string, writes int32) {
			t.Helper()
			data, err := os.ReadFile(note)
			if err != nil || !strings.Contains(string(data), want) || sourceWrites.Load() != writes {
				t.Fatalf("independent vault state mismatch: expected checkbox %s and %d writes, got %d writes", want, writes, sourceWrites.Load())
			}
		}
		question(input)
		input.ObjectID = object
		for _, text := range []string{
			"Update this task.",
			"Complete and reopen this task.",
			"Delete this task.",
			"Please reopen this task: " + privateTitle,
			"请重新打开这项任务并删除附件。",
			"请不要重开这项任务。",
		} {
			input.Intent = text
			question(input)
		}
		outside := input
		outside.ObjectID, outside.Intent = "outside-delegation", reopenIntent
		request(http.MethodPost, workbenchBYOKRunsPath, outside, 403, nil)
		assertState("- [ ]", 0)
		select {
		case <-observed:
			t.Fatal("unresolved intent reached the Provider")
		default:
		}
		input.Intent = reopenIntent
		noChange := finish(start(input), "needs_input", "intent_clarification")
		waitOutbound(noChangePrompt)
		if noChange.Question == nil || noChange.ProposalID != "" || noChange.Audit.ObservedState != "open" {
			t.Fatal("model clarification changed or queued the unchanged task")
		}
		assertState("- [ ]", 0)
		input.Intent = completeIntent
		configure(conflictingKey)
		conflict := finish(start(input), "needs_input", "intent_clarification")
		waitOutbound(completePrompt)
		if conflict.Question == nil || conflict.ProposalID != "" {
			t.Fatal("conflicting model action did not stop at a question")
		}
		assertState("- [ ]", 0)
		configure(validKey)
		first := finish(start(input), "succeeded", "")
		waitOutbound(completePrompt)
		pathFor := func(id string) string {
			return workbenchPath + "/agent-delegations/" + delegated.ID + "/proposals/" + id
		}
		readProposal := func(id string) common.WorkbenchAgentControlResult {
			t.Helper()
			var result common.WorkbenchAgentControlResult
			request(http.MethodGet, pathFor(id), nil, 200, &result)
			if len(result.Outcomes) != 1 || len(result.Proposal.Items) != 1 {
				t.Fatal("missing per-item result at the unified operation entry")
			}
			return result
		}
		readInferredProposal := func(r common.WorkbenchBYOKRun) common.WorkbenchAgentControlResult {
			t.Helper()
			if r.Audit == nil || r.Audit.Provider != "deepseek" || r.Audit.Endpoint != "https://api.deepseek.com" ||
				r.Audit.Model != "deepseek-flash" || strings.Join(r.Audit.SourceFields, ",") != "state" ||
				strings.Join(r.Audit.ApprovedProviderFields, ",") != "intent,state" || r.ProposalID == "" {
				t.Fatalf("missing disclosure and operation linkage: %+v", r)
			}
			result := readProposal(r.ProposalID)
			if result.Proposal.IntentAudit == nil || result.Proposal.IntentAudit.ObservedState != r.Audit.ObservedState {
				t.Fatal("missing audit or per-item result at the unified operation entry")
			}
			return result
		}
		waitReadback := func(id string) common.WorkbenchAgentControlResult {
			t.Helper()
			deadline := time.Now().Add(10 * time.Second)
			var result common.WorkbenchAgentControlResult
			for ctx.Err() == nil && time.Now().Before(deadline) {
				result = readProposal(id)
				if result.Outcomes[0].Status == "succeeded" {
					return result
				}
				if result.Outcomes[0].Status == "failed" {
					t.Fatal("source rejected the operation")
				}
				if result.Outcomes[0].Phase == common.WorkbenchOperationNeedsReview {
					// A watcher can win the snapshot fence during initial readback.
					// Reconcile only reads the source and never replays its write.
					request(http.MethodPost, pathFor(id)+"/reconcile", nil, 200, nil)
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Fatalf("no verified readback: proposal=%s impact=%s reason=%q outcome=%+v", result.Proposal.Status, result.Proposal.Impact, result.Proposal.Reason, result.Outcomes)
			return common.WorkbenchAgentControlResult{}
		}
		initial := readInferredProposal(first)
		if initial.Proposal.Impact != "low" || initial.Proposal.Status != "submitted" {
			t.Fatalf("automatic submission missing: %+v", initial)
		}
		completed := waitReadback(first.ProposalID)
		if completed.Proposal.Impact != "low" || completed.Proposal.Items[0].Action.State != "done" ||
			completed.Proposal.IntentAudit.ObservedState != "open" {
			t.Fatalf("first intent did not complete the selected task: %+v", completed)
		}
		assertState("- [x]", 1)
		var lastProposalID string
		for _, step := range []struct {
			intent, prompt, target, before, after string
			writes                                int32
		}{
			{reopenIntent, reopenPrompt, "open", "- [x]", "- [ ]", 1},
			{completeIntentChinese, completePrompt, "done", "- [ ]", "- [x]", 2},
			{reopenIntentChinese, reopenPrompt, "open", "- [x]", "- [ ]", 3},
		} {
			input.Intent = step.intent
			run := finish(start(input), "succeeded", "")
			waitOutbound(step.prompt)
			review := readInferredProposal(run)
			if review.Proposal.Impact != "high" || review.Proposal.Status != "review" || review.Proposal.CumulativeWrites != int(step.writes)+1 ||
				review.Proposal.Items[0].Action.State != step.target || review.Outcomes[0].Status != "not_started" {
				t.Fatalf("intent did not stop for cumulative review: %+v", review)
			}
			assertState(step.before, step.writes)
			request(http.MethodPost, pathFor(run.ProposalID)+"/decision", map[string]any{"digest": review.Proposal.Digest, "approve": true}, 200, nil)
			waitReadback(run.ProposalID)
			lastProposalID = run.ProposalID
			assertState(step.after, step.writes+1)
		}
		prior := readProposal(lastProposalID)
		var recovery common.WorkbenchAgentControlResult
		request(http.MethodPost, pathFor(lastProposalID)+"/recovery", map[string]any{
			"request_id": prior.Outcomes[0].RequestID, "recovery_id": "restore-before-reopen",
		}, 200, &recovery)
		if recovery.Proposal.Status != "review" || recovery.Proposal.Items[0].Action.State != "done" {
			t.Fatalf("recovery was not proposed for review: %+v", recovery)
		}
		assertState("- [ ]", 4)
		request(http.MethodPost, pathFor(recovery.Proposal.ID)+"/decision", map[string]any{"digest": recovery.Proposal.Digest, "approve": true}, 200, nil)
		waitReadback(recovery.Proposal.ID)
		assertState("- [x]", 5)
		select {
		case <-observed:
			t.Fatal("recovery emitted a Provider request")
		default:
		}
		t.Log("normalized English and Chinese intent reached Pi; unsafe expressions stayed local; explicit review and recovery were verified on disk")

	})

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

type assistantTestCredentials struct {
	integrations.WorkbenchCredentialStore
	reads atomic.Int64
}

func (c *assistantTestCredentials) Get(ctx context.Context, ref string) (string, error) {
	c.reads.Add(1)
	return c.WorkbenchCredentialStore.Get(ctx, ref)
}

func TestWorkbenchAssistantUnixAPI(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "apilot-assistant-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	credentialsDir := filepath.Join(dir, "credentials")
	if err := os.Mkdir(credentialsDir, 0700); err != nil {
		t.Fatal(err)
	}
	type capture struct {
		Fields   map[string]json.RawMessage
		Messages []common.AssistantMessage
	}
	outbound := make(chan capture, 8)
	var failBeforeWrite, failToolFollowup atomic.Bool
	var transportCalls atomic.Int64
	transport := byokTestTransport(func(req *http.Request) (*http.Response, error) {
		transportCalls.Add(1)
		if failBeforeWrite.Load() {
			return nil, errors.New("synthetic dial failure before body read")
		}
		if req.URL.String() != "https://inference.example/private/v1/chat/completions" || req.Header.Get("Authorization") != "Bearer synthetic-key" {
			return nil, errors.New("unexpected fixture target")
		}
		var payload capture
		if err := json.NewDecoder(req.Body).Decode(&payload.Fields); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload.Fields["messages"], &payload.Messages); err != nil {
			return nil, err
		}
		last := payload.Messages[len(payload.Messages)-1]
		if last.Role == "tool" && failToolFollowup.Load() {
			return nil, errors.New("synthetic dial failure before tool results were written")
		}
		trace := httptrace.ContextClientTrace(req.Context())
		if trace == nil || trace.WroteRequest == nil {
			return nil, errors.New("missing write callback")
		}
		trace.WroteRequest(httptrace.WroteRequestInfo{})
		trace.WroteRequest(httptrace.WroteRequestInfo{})
		outbound <- payload
		delta := `data: {"choices":[{"delta":{"content":"合成回复"},"finish_reason":"stop"}]}`
		switch {
		case last.Content == "lookup":
			delta = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"fixture-sources","type":"function","function":{"name":"task_sources","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`
		case last.Role == "tool" && strings.Contains(last.Content, "source_ref"):
			delta = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"fixture-search","type":"function","function":{"name":"task_search","arguments":"{\"source_ref\":3,\"keyword\":\"synthetic\",\"limit\":20}"}},{"index":1,"id":"fixture-private-search","type":"function","function":{"name":"task_search","arguments":"{\"keyword\":\"fixture-private-assignee\",\"limit\":20}"}}]},"finish_reason":"tool_calls"}]}`
		case last.Content == "tool":
			delta = `data: {"choices":[{"delta":{"content":"partial","tool_calls":[{"id":"fixture"}]},"finish_reason":"stop"}]}`
		case last.Content == "truncated":
			delta = strings.Replace(delta, `"stop"`, "null", 1)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(delta + "\n\n"))}, nil
	})
	profile := filepath.Join(dir, "profile")
	// Seed the existing settings schema before starting the candidate service.
	if err := os.Mkdir(profile, 0700); err != nil {
		t.Fatal(err)
	}
	previous, err := dal.Open(filepath.Join(profile, "apilot.db"))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := previous.Settings()
	if err != nil {
		previous.Close()
		t.Fatal(err)
	}
	saved.AssistantSystemPrompt = "Custom fixture"
	saveErr := previous.SaveSettings(saved)
	closeErr := previous.Close()
	if saveErr != nil || closeErr != nil {
		t.Fatalf("seed settings: save=%v close=%v", saveErr, closeErr)
	}
	var store *dal.Store
	openStore := func(path string) (services.Store, error) {
		var err error
		store, err = dal.Open(path)
		return store, err
	}
	credentials := &assistantTestCredentials{WorkbenchCredentialStore: integrations.NewWorkbenchCredentialFiles(credentialsDir)}
	service, err := services.NewWithWorkbenchBYOKDependencies(profile, openStore, services.BuiltinWorkbenchPluginRegistry(),
		services.ObsidianSyncOptions{}, services.WorkbenchGitHubDependencies{}, services.WorkbenchBYOKDependencies{
			Credentials: credentials, Transport: transport,
		})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	obsidian := common.WorkbenchConnection{ID: "obsidian", Kind: common.WorkbenchObsidianTasks, Name: "fixture-private-name", Scope: "notes", Version: 1}
	local := common.WorkbenchConnection{ID: "local-fixture", Kind: common.WorkbenchLocal, Version: 1}
	for _, c := range []common.WorkbenchConnection{obsidian, local} {
		if err := store.SaveWorkbench(c, false); err != nil {
			t.Fatal(err)
		}
		task := common.WorkbenchTask{ID: c.ID + "-task", ConnectionID: c.ID, Kind: c.Kind, SourceKey: "fixture", Title: "Synthetic task",
			State: "open", Summary: "PRIVATE_BODY", Locator: "fixture-private-location", Assignees: []string{"fixture-private-assignee"}, NativeFields: map[string]string{"path": "notes/private-folder/fixture.md", "line": "3"}}
		tasks := []common.WorkbenchTask{task}
		if c.ID == obsidian.ID {
			outside := task
			outside.ID, outside.SourceKey, outside.Title = "outside-task", "outside", "Synthetic outside scope"
			outside.NativeFields = map[string]string{"path": "other/fixture.md", "line": "3"}
			tasks = append(tasks, outside)
		}
		now := time.Now()
		if err := store.RecordWorkbench(c, nil, nil, tasks, &now); err != nil {
			t.Fatal(err)
		}
	}
	socket := config.HTTPSocketPath(profile)
	listener, err := listenWorkbenchHTTP(service, socket, profile)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.close()
	ipc, err := Listen(service, config.SocketPath(profile))
	if err != nil {
		t.Fatal(err)
	}
	defer ipc.Close()
	settingsClient := services.NewRemote(config.SocketPath(profile))
	updatePrompt := func(value string) {
		t.Helper()
		settings := service.Settings()
		_, err := settingsClient.Call("settings.update", map[string]any{
			"expected_revision": settings.Revision,
			"patch":             map[string]string{"assistant_system_prompt": value},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	client := agentControlSocketClient(t, socket)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	request := func(method, path string, body []byte, want int, out any) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, "http://apilot"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			data, _ := io.ReadAll(res.Body)
			t.Fatalf("%s %s got %d want %d: %s", method, path, res.StatusCode, want, data)
		}
		if out != nil {
			if err := json.NewDecoder(res.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}
	configBody := []byte(`{"endpoint":"https://inference.example/private/v1","model":"fixture-model","token_limit_field":"max_completion_tokens","credential":"synthetic-key"}`)
	var status common.WorkbenchBYOKStatus
	request(http.MethodPut, workbenchBYOKConfigPath, configBody, 200, &status)
	originalVersion := status.ConfigVersion
	if len(originalVersion) != 32 {
		t.Fatal("configuration version missing")
	}
	request(http.MethodPut, workbenchBYOKConfigPath, []byte(`{"endpoint":"https://inference.example/private/v1","model":"fixture-model","token_limit_field":"max_completion_tokens"}`), 200, &status)
	if status.ConfigVersion != originalVersion {
		t.Fatal("no-op save changed the version")
	}
	request(http.MethodPut, workbenchBYOKConfigPath, []byte(`{"endpoint":"https://inference.example/private/v1","model":"replacement-model","token_limit_field":"max_completion_tokens"}`), 200, &status)
	if status.ConfigVersion == originalVersion {
		t.Fatal("target change retained the version")
	}
	replacementVersion := status.ConfigVersion
	request(http.MethodPut, workbenchBYOKConfigPath, configBody, 200, &status)
	if status.ConfigVersion == replacementVersion || status.ConfigVersion == originalVersion {
		t.Fatal("target rollback reused an old version")
	}
	prior := status.ConfigVersion
	request(http.MethodPut, workbenchBYOKConfigPath, configBody, 200, &status)
	if status.ConfigVersion == prior {
		t.Fatal("credential replacement retained the version")
	}
	var current common.WorkbenchBYOKStatus
	request(http.MethodGet, workbenchBYOKConfigPath, nil, 200, &current)
	if current.ConfigVersion != status.ConfigVersion {
		t.Fatal("GET and PUT disagree on configuration version")
	}
	start := func(version, id string) []byte {
		body, err := json.Marshal(common.WorkbenchBYOKRunInput{Purpose: "assistant_chat", AllowEgress: true, ConfigVersion: version, ObjectID: id, Messages: []common.AssistantMessage{{Role: "user", Content: "fixture"}}})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	for _, tc := range []struct {
		version    string
		httpStatus int
		code       string
	}{
		{"", 400, "INVALID_ARGUMENT"}, {originalVersion, 409, "STALE_REVISION"}, {replacementVersion, 409, "STALE_REVISION"}, {prior, 409, "STALE_REVISION"},
	} {
		var problem struct {
			Errors []struct{ Location, Message string }
		}
		request(http.MethodPost, workbenchBYOKRunsPath, start(tc.version, "missing-task"), tc.httpStatus, &problem)
		if len(problem.Errors) != 1 || problem.Errors[0].Location != "code" || problem.Errors[0].Message != tc.code {
			t.Fatalf("binding error: %+v", problem)
		}
	}
	if credentials.reads.Load() != 0 || transportCalls.Load() != 0 {
		t.Fatal("invalid binding read a credential or attempted transport")
	}
	// The same synthetic cases can run against the baseline. Only the new
	// endpoint and candidate prompt assertions differ between revisions.
	promptPath := workbenchPath + "/assistant-prompt"
	if os.Getenv("APILOT_TEST_ASSISTANT_BASELINE") == "1" {
		request(http.MethodGet, promptPath, nil, 404, nil)
	}
	assertEffectivePrompt := func(custom string) string {
		t.Helper()
		settings := service.Settings()
		if settings.AssistantSystemPrompt != custom {
			t.Fatalf("settings readback mismatch: %q", settings.AssistantSystemPrompt)
		}
		if os.Getenv("APILOT_TEST_ASSISTANT_BASELINE") == "1" {
			return ""
		}
		var effective struct {
			Version          string `json:"version"`
			SettingsRevision int64  `json:"settings_revision"`
			EffectivePrompt  string `json:"effective_prompt"`
		}
		request(http.MethodGet, promptPath, nil, 200, &effective)
		if effective.Version != "assistant-319-c1" || effective.SettingsRevision != settings.Revision ||
			!strings.Contains(effective.EffectivePrompt, "aPilot 内置 AI 工作助理") ||
			strings.Contains(effective.EffectivePrompt, "Custom fixture") != (custom == "Custom fixture") ||
			strings.Contains(effective.EffectivePrompt, "Replacement fixture") != (custom == "Replacement fixture") {
			t.Fatalf("unexpected effective prompt: %+v", effective)
		}
		return effective.EffectivePrompt
	}
	effective := assertEffectivePrompt("Custom fixture")
	request(http.MethodPost, workbenchBYOKRunsPath, []byte(`{"purpose":"assistant_chat","allow_egress":false,"messages":[{"role":"user","content":"fixture"}]}`), 403, nil)
	request(http.MethodPost, workbenchBYOKRunsPath, []byte("{\"purpose\":\"assistant_chat\",\"allow_egress\":true,\"messages\":[{\"role\":\"user\",\"content\":\"\xff\"}]}"), 400, nil)
	request(http.MethodPost, workbenchBYOKRunsPath, start(status.ConfigVersion, "missing"), 404, nil)
	request(http.MethodPost, workbenchBYOKRunsPath, start(status.ConfigVersion, "outside-task"), 403, nil)
	if credentials.reads.Load() != 0 || transportCalls.Load() != 0 {
		t.Fatal("readback or rejected send accessed credentials or transport")
	}
	guideCases := map[string]struct {
		want  []string
		avoid string
	}{
		"怎样查看我的待办":                                    {[]string{"[product.lookup]", "左侧导航", "「任务」", "「待处理」", "只读"}, "[skill.summary]"},
		"Where can I see my to-do list?":              {[]string{"[product.lookup]", "左侧导航", "「待处理」"}, "[skill.summary]"},
		"请总结会议纪要里的待办":                                 {[]string{"[skill.summary]"}, "[product.lookup]"},
		"Summarize the action items from these notes": {[]string{"[skill.summary]"}, "[product.lookup]"},
		"请写日报并做进展分析":                                  {[]string{"[skill.weekly]", "当天", "已完成", "阻塞", "下一步"}, "[product.lookup]"},
		"Write a daily report and analyze progress":   {[]string{"[skill.weekly]", "当天", "已完成", "下一步"}, "[product.lookup]"},
		"根据这些任务给出优先级建议":                               {[]string{"[skill.breakdown]", "截止时间", "建议排序"}, "[product.lookup]"},
		"分析这些任务的进展":                                   {[]string{"[skill.weekly]", "缺少起点时只报告当前状态"}, "[product.lookup]"},
		"Give me a progress analysis":                 {[]string{"[skill.weekly]", "缺少起点时只报告当前状态"}, "[product.lookup]"},
		"Help me prioritize these tasks":              {[]string{"[skill.breakdown]", "截止时间", "建议排序"}, "[product.lookup]"},
	}
	for _, tc := range []struct {
		id, user string
		history  bool
		context  bool
		fails    bool
	}{
		{"", "first", false, false, false},
		{"", "replacement", false, false, false},
		{"", "second", true, false, false},
		{"", "怎样查看我的待办", false, false, false},
		{"", "Where can I see my to-do list?", false, false, false},
		{"", "请总结会议纪要里的待办", false, false, false},
		{"", "Summarize the action items from these notes", false, false, false},
		{"", "请写日报并做进展分析", false, false, false},
		{"", "分析这些任务的进展", false, false, false},
		{"", "Give me a progress analysis", false, false, false},
		{"", "Write a daily report and analyze progress", false, false, false},
		{"", "根据这些任务给出优先级建议", false, false, false},
		{"", "Help me prioritize these tasks", false, false, false},

		{"obsidian-task", "谁负责？什么时候到期？", false, true, false},
		{"local-fixture-task", "detail", false, false, false},
		{"", "tool", false, false, true},
		{"", "truncated", false, false, true},
	} {
		input := common.WorkbenchBYOKRunInput{Purpose: "assistant_chat", AllowEgress: true, ConfigVersion: status.ConfigVersion, ObjectID: tc.id}
		if tc.user == "replacement" {
			updatePrompt("Replacement fixture")
			effective = assertEffectivePrompt("Replacement fixture")
		}
		if tc.history {
			input.Messages = []common.AssistantMessage{{Role: "user", Content: "first"}, {Role: "assistant", Content: "合成回复"}}
			updatePrompt("　")
			if saved, err := store.Settings(); err != nil || saved.AssistantSystemPrompt != "" {
				t.Fatalf("clear readback error: %v", err)
			}
			effective = assertEffectivePrompt("")
		}
		input.Messages = append(input.Messages, common.AssistantMessage{Role: "user", Content: tc.user})
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		var run common.WorkbenchBYOKRun
		request(http.MethodPost, workbenchBYOKRunsPath, body, 200, &run)
		if run.Status != "running" {
			t.Fatalf("initial status: %s", run.Status)
		}
		var sent capture
		select {
		case sent = <-outbound:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		for run.Status == "running" {
			select {
			case <-time.After(10 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			var current common.WorkbenchBYOKRun
			request(http.MethodGet, workbenchBYOKRunsPath+"/"+run.ID, nil, 200, &current)
			run = current
		}
		expectedFields := []string{"max_completion_tokens", "messages", "model", "stream"}
		if len(sent.Fields) != len(expectedFields) || string(sent.Fields["max_completion_tokens"]) != "1024" || len(sent.Messages) != 1+len(input.Messages) {
			t.Fatal("unexpected provider payload")
		}
		for i, message := range input.Messages {
			if sent.Messages[i+1] != message {
				t.Fatal("history changed")
			}
		}
		prompt := sent.Messages[0].Content
		if os.Getenv("APILOT_TEST_ASSISTANT_BASELINE") != "1" {
			switch guide, isGuide := guideCases[tc.user]; {
			case isGuide:
				for _, want := range guide.want {
					if !strings.Contains(prompt, want) {
						t.Errorf("%q did not load %q", tc.user, want)
					}
				}
				if strings.Contains(prompt, guide.avoid) {
					t.Errorf("%q unexpectedly loaded %q", tc.user, guide.avoid)
				}
			case tc.context:
				if !strings.Contains(prompt, "[skill.clarification]") || !strings.Contains(prompt, "负责人、日期、指标时标明缺失") {
					t.Fatal("selected task is missing scoped clarification guidance")
				}
			case tc.id != "":
				if !strings.Contains(prompt, "没有可披露的选中任务快照") {
					t.Fatal("unsupported selected task did not receive the missing context instruction")
				}
			case prompt != effective:
				t.Fatal("plain chat did not send the effective prompt read over HTTP")
			}
		}
		if strings.Contains(prompt, "Custom fixture") != (tc.user == "first") ||
			strings.Contains(prompt, "Replacement fixture") != (tc.user == "replacement") ||
			strings.Contains(prompt, "fixture.md:3") != tc.context || strings.Contains(prompt, "Synthetic task") != tc.context ||
			strings.Contains(prompt, "private-folder") || strings.Contains(prompt, "PRIVATE_BODY") || (tc.id != "" && strings.Contains(prompt, tc.id)) {
			t.Fatal("provider prompt has unexpected context")
		}
		expectedFields = append(expectedFields, "messages[].role", "messages[].content")
		if tc.context {
			expectedFields = append(expectedFields, "source_location", "state", "title")
		}
		if run.AssistantAudit == nil || run.AssistantAudit.Host != "inference.example" ||
			strings.Join(run.AssistantAudit.Fields, ",") != strings.Join(expectedFields, ",") || run.ProposalID != "" {
			t.Fatal("missing or unexpected assistant audit")
		}
		if tc.fails {
			if run.Status != "failed" || run.Code != "invalid_response" || run.Reply != "" {
				t.Fatal("invalid output accepted")
			}
		} else if run.Status != "succeeded" || run.Reply != "合成回复" {
			t.Fatal("valid output rejected")
		}
	}
	lookup := common.WorkbenchBYOKRunInput{
		Purpose: "assistant_chat", AllowEgress: true, AllowTaskLookup: true, ConfigVersion: status.ConfigVersion,
		Messages: []common.AssistantMessage{{Role: "user", Content: "lookup"}},
	}
	submitLookup := func(input common.WorkbenchBYOKRunInput) common.WorkbenchBYOKRun {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		var run common.WorkbenchBYOKRun
		request(http.MethodPost, workbenchBYOKRunsPath, body, 200, &run)
		return run
	}
	finishLookup := func(run common.WorkbenchBYOKRun) common.WorkbenchBYOKRun {
		t.Helper()
		for run.Status == "running" {
			select {
			case <-time.After(10 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			request(http.MethodGet, workbenchBYOKRunsPath+"/"+run.ID, nil, 200, &run)
		}
		return run
	}
	captureLookup := func() capture {
		t.Helper()
		select {
		case sent := <-outbound:
			return sent
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return capture{}
		}
	}
	lookup.ObjectID = "obsidian-task"
	invalidLookup, err := json.Marshal(lookup)
	if err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, workbenchBYOKRunsPath, invalidLookup, 400, nil)
	lookup.ObjectID = ""

	run := submitLookup(lookup)
	initialLookup, sourcesLookup, tasksLookup := captureLookup(), captureLookup(), captureLookup()
	if len(initialLookup.Messages) != 2 || string(initialLookup.Fields["tool_choice"]) != `"auto"` ||
		!strings.Contains(initialLookup.Messages[0].Content, "task_search") {
		t.Fatal("task lookup was not offered for the approved run")
	}
	if got := sourcesLookup.Messages[len(sourcesLookup.Messages)-1]; got != (common.AssistantMessage{
		Role: "tool", Content: `[{"source_ref":1,"source_type":"local"},{"source_ref":2,"source_type":"local"},{"source_ref":3,"source_type":"obsidian_tasks"}]`,
	}) {
		t.Fatalf("source projection changed: %+v", got)
	}
	lastMessages := []struct {
		Role       string `json:"role"`
		Content    string `json:"content"`
		ToolCallID string `json:"tool_call_id"`
	}{}
	if err := json.Unmarshal(tasksLookup.Fields["messages"], &lastMessages); err != nil || len(lastMessages) != 7 {
		t.Fatal("missing tool messages in follow-up")
	}
	last := lastMessages[len(lastMessages)-2]
	if last.Role != "tool" || last.ToolCallID != "fixture-search" ||
		last.Content != `[{"title":"Synthetic task","state":"open"}]` {
		t.Fatalf("task projection or tool correlation changed: %+v", last)
	}
	private := lastMessages[len(lastMessages)-1]
	if private.Role != "tool" || private.ToolCallID != "fixture-private-search" || private.Content != "[]" {
		t.Fatal("private task fields affected search results")
	}
	run = finishLookup(run)
	if run.Status != "succeeded" || run.AssistantAudit == nil ||
		!slices.Contains(run.AssistantAudit.Fields, "tool_results[].title") ||
		!slices.Contains(run.AssistantAudit.Fields, "tool_results[].source_ref") {
		t.Fatalf("expected successful audited lookup, got %+v", run)
	}

	failToolFollowup.Store(true)
	run = submitLookup(lookup)
	captureLookup()
	run = finishLookup(run)
	if run.Status != "failed" || run.AssistantAudit == nil ||
		slices.Contains(run.AssistantAudit.Fields, "tool_results[].source_ref") {
		t.Fatalf("audit recorded results that were never written: %+v", run)
	}
	failToolFollowup.Store(false)

	failBeforeWrite.Store(true)
	var failed common.WorkbenchBYOKRun
	request(http.MethodPost, workbenchBYOKRunsPath, start(status.ConfigVersion, ""), 200, &failed)
	for failed.Status == "running" {
		select {
		case <-time.After(10 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		var latest common.WorkbenchBYOKRun
		request(http.MethodGet, workbenchBYOKRunsPath+"/"+failed.ID, nil, 200, &latest)
		failed = latest
	}
	if failed.Status != "failed" || failed.Code != "provider_unavailable" || failed.AssistantAudit != nil {
		t.Fatalf("pre-write failure published audit or wrong status: %+v", failed)
	}
	select {
	case <-outbound:
		t.Fatal("pre-write failure reached the body capture")
	default:
	}
	var cleared common.WorkbenchBYOKStatus
	request(http.MethodDelete, workbenchBYOKConfigPath, nil, 200, &cleared)
	if cleared.ConfigVersion != "" {
		t.Fatal("clear exposed a configuration version")
	}
	calls, reads := transportCalls.Load(), credentials.reads.Load()
	request(http.MethodPost, workbenchBYOKRunsPath, start(status.ConfigVersion, ""), 409, nil)
	if transportCalls.Load() != calls || credentials.reads.Load() != reads {
		t.Fatal("revoked version reached credentials or transport")
	}

}
