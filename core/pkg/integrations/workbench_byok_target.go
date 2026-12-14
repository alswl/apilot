package integrations

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/alswl/apilot/core/pkg/common"
)

var (
	byokProviderID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	byokDNSLabel   = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

type WorkbenchBYOKTarget struct {
	base     url.URL
	settings common.WorkbenchBYOKConfigRecord
}

// ParseWorkbenchBYOKTarget fixes the origin, base path and compatibility profile
// before a credential is stored or a connection is opened.
func ParseWorkbenchBYOKTarget(provider, endpoint, model, tokenLimitField string) (WorkbenchBYOKTarget, error) {
	var empty WorkbenchBYOKTarget
	if len(model) == 0 || len(model) > 128 || strings.ContainsFunc(model, func(r rune) bool { return !unicode.IsPrint(r) || unicode.IsSpace(r) }) {
		return empty, errors.New("provide a nonempty model ID without whitespace")
	}
	if len(endpoint) > 512 || strings.ContainsAny(endpoint, "?#\\") {
		return empty, errors.New("provide an HTTPS base URL without query, fragment or backslash")
	}
	base, err := url.Parse(endpoint)
	if err != nil || !strings.EqualFold(base.Scheme, "https") || base.Host == "" || base.User != nil || base.Opaque != "" {
		return empty, errors.New("provide an absolute HTTPS base URL without user information")
	}
	host := strings.TrimSuffix(strings.ToLower(base.Hostname()), ".")
	port := base.Port()
	if strings.HasSuffix(base.Host, ":") {
		return empty, errors.New("invalid HTTPS port")
	}
	if port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return empty, errors.New("invalid HTTPS port")
		}
		port = strconv.FormatUint(number, 10)
		if port == "443" {
			port = ""
		}
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Zone() != "" || !workbenchBYOKPublicIP(addr) {
			return empty, errors.New("Provider origin must use a public network address")
		}
		host = addr.String()
	} else {
		if strings.HasPrefix(base.Host, "[") || len(host) > 253 {
			return empty, errors.New("invalid Provider hostname")
		}
		for _, label := range strings.Split(host, ".") {
			if !byokDNSLabel.MatchString(label) {
				return empty, errors.New("invalid Provider hostname")
			}
		}
		if host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return empty, errors.New("Provider origin must use a public network address")
		}
	}
	base.Scheme, base.Host = "https", host
	if port != "" {
		base.Host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		base.Host = "[" + host + "]"
	}
	escaped := strings.ToLower(base.EscapedPath())
	if strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") || strings.Contains(base.Path, "//") ||
		strings.ContainsFunc(base.Path, unicode.IsControl) {
		return empty, errors.New("invalid Provider base path")
	}
	for _, segment := range strings.Split(base.Path, "/") {
		if segment == "." || segment == ".." {
			return empty, errors.New("Provider base path cannot contain dot segments")
		}
	}
	base.Path, base.RawPath = strings.TrimRight(base.Path, "/"), ""
	if strings.HasSuffix(base.Path, "/chat/completions") {
		return empty, errors.New("provide a base URL before /chat/completions")
	}
	if provider == "" {
		switch base.Host {
		case "api.deepseek.com":
			provider = "deepseek"
		case "api.openai.com":
			provider = "openai"
		default:
			provider = "openai_compatible"
		}
	}
	if !byokProviderID.MatchString(provider) {
		return empty, errors.New("provide a lowercase Provider identifier")
	}
	if base.Path == "" && provider == "openai" && base.Host == "api.openai.com" {
		base.Path = "/v1"
	}
	if tokenLimitField == "" {
		tokenLimitField = "max_tokens"
		if provider == "openai" && base.Host == "api.openai.com" {
			tokenLimitField = "max_completion_tokens"
		}
	}
	if tokenLimitField != "max_tokens" && tokenLimitField != "max_completion_tokens" {
		return empty, errors.New("use max_tokens or max_completion_tokens as the token limit field")
	}
	if len(base.String()) > 512 {
		return empty, errors.New("Provider base URL is too long")
	}
	return WorkbenchBYOKTarget{base: *base, settings: common.WorkbenchBYOKConfigRecord{
		Provider: provider, Endpoint: base.String(), Model: model, TokenLimitField: tokenLimitField,
	}}, nil
}

func (target WorkbenchBYOKTarget) Config() common.WorkbenchBYOKConfigRecord {
	return target.settings
}

func workbenchBYOKPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	if ip.Is6() {
		// Require global IPv6 and exclude address transition mechanisms that
		// can embed an IPv4 destination outside this check.
		return netip.MustParsePrefix("2000::/3").Contains(ip) &&
			!netip.MustParsePrefix("2002::/16").Contains(ip) &&
			!netip.MustParsePrefix("2001::/32").Contains(ip)
	}
	first := ip.As4()[0]
	return first != 0 && first < 224 && !netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}
