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
	"time"
)

const workbenchBYOKMaxResponse = 128 << 10

type WorkbenchBYOKMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type WorkbenchBYOKRequest struct {
	Messages []WorkbenchBYOKMessage
	Check    func(context.Context) bool
	Sending  func(bool)
}

type WorkbenchBYOKError string

func (e WorkbenchBYOKError) Error() string { return string(e) }

const (
	BYOKCredentialInvalid   WorkbenchBYOKError = "credential_invalid"
	BYOKProviderUnavailable WorkbenchBYOKError = "provider_unavailable"
	BYOKProviderRejected    WorkbenchBYOKError = "provider_rejected"
	BYOKEgressDenied        WorkbenchBYOKError = "egress_denied"
	BYOKRuntimeUnavailable  WorkbenchBYOKError = "runtime_unavailable"
	BYOKInvalidResponse     WorkbenchBYOKError = "invalid_response"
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
	if approved.Check != nil && !approved.Check(ctx) {
		return "", BYOKEgressDenied
	}
	completion, err := requestWorkbenchBYOK(ctx, transport, target, credential, approved.Messages, approved.Sending, true, audit)
	return completion.text, err
}

func requestWorkbenchBYOK(ctx context.Context, transport http.RoundTripper, target WorkbenchBYOKTarget, credential string, approved []WorkbenchBYOKMessage, sending func(bool), assistant bool, assistantAudit func(string, string, []string)) (workbenchBYOKCompletion, error) {
	var empty workbenchBYOKCompletion
	if target.base.Host == "" {
		return empty, BYOKEgressDenied
	}
	if transport == nil {
		transport = workbenchBYOKTransport(target)
	}
	client := http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	settings := target.settings
	bodyFields := map[string]any{"model": settings.Model, "messages": approved, "stream": true, settings.TokenLimitField: 256}
	if assistant {
		bodyFields[settings.TokenLimitField] = 1024
	}
	if settings.Provider == "deepseek" && target.base.Host == "api.deepseek.com" {
		bodyFields["reasoning_effort"] = "none"
	}
	payload, err := json.Marshal(bodyFields)
	if err != nil {
		return empty, BYOKEgressDenied
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.base.String()+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return empty, BYOKEgressDenied
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if sending != nil || assistantAudit != nil {
		// Trace is invoked on a transport goroutine in some HTTP versions.
		// Serialize completion with that callback so a late event cannot
		// leave the UI displaying an already completed request.
		var mu sync.Mutex
		started, ended := false, false
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
			WroteRequest: func(info httptrace.WroteRequestInfo) {
				mu.Lock()
				defer mu.Unlock()
				if !ended && !started && info.Err == nil {
					started = true
					if assistantAudit != nil {
						fields := slices.Sorted(maps.Keys(bodyFields))
						assistantAudit(settings.Provider, target.base.Hostname(), append(fields, "messages[].role", "messages[].content"))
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
		return empty, err
	}
	res, err := client.Do(req)
	if err != nil {
		return empty, BYOKProviderUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return empty, BYOKCredentialInvalid
	case http.StatusOK:
		if media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type")); err != nil || media != "text/event-stream" {
			return empty, BYOKInvalidResponse
		}
	default:
		return empty, BYOKProviderRejected
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, workbenchBYOKMaxResponse+1))
	if err != nil || len(body) > workbenchBYOKMaxResponse {
		return empty, BYOKInvalidResponse
	}
	if assistant {
		return parseWorkbenchBYOKStreamWithStop(body, true)
	}
	return parseWorkbenchBYOKStream(body)
}

func workbenchBYOKErrorCode(err error) WorkbenchBYOKError {
	var code WorkbenchBYOKError
	if errors.As(err, &code) {
		return code
	}
	return BYOKRuntimeUnavailable
}
