package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const (
	WorkbenchBYOKEndpoint    = "https://api.deepseek.com"
	WorkbenchBYOKModel       = "deepseek-flash"
	workbenchBYOKMaxResponse = 128 << 10
)

// WorkbenchBYOKEndpointConfig accepts only the reviewed DeepSeek target and
// canonicalizes its root URL. No caller-supplied headers or URL parts survive.
func WorkbenchBYOKEndpointConfig(endpoint, model string) bool {
	switch endpoint {
	case WorkbenchBYOKEndpoint, WorkbenchBYOKEndpoint + "/", WorkbenchBYOKEndpoint + "/v1", WorkbenchBYOKEndpoint + "/v1/":
		return model == WorkbenchBYOKModel
	default:
		return false
	}
}

type WorkbenchBYOKMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type WorkbenchBYOKRequest struct {
	Messages []WorkbenchBYOKMessage
	Check    func(context.Context) bool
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

func workbenchBYOKTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if addr != "api.deepseek.com:443" {
				return nil, BYOKEgressDenied
			}
			addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", "api.deepseek.com")
			if err != nil {
				return nil, err
			}
			for _, ip := range addrs {
				ip = ip.Unmap()
				if !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
					continue
				}
				conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), "443"))
				if err == nil {
					return conn, nil
				}
			}
			return nil, BYOKProviderUnavailable
		},
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 25 * time.Second, DisableKeepAlives: true,
	}
}

func requestWorkbenchBYOK(ctx context.Context, transport http.RoundTripper, credential string, approved []WorkbenchBYOKMessage) ([]byte, error) {
	if transport == nil {
		transport = workbenchBYOKTransport()
	}
	client := http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	payload, err := json.Marshal(struct {
		Model           string                 `json:"model"`
		Messages        []WorkbenchBYOKMessage `json:"messages"`
		Stream          bool                   `json:"stream"`
		MaxTokens       int                    `json:"max_tokens"`
		ReasoningEffort string                 `json:"reasoning_effort"`
	}{WorkbenchBYOKModel, approved, true, 256, "none"})
	if err != nil {
		return nil, BYOKEgressDenied
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, WorkbenchBYOKEndpoint+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, BYOKEgressDenied
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	res, err := client.Do(req)
	if err != nil {
		return nil, BYOKProviderUnavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, BYOKCredentialInvalid
	case http.StatusOK:
		if !strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream") {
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
