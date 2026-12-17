package integrations

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

const (
	WorkbenchPiPath      = "/opt/homebrew/bin/pi"
	WorkbenchPiVersion   = "0.84.1"
	WorkbenchNodePath    = "/opt/homebrew/bin/node"
	WorkbenchNodeVersion = "v26.15.0"
	piProvider           = "apilot-byok"
)

const piModel = "apilot-chat"

// RunWorkbenchPi gives the pinned runtime only the approved prompt and a
// one-shot loopback grant. The provider's credential remains in this process.
func RunWorkbenchPi(ctx context.Context, transport http.RoundTripper, target WorkbenchBYOKTarget, credential string, approved WorkbenchBYOKRequest) (string, error) {
	if len(approved.Messages) != 2 || approved.Messages[0].Role != "system" || approved.Messages[1].Role != "user" {
		return "", BYOKEgressDenied
	}
	executable, err := os.Executable()
	if err != nil {
		return "", BYOKRuntimeUnavailable
	}
	return runWorkbenchPi(ctx, transport, target, credential, approved, executable, workbenchPiHostSupported())
}

func runWorkbenchPi(ctx context.Context, transport http.RoundTripper, target WorkbenchBYOKTarget, credential string, approved WorkbenchBYOKRequest, executable string, hostSupported bool) (string, error) {
	if !hostSupported {
		return "", BYOKRuntimeUnavailable
	}
	dir, err := os.MkdirTemp("", "apilot-pi-")
	if err != nil {
		return "", BYOKRuntimeUnavailable
	}
	defer os.RemoveAll(dir)
	canonical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", BYOKRuntimeUnavailable
	}
	dir = canonical
	env := []string{"HOME=" + dir, "TMPDIR=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_CACHE_HOME=" + dir,
		"PI_CODING_AGENT_DIR=" + dir, "PI_CODING_AGENT_SESSION_DIR=" + dir,
		"PI_OFFLINE=1", "PI_TELEMETRY=0", "TERM=dumb", "PATH=/usr/bin:/bin"}
	pi, bundled, err := workbenchPiRuntime(executable)
	if err != nil {
		return "", BYOKRuntimeUnavailable
	}
	if !bundled {
		env[len(env)-1] = "PATH=/opt/homebrew/bin:/usr/bin:/bin"
		if !workbenchRuntimeVersion(ctx, dir, env, WorkbenchNodePath, WorkbenchNodeVersion) {
			return "", BYOKRuntimeUnavailable
		}
	}
	if !workbenchRuntimeVersion(ctx, dir, env, pi, WorkbenchPiVersion) {
		return "", BYOKRuntimeUnavailable
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", BYOKRuntimeUnavailable
	}
	token := common.ID() + common.ID()
	if err := writeWorkbenchPiModels(dir, "http://"+listener.Addr().String()+"/v1", token); err != nil {
		listener.Close()
		return "", BYOKRuntimeUnavailable
	}
	child, stopChild := context.WithCancel(ctx)
	defer stopChild()
	var used atomic.Bool
	type gatewayResult struct {
		text string
		err  error
	}
	result := make(chan gatewayResult, 1)
	server := &http.Server{
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 5 * time.Second, MaxHeaderBytes: 8 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			piRequest := r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions" && r.URL.RawQuery == "" &&
				subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) == 1
			if !piRequest {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if !used.CompareAndSwap(false, true) {
				w.WriteHeader(http.StatusConflict)
				return
			}
			var delivered gatewayResult
			defer func() {
				result <- delivered
				if delivered.err != nil {
					stopChild()
				}
			}()
			if !verifyWorkbenchPiRequest(w, r, dir, approved.Messages) || (approved.Check != nil && !approved.Check(r.Context())) {
				delivered.err = BYOKEgressDenied
				w.WriteHeader(http.StatusForbidden)
				return
			}
			completion, err := requestWorkbenchBYOK(r.Context(), transport, target, credential, approved, false, nil)
			if err != nil {
				delivered.err = err
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			delivered.text = completion.text
			if _, err := w.Write(completion.body); err != nil {
				delivered.err = BYOKInvalidResponse
			}
		}),
	}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	args := []string{"--offline", "--no-approve", "--no-tools", "--no-extensions", "--no-skills",
		"--no-prompt-templates", "--no-themes", "--no-context-files", "--no-session", "--thinking", "off",
		"--provider", piProvider, "--model", piModel, "--system-prompt", approved.Messages[0].Content, "--print"}
	cmd := exec.CommandContext(child, pi, args...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, env, strings.NewReader(approved.Messages[1].Content)
	cmd.WaitDelay = 2 * time.Second
	var output workbenchPiOutput
	cmd.Stdout = &output
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if !used.Load() {
		return "", BYOKRuntimeUnavailable
	}
	select {
	case delivered := <-result:
		if delivered.err != nil {
			return "", workbenchBYOKErrorCode(delivered.err)
		}
		reply := strings.TrimSpace(output.String())
		if runErr != nil || reply == "" || reply != delivered.text {
			return "", BYOKInvalidResponse
		}
		return reply, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// The bundled Pi 0.84.1 executable has a macOS 13.0 deployment target.
func workbenchPiMacOSSupported(version string) bool {
	parts := strings.Split(version, ".")
	for _, part := range parts {
		if part == "" || strings.Trim(part, "0123456789") != "" {
			return false
		}
	}
	n, err := strconv.Atoi(parts[0])
	return err == nil && n >= 13
}

// Bundled hosts fail closed if their runtime is missing or resolves outside the
// fixed resource path. Bare development hosts retain the pinned local fallback.
func workbenchPiRuntime(executable string) (path string, bundled bool, err error) {
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil || !filepath.IsAbs(executable) {
		return "", false, BYOKRuntimeUnavailable
	}
	macos := filepath.Dir(executable)
	contents := filepath.Dir(macos)
	if filepath.Base(macos) != "MacOS" || filepath.Base(contents) != "Contents" ||
		!strings.HasSuffix(filepath.Base(filepath.Dir(contents)), ".app") {
		return WorkbenchPiPath, false, nil
	}
	pi := filepath.Join(contents, "Resources", "pi-runtime", "pi")
	resolved, err := filepath.EvalSymlinks(pi)
	if err != nil || resolved != pi {
		return "", true, BYOKRuntimeUnavailable
	}
	return pi, true, nil
}

func workbenchRuntimeVersion(ctx context.Context, dir string, env []string, program, version string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--version")
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, env, time.Second
	var output workbenchPiOutput
	cmd.Stdout = &output
	return cmd.Run() == nil && strings.TrimSpace(output.String()) == version
}

func writeWorkbenchPiModels(dir, base, token string) error {
	// This file holds a random loopback-only grant, never a Provider secret.
	model := map[string]any{"id": piModel, "name": piModel,
		"reasoning": false, "input": []string{"text"}, "contextWindow": 8192, "maxTokens": 256}
	provider := map[string]any{"baseUrl": base, "api": "openai-completions", "apiKey": token, "models": []any{model},
		"compat": map[string]bool{"supportsDeveloperRole": false, "supportsStore": false, "supportsReasoningEffort": false}}
	data, err := json.Marshal(map[string]any{"providers": map[string]any{piProvider: provider}})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "models.json"), data, 0600)
}

func verifyWorkbenchPiRequest(w http.ResponseWriter, r *http.Request, dir string, approved []WorkbenchBYOKMessage) bool {
	var request struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Stream bool              `json:"stream"`
		Tools  []json.RawMessage `json:"tools"`
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil || json.Unmarshal(data, &request) != nil || request.Model != piModel ||
		!request.Stream || len(request.Tools) != 0 || len(request.Messages) != 2 ||
		request.Messages[0].Role != "system" || request.Messages[1].Role != "user" {
		return false
	}
	// Pi 0.84.1 adds its isolated cwd and encodes piped input as one text
	// part. Check their exact shape, then discard Pi's payload entirely.
	var system string
	if err := json.Unmarshal(request.Messages[0].Content, &system); err != nil ||
		system != approved[0].Content+"\nCurrent working directory: "+dir {
		return false
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	return json.Unmarshal(request.Messages[1].Content, &parts) == nil && len(parts) == 1 &&
		parts[0].Type == "text" && parts[0].Text == approved[1].Content
}

type workbenchPiOutput struct {
	buffer bytes.Buffer
}

func (b *workbenchPiOutput) String() string { return b.buffer.String() }

func (b *workbenchPiOutput) Write(data []byte) (int, error) {
	if b.buffer.Len()+len(data) > 4096 {
		return 0, BYOKInvalidResponse
	}
	return b.buffer.Write(data)
}
