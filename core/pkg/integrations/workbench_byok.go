package integrations

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alswl/apilot/core/pkg/common"
)

const workbenchBYOKMaxResponse = 128 << 10

// WorkbenchBYOKMaxToolResult bounds one serialized tool result in bytes.
const WorkbenchBYOKMaxToolResult = 8 << 10

type WorkbenchBYOKMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type WorkbenchBYOKTool struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// WorkbenchBYOKToolHandler executes one allowlisted tool call. It returns the
// bounded JSON result and the field names disclosed to the provider.
type WorkbenchBYOKToolHandler func(ctx context.Context, name string, arguments json.RawMessage) (json.RawMessage, []string, error)

// WorkbenchUsageReservation persists a pending round before the transport can send it.
type WorkbenchUsageReservation func(context.Context, string, string) (func(common.WorkbenchProviderUsage), error)

type WorkbenchBYOKRequest struct {
	ReserveUsage WorkbenchUsageReservation
	Messages     []WorkbenchBYOKMessage
	Check        func(context.Context) bool
	Sending      func(bool)
	Tools        []WorkbenchBYOKTool
	ToolHandler  WorkbenchBYOKToolHandler
	maxTokens    int
}

type WorkbenchBYOKError string

func (e WorkbenchBYOKError) Error() string { return string(e) }

const (
	BYOKCredentialInvalid     WorkbenchBYOKError = "credential_invalid"
	BYOKCredentialUnavailable WorkbenchBYOKError = "credential_unavailable"
	BYOKProviderUnavailable   WorkbenchBYOKError = "provider_unavailable"
	BYOKProviderRejected      WorkbenchBYOKError = "provider_rejected"
	BYOKEgressDenied          WorkbenchBYOKError = "egress_denied"
	BYOKRuntimeUnavailable    WorkbenchBYOKError = "runtime_unavailable"
	BYOKInvalidResponse       WorkbenchBYOKError = "invalid_response"
)

func workbenchBYOKTransport(target WorkbenchBYOKTarget) *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	hostname := target.base.Hostname()
	port := target.base.Port()
	if port == "" {
		port = "443"
	}
	expected := net.JoinHostPort(hostname, port)
	return &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != expected {
				return nil, BYOKEgressDenied
			}
			addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", hostname)
			if err != nil {
				return nil, err
			}
			for _, ip := range addrs {
				ip = ip.Unmap()
				if !workbenchBYOKPublicIP(ip) {
					continue
				}
				conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
			}
			return nil, BYOKProviderUnavailable
		},
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, ServerName: hostname},
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 25 * time.Second, DisableKeepAlives: true,
	}
}

func RunWorkbenchAssistant(ctx context.Context, transport http.RoundTripper, target WorkbenchBYOKTarget, credential string, approved WorkbenchBYOKRequest, audit func(string, string, []string)) (string, error) {
	completion, err := requestWorkbenchBYOK(ctx, transport, target, credential, approved, true, audit)
	return completion.text, err
}

// RunWorkbenchConversationTitle sends one bounded, tool-free title request.
func RunWorkbenchConversationTitle(ctx context.Context, transport http.RoundTripper, target WorkbenchBYOKTarget, credential, instruction, excerpt string, check func(context.Context) bool, reserve WorkbenchUsageReservation) (string, error) {
	if len(excerpt) == 0 || len(excerpt) > 512 || check == nil {
		return "", BYOKEgressDenied
	}
	completion, err := requestWorkbenchBYOK(ctx, transport, target, credential, WorkbenchBYOKRequest{
		Messages: []WorkbenchBYOKMessage{{Role: "system", Content: instruction}, {Role: "user", Content: excerpt}},
		Check:    check, maxTokens: 64, ReserveUsage: reserve,
	}, true, nil)
	return completion.text, err
}

func requestWorkbenchBYOK(ctx context.Context, transport http.RoundTripper, target WorkbenchBYOKTarget, credential string, approved WorkbenchBYOKRequest, assistant bool, assistantAudit func(string, string, []string)) (workbenchBYOKCompletion, error) {
	var empty workbenchBYOKCompletion
	if target.base.Host == "" {
		return empty, BYOKEgressDenied
	}
	productionTransport := transport == nil
	if productionTransport {
		transport = workbenchBYOKTransport(target)
	}
	client := http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	settings := target.settings
	maxTokens := 256
	if assistant {
		maxTokens = 1024
	}
	if approved.maxTokens > 0 {
		maxTokens = approved.maxTokens
	}
	messages := make([]workbenchWireMessage, 0, len(approved.Messages)+8)
	for _, message := range approved.Messages {
		messages = append(messages, workbenchWireMessage{Role: message.Role, Content: message.Content})
	}
	var tools []workbenchWireTool
	rounds := 1
	if assistant && approved.ToolHandler != nil && len(approved.Tools) > 0 {
		rounds = 4
		for _, tool := range approved.Tools {
			tools = append(tools, workbenchAssistantToolSchema(tool))
		}
	}
	var disclosed []string
	for round := 0; round < rounds; round++ {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		if assistant && approved.Check != nil && !approved.Check(ctx) {
			return empty, BYOKEgressDenied
		}
		bodyFields := map[string]any{"model": settings.Model, "messages": messages, "stream": true, settings.TokenLimitField: maxTokens}
		allowTools := len(tools) > 0 && round < rounds-1
		if len(tools) > 0 {
			bodyFields["tools"], bodyFields["tool_choice"] = tools, "none"
			if allowTools {
				bodyFields["tool_choice"] = "auto"
			}
		}
		if settings.Provider == "deepseek" && target.base.Host == "api.deepseek.com" {
			bodyFields["reasoning_effort"] = "none"
		}
		parsed, err := runWorkbenchBYOKRound(ctx, client, target, credential, bodyFields, approved, assistantAudit, disclosed, assistant, allowTools, productionTransport)
		if err != nil || !assistant {
			return parsed, err
		}
		if len(parsed.toolCalls) == 0 {
			return parsed, nil
		}
		for _, call := range parsed.toolCalls {
			if !workbenchAssistantToolAllowed(approved.Tools, call.Function.Name) {
				return empty, BYOKInvalidResponse
			}
		}
		if len(disclosed) == 0 {
			disclosed = []string{"messages[].tool_calls", "messages[].tool_call_id"}
		}
		messages = append(messages, workbenchWireMessage{Role: "assistant", Content: parsed.text, ToolCalls: parsed.toolCalls})
		for _, call := range parsed.toolCalls {
			if err := ctx.Err(); err != nil {
				return empty, err
			}
			result, fields, err := approved.ToolHandler(ctx, call.Function.Name, json.RawMessage(call.Function.Arguments))
			if err != nil || len(result) > WorkbenchBYOKMaxToolResult || !json.Valid(result) {
				result = json.RawMessage(`{"error":"tool_unavailable"}`)
			} else {
				for _, field := range fields {
					if !slices.Contains(disclosed, field) {
						disclosed = append(disclosed, field)
					}
				}
			}
			messages = append(messages, workbenchWireMessage{Role: "tool", Content: string(result), ToolCallID: call.ID})
		}
	}
	return empty, BYOKInvalidResponse
}

func runWorkbenchBYOKRound(ctx context.Context, client http.Client, target WorkbenchBYOKTarget, credential string, fields map[string]any, approved WorkbenchBYOKRequest, audit func(string, string, []string), disclosed []string, assistant, allowTools, productionTransport bool) (parsed workbenchBYOKCompletion, err error) {
	dispatch := "not_sent"
	if approved.ReserveUsage != nil {
		finish, reserveErr := approved.ReserveUsage(ctx, target.settings.Provider, target.settings.Model)
		if reserveErr != nil {
			return parsed, reserveErr
		}
		defer func() {
			usage := common.WorkbenchProviderUsage{Dispatch: dispatch, Outcome: "success"}
			if err != nil {
				usage.Outcome = "failed"
				if errors.Is(ctx.Err(), context.Canceled) {
					usage.Outcome = "cancelled"
				}
			}
			if dispatch == "confirmed" {
				usage.Input, usage.Output = parsed.inputTokens, parsed.outputTokens
			}
			finish(usage)
		}()
	}
	body, err := postWorkbenchBYOK(ctx, client, target, credential, fields, approved.Sending, audit, disclosed, &dispatch, productionTransport, approved.ReserveUsage != nil)
	if err != nil {
		return parsed, err
	}
	return parseWorkbenchBYOKResponse(body, assistant, allowTools)
}

// postWorkbenchBYOK performs one bounded upstream request. The trace fires the
// audit and sending callbacks on the first successfully written request.
func postWorkbenchBYOK(ctx context.Context, client http.Client, target WorkbenchBYOKTarget, credential string, bodyFields map[string]any, sending func(bool), audit func(string, string, []string), extra []string, dispatch *string, productionTransport, metered bool) ([]byte, error) {
	settings := target.settings
	payload, err := json.Marshal(bodyFields)
	if err != nil {
		return nil, BYOKEgressDenied
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.base.String()+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, BYOKEgressDenied
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	var wrote, connected atomic.Bool
	if sending != nil || audit != nil || metered {
		// Trace is invoked on a transport goroutine in some HTTP versions.
		// Serialize completion with that callback so a late event cannot
		// leave the UI displaying an already completed request.
		var mu sync.Mutex
		started, ended := false, false
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
			GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
			WroteRequest: func(info httptrace.WroteRequestInfo) {
				mu.Lock()
				defer mu.Unlock()
				if !ended && !started && info.Err == nil {
					started = true
					wrote.Store(true)
					if audit != nil {
						fields := slices.Sorted(maps.Keys(bodyFields))
						fields = append(fields, "messages[].role", "messages[].content")
						audit(settings.Provider, target.base.Hostname(), append(fields, extra...))
					}
					if sending != nil {
						sending(true)
					}
				}
			},
		}))
		defer func() {
			mu.Lock()
			defer mu.Unlock()
			ended = true
			if started && sending != nil {
				sending(false)
			}
		}()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if res != nil || wrote.Load() {
		*dispatch = "confirmed"
	} else if connected.Load() || !productionTransport {
		// Once a connection was obtained, a failed or partial write may
		// have reached the provider. Injected transports can omit traces.
		*dispatch = "unknown"
	}
	if err != nil {
		return nil, BYOKProviderUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, BYOKCredentialInvalid
	case http.StatusOK:
		if media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type")); err != nil || media != "text/event-stream" {
			return nil, BYOKInvalidResponse
		}
	default:
		return nil, BYOKProviderRejected
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, workbenchBYOKMaxResponse+1))
	if err != nil || len(body) > workbenchBYOKMaxResponse {
		return nil, BYOKInvalidResponse
	}
	return body, nil
}

func workbenchBYOKErrorCode(err error) WorkbenchBYOKError {
	var code WorkbenchBYOKError
	if errors.As(err, &code) {
		return code
	}
	return BYOKRuntimeUnavailable
}
