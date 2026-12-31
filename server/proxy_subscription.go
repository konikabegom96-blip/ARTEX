package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/Autumn-27/artex/db"
)

// --- proxy subscription import ---
//
// Operators can save one HTTP/HTTPS subscription URL. A manual import or the
// opt-in background refresh fetches it from the panel, parses only proxy
// schemes this panel can actually use (http, https and socks5), and adds the
// new addresses through the same sealed, normalized proxy-pool store as manual
// entries. Import is additive: it never edits, disables or deletes existing
// entries, so a provider removing a line cannot silently change the active
// proxy. The feed is untrusted data; no byte of the feed is executed, and
// labels are display text only.

const (
	settingProxySubscriptionURL         = "proxy_subscription_url"
	settingProxySubscriptionAutoRefresh = "proxy_subscription_auto_refresh"
	settingProxySubscriptionStatus      = "proxy_subscription_status"

	proxySubscriptionMaxBytes        = 1 << 20
	proxySubscriptionMaxLines        = 5000
	proxySubscriptionMaxLineLen      = 8192
	proxySubscriptionMaxYAMLNodes    = 50000
	proxySubscriptionFetchTimeout    = 20 * time.Second
	proxySubscriptionRefreshInterval = 6 * time.Hour
)

type proxySubscriptionRequestError struct {
	status  int
	message string
}

func (e *proxySubscriptionRequestError) Error() string { return e.message }

func subscriptionRequestError(status int, message string) error {
	return &proxySubscriptionRequestError{status: status, message: message}
}

func proxySubscriptionPublicError(err error) (int, string) {
	var requestErr *proxySubscriptionRequestError
	if errors.As(err, &requestErr) {
		return requestErr.status, requestErr.message
	}
	return http.StatusInternalServerError, "the subscription could not be imported"
}

type proxySubscriptionEntry struct {
	Label   string
	Address string
}

type proxySubscriptionParsed struct {
	Entries     []proxySubscriptionEntry
	Unsupported int
	Invalid     int
	Duplicates  int
	seen        map[string]struct{}
}

type proxySubscriptionImportResult struct {
	Added       int `json:"added"`
	Existing    int `json:"existing"`
	Limited     int `json:"limited"`
	Updated     int `json:"updated"`
	Disabled    int `json:"disabled"`
	KeptActive  int `json:"kept_active"`
	Unsupported int `json:"unsupported"`
	Invalid     int `json:"invalid"`
	Duplicates  int `json:"duplicates"`
}

// proxySubscriptionStatus is the non-secret result of the latest completed
// refresh attempt. Error and trigger are fixed values suitable for the UI.
type proxySubscriptionStatus struct {
	LastAttemptAt time.Time                      `json:"last_attempt_at"`
	LastSuccessAt *time.Time                     `json:"last_success_at,omitempty"`
	OK            bool                           `json:"ok"`
	Trigger       string                         `json:"trigger"` // manual | automatic
	Error         string                         `json:"error,omitempty"`
	Result        *proxySubscriptionImportResult `json:"result,omitempty"`
}

var (
	errProxySubscriptionURL          = errors.New("the proxy subscription URL must be an http:// or https:// URL without a fragment, at most 4096 bytes")
	errProxySubscriptionEmpty        = errors.New("the subscription response is empty")
	errProxySubscriptionTooLarge     = errors.New("the subscription response exceeds 1 MiB")
	errProxySubscriptionTooManyLines = errors.New("the subscription contains too many lines")
	errProxySubscriptionTooComplex   = errors.New("the subscription contains too many YAML nodes or aliases")
	errProxySubscriptionBadYAML      = errors.New("the subscription YAML could not be parsed")
)

// validateProxySubscriptionURL checks the operator-facing setting without
// touching the network. DNS names are resolved and checked against public
// addresses only at fetch time.
func validateProxySubscriptionURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 4096 || strings.ContainsRune(raw, 0) {
		return nil, errProxySubscriptionURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Fragment != "" || u.RawFragment != "" {
		return nil, errProxySubscriptionURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errProxySubscriptionURL
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, errProxySubscriptionURL
		}
	}
	return u, nil
}

// fetchProxySubscription requests a saved URL through the shared public-URL
// guard. It deliberately ignores environment HTTP_PROXY settings and the
// panel's global proxy: the feed is fetched by the panel itself, before any
// imported proxy can be used. Redirects are validated by the same guard. All
// errors returned here carry fixed text, never the URL, resolved IP or body.
func (s *Server) fetchProxySubscription(ctx context.Context, rawURL string) ([]byte, error) {
	guard := newProxySubscriptionURLGuard(s)
	target, err := guard.validateURL(ctx, rawURL, "subscription")
	if err != nil {
		return nil, subscriptionRequestError(http.StatusUnprocessableEntity, "the subscription URL is not allowed")
	}
	fetchCtx, cancel := context.WithTimeout(ctx, proxySubscriptionFetchTimeout)
	defer cancel()
	transport := s.modelTransport(guard, nil)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: guard.CheckRedirect}
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, subscriptionRequestError(http.StatusUnprocessableEntity, "the subscription URL is not allowed")
	}
	req.Header.Set("Accept", "text/plain, application/octet-stream;q=0.9, application/x-yaml;q=0.8, application/json;q=0.7")
	req.Header.Set("User-Agent", "ARTEX-proxy-subscription/1")
	resp, err := client.Do(req)
	if err != nil {
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			return nil, subscriptionRequestError(http.StatusServiceUnavailable, "the subscription import was cancelled")
		case errors.Is(err, context.DeadlineExceeded) || errors.Is(fetchCtx.Err(), context.DeadlineExceeded):
			return nil, subscriptionRequestError(http.StatusBadGateway, "the subscription request timed out")
		default:
			return nil, subscriptionRequestError(http.StatusBadGateway, "the subscription URL could not be fetched")
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, subscriptionRequestError(http.StatusBadGateway, fmt.Sprintf("the subscription URL returned HTTP %d", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, proxySubscriptionMaxBytes+1))
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, subscriptionRequestError(http.StatusServiceUnavailable, "the subscription import was cancelled")
		}
		return nil, subscriptionRequestError(http.StatusBadGateway, "the subscription response could not be read")
	}
	if len(data) > proxySubscriptionMaxBytes {
		return nil, subscriptionRequestError(http.StatusRequestEntityTooLarge, errProxySubscriptionTooLarge.Error())
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, subscriptionRequestError(http.StatusServiceUnavailable, "the subscription import was cancelled")
	}
	return data, nil
}

func (s *Server) importProxySubscription(ctx context.Context, trigger string, commit func() bool) (result proxySubscriptionImportResult, err error) {
	rawURL, ok, err := s.m.pg.GetSetting(settingProxySubscriptionURL)
	if err != nil {
		return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusInternalServerError, "the subscription URL could not be read")
	}
	if !ok || strings.TrimSpace(rawURL) == "" {
		return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusConflict, "no proxy subscription URL is configured")
	}
	if _, err := validateProxySubscriptionURL(rawURL); err != nil {
		return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusUnprocessableEntity, "the saved subscription URL is not valid")
	}
	recordStatus := true
	// From here on this is a refresh attempt. A URL change or an explicit
	// disable during the fetch is an aborted attempt, not a feed failure, so
	// those paths clear recordStatus before returning.
	defer func() {
		if recordStatus && !(ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled)) {
			s.recordProxySubscriptionStatus(trigger, result, err)
		}
	}()
	body, err := s.fetchProxySubscription(ctx, rawURL)
	if err != nil {
		return proxySubscriptionImportResult{}, err
	}
	parsed, err := parseProxySubscription(body)
	if err != nil {
		switch {
		case errors.Is(err, errProxySubscriptionTooManyLines), errors.Is(err, errProxySubscriptionTooComplex), errors.Is(err, errProxySubscriptionBadYAML):
			return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusUnprocessableEntity, err.Error())
		default:
			return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusUnprocessableEntity, "the subscription could not be parsed")
		}
	}
	// The operator may have cleared or replaced the subscription while the
	// feed was being fetched. Discard this pass instead of adding entries from
	// a source that is no longer configured.
	latestURL, stillSet, err := s.m.pg.GetSetting(settingProxySubscriptionURL)
	if err != nil {
		return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusInternalServerError, "the subscription URL could not be read")
	}
	if !stillSet || strings.TrimSpace(latestURL) != strings.TrimSpace(rawURL) {
		recordStatus = false
		return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusConflict, "the subscription URL changed during the import; nothing was imported")
	}
	if commit != nil && !commit() {
		recordStatus = false
		return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusConflict, "automatic subscription refresh was disabled during the import; nothing was imported")
	}
	result = proxySubscriptionImportResult{
		Unsupported: parsed.Unsupported,
		Invalid:     parsed.Invalid,
		Duplicates:  parsed.Duplicates,
	}
	if len(parsed.Entries) == 0 {
		return result, subscriptionRequestError(http.StatusUnprocessableEntity, "the subscription contained no supported HTTP/HTTPS/SOCKS5 proxies; nothing was changed")
	}
	batch := make([]db.ProxyPoolImportEntry, len(parsed.Entries))
	for i, entry := range parsed.Entries {
		batch[i] = db.ProxyPoolImportEntry{Label: entry.Label, Address: entry.Address}
	}
	stats, err := s.importProxyPoolSubscriptionEntries(batch)
	if err != nil {
		return proxySubscriptionImportResult{}, subscriptionRequestError(http.StatusInternalServerError, "the subscription entries could not be imported")
	}
	result.Added, result.Existing, result.Limited = stats.Added, stats.Existing, stats.Limited
	result.Updated, result.Disabled, result.KeptActive = stats.Updated, stats.Disabled, stats.KeptActive
	return result, nil
}

func (s *Server) importProxyPoolSubscriptionEntries(entries []db.ProxyPoolImportEntry) (db.ProxyPoolImportStats, error) {
	if s.proxySubscriptionImporter != nil {
		return s.proxySubscriptionImporter(entries)
	}
	return s.m.pg.SyncSubscriptionProxyPool(entries)
}

func loadProxySubscriptionStatus(pg *db.DB) *proxySubscriptionStatus {
	raw, ok, err := pg.GetSetting(settingProxySubscriptionStatus)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var status proxySubscriptionStatus
	if json.Unmarshal([]byte(raw), &status) != nil {
		return nil
	}
	return &status
}

func (s *Server) recordProxySubscriptionStatus(trigger string, result proxySubscriptionImportResult, cause error) {
	now := time.Now().UTC()
	status := proxySubscriptionStatus{LastAttemptAt: now, Trigger: trigger}
	if previous := loadProxySubscriptionStatus(s.m.pg); previous != nil && previous.LastSuccessAt != nil {
		last := *previous.LastSuccessAt
		status.LastSuccessAt = &last
	}
	if cause != nil {
		_, status.Error = proxySubscriptionPublicError(cause)
	} else {
		status.OK = true
		status.LastSuccessAt = &now
		status.Result = &result
	}
	raw, err := json.Marshal(status)
	if err != nil {
		log.Printf("[proxy-subscription] refresh status could not be encoded")
		return
	}
	if err := s.m.pg.SetSetting(settingProxySubscriptionStatus, string(raw)); err != nil {
		log.Printf("[proxy-subscription] refresh status could not be saved")
	}
}

func (s *Server) proxyPoolImportSubscription(w http.ResponseWriter, r *http.Request) {
	if s.pg(w) == nil {
		return
	}
	if !s.proxySubscriptionImportMu.TryLock() {
		writeErr(w, http.StatusConflict, "a proxy subscription import is already running")
		return
	}
	defer s.proxySubscriptionImportMu.Unlock()
	result, err := s.importProxySubscription(r.Context(), "manual", nil)
	if err != nil {
		status, message := proxySubscriptionPublicError(err)
		writeErr(w, status, message)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}

// autoRefreshProxySubscription is one background pass. It does nothing unless
// the operator enabled the switch and a URL is saved; a manual import and a
// background pass never run together. The first scheduled pass runs one
// interval after startup; the manual Refresh button is always available.
func (s *Server) autoRefreshProxySubscription(ctx context.Context) {
	if s == nil || s.m == nil || s.m.pg == nil || !s.m.pg.GetBool(settingProxySubscriptionAutoRefresh, false) {
		return
	}
	rawURL, ok, err := s.m.pg.GetSetting(settingProxySubscriptionURL)
	if err != nil || !ok || strings.TrimSpace(rawURL) == "" {
		return
	}
	if !s.proxySubscriptionImportMu.TryLock() {
		return
	}
	defer s.proxySubscriptionImportMu.Unlock()
	result, err := s.importProxySubscription(ctx, "automatic", func() bool {
		return s.m.pg.GetBool(settingProxySubscriptionAutoRefresh, false)
	})
	if err != nil {
		if ctx.Err() == nil {
			_, message := proxySubscriptionPublicError(err)
			log.Printf("[proxy-subscription] automatic refresh failed: %s", message)
		}
		return
	}
	log.Printf("[proxy-subscription] automatic refresh: added=%d existing=%d updated=%d disabled=%d kept_active=%d limited=%d unsupported=%d invalid=%d",
		result.Added, result.Existing, result.Updated, result.Disabled, result.KeptActive, result.Limited, result.Unsupported, result.Invalid)
}

func (s *Server) runProxySubscriptionRefresh(ctx context.Context) {
	if s == nil || s.m == nil || s.m.pg == nil {
		return
	}
	ticker := time.NewTicker(proxySubscriptionRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.autoRefreshProxySubscription(ctx)
		}
	}
}

func parseProxySubscription(raw []byte) (proxySubscriptionParsed, error) {
	payload := strings.TrimSpace(strings.TrimPrefix(string(raw), "\uFEFF"))
	if payload == "" {
		return proxySubscriptionParsed{}, errProxySubscriptionEmpty
	}
	if !strings.Contains(payload, "://") {
		if decoded, ok := decodeProxySubscriptionBase64(payload); ok {
			payload = decoded
		}
	}
	if parsed, handled, err := parseProxySubscriptionYAML(payload); handled || err != nil {
		return parsed, err
	}
	return parseProxySubscriptionLines(payload)
}

func decodeProxySubscriptionBase64(payload string) (string, bool) {
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, payload)
	if compact == "" {
		return "", false
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding,
	} {
		decoded, err := enc.DecodeString(compact)
		if err != nil || len(decoded) == 0 {
			continue
		}
		text := strings.TrimSpace(strings.TrimPrefix(string(decoded), "\uFEFF"))
		if strings.Contains(text, "://") || strings.Contains(text, "proxies:") {
			return text, true
		}
	}
	return "", false
}

func parseProxySubscriptionLines(payload string) (proxySubscriptionParsed, error) {
	var out proxySubscriptionParsed
	lines := strings.Split(payload, "\n")
	if len(lines) > proxySubscriptionMaxLines {
		return out, errProxySubscriptionTooManyLines
	}
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if len(line) > proxySubscriptionMaxLineLen {
			out.Invalid++
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Scheme == "" {
			out.Invalid++
			continue
		}
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" && scheme != "socks5" {
			out.Unsupported++
			continue
		}
		label := u.Fragment
		u.Scheme = scheme
		u.Fragment = ""
		u.RawFragment = ""
		address, err := db.NormalizeProxyAddress(u.String())
		if err != nil {
			out.Invalid++
			continue
		}
		out.add(address, label)
	}
	return out, nil
}

func (p *proxySubscriptionParsed) add(address, label string) {
	if p.seen == nil {
		p.seen = make(map[string]struct{})
	}
	if _, exists := p.seen[address]; exists {
		p.Duplicates++
		return
	}
	p.seen[address] = struct{}{}
	ordinal := len(p.Entries) + 1
	p.Entries = append(p.Entries, proxySubscriptionEntry{
		Label:   subscriptionProxyLabel(label, ordinal),
		Address: address,
	})
}

func subscriptionProxyLabel(raw string, ordinal int) string {
	raw = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, raw)
	raw = strings.Join(strings.Fields(raw), " ")
	if utf8.RuneCountInString(raw) > db.MaxProxyPoolLabelRunes {
		raw = string([]rune(raw)[:db.MaxProxyPoolLabelRunes])
	}
	if raw == "" {
		return fmt.Sprintf("Subscription %d", ordinal)
	}
	return raw
}

type yamlProxyFields map[string]*yaml.Node

func yamlMappingFields(node *yaml.Node) (yamlProxyFields, error) {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, errors.New("not a mapping")
	}
	fields := make(yamlProxyFields, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Kind != yaml.ScalarNode {
			return nil, errors.New("non-scalar mapping key")
		}
		if _, exists := fields[key.Value]; exists {
			return nil, errors.New("duplicate mapping key")
		}
		fields[key.Value] = value
	}
	return fields, nil
}

func subscriptionYAMLScalar(fields yamlProxyFields, key string) (string, bool, error) {
	node, ok := fields[key]
	if !ok || node == nil {
		return "", false, nil
	}
	if node.Kind != yaml.ScalarNode {
		return "", true, errors.New("non-scalar field")
	}
	return node.Value, true, nil
}

func subscriptionYAMLBool(fields yamlProxyFields, key string) (bool, error) {
	raw, ok, err := subscriptionYAMLScalar(fields, key)
	if err != nil || !ok || raw == "" {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "yes", "on", "1":
		return true, nil
	case "false", "no", "off", "0":
		return false, nil
	default:
		return false, errors.New("invalid boolean")
	}
}

func parseProxySubscriptionYAML(payload string) (proxySubscriptionParsed, bool, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(payload), &doc); err != nil {
		if strings.HasPrefix(strings.TrimSpace(payload), "proxies:") {
			return proxySubscriptionParsed{}, true, errProxySubscriptionBadYAML
		}
		return proxySubscriptionParsed{}, false, nil
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return proxySubscriptionParsed{}, false, nil
	}
	if err := validateSubscriptionYAMLTree(&doc); err != nil {
		return proxySubscriptionParsed{}, true, err
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return proxySubscriptionParsed{}, false, nil
	}
	top, err := yamlMappingFields(root)
	if err != nil {
		return proxySubscriptionParsed{}, true, errProxySubscriptionBadYAML
	}
	proxies, ok := top["proxies"]
	if !ok || proxies == nil || proxies.Kind != yaml.SequenceNode {
		return proxySubscriptionParsed{}, false, nil
	}
	if len(proxies.Content) > proxySubscriptionMaxLines {
		return proxySubscriptionParsed{}, true, errProxySubscriptionTooManyLines
	}
	var out proxySubscriptionParsed
	for _, item := range proxies.Content {
		fields, err := yamlMappingFields(item)
		if err != nil {
			out.Invalid++
			continue
		}
		proxyType, ok, err := subscriptionYAMLScalar(fields, "type")
		if err != nil || !ok || strings.TrimSpace(proxyType) == "" {
			out.Invalid++
			continue
		}
		tls, err := subscriptionYAMLBool(fields, "tls")
		if err != nil {
			out.Invalid++
			continue
		}
		var scheme string
		switch strings.ToLower(strings.TrimSpace(proxyType)) {
		case "http":
			if tls {
				scheme = "https"
			} else {
				scheme = "http"
			}
		case "https":
			scheme = "https"
		case "socks5":
			if tls {
				out.Unsupported++
				continue
			}
			scheme = "socks5"
		default:
			out.Unsupported++
			continue
		}
		server, ok, err := subscriptionYAMLScalar(fields, "server")
		if err != nil || !ok {
			out.Invalid++
			continue
		}
		server = strings.TrimSpace(server)
		if strings.HasPrefix(server, "[") && strings.HasSuffix(server, "]") {
			server = strings.TrimSuffix(strings.TrimPrefix(server, "["), "]")
		}
		portRaw, ok, err := subscriptionYAMLScalar(fields, "port")
		if err != nil || !ok {
			out.Invalid++
			continue
		}
		port, err := strconv.Atoi(strings.TrimSpace(portRaw))
		if err != nil || port < 1 || port > 65535 || server == "" || strings.ContainsAny(server, "/?#@ \t\r\n") {
			out.Invalid++
			continue
		}
		username, _, err := subscriptionYAMLScalar(fields, "username")
		if err != nil {
			out.Invalid++
			continue
		}
		password, _, err := subscriptionYAMLScalar(fields, "password")
		if err != nil {
			out.Invalid++
			continue
		}
		u := url.URL{Scheme: scheme, Host: net.JoinHostPort(server, strconv.Itoa(port))}
		if username != "" || password != "" {
			u.User = url.UserPassword(username, password)
		}
		address, err := db.NormalizeProxyAddress(u.String())
		if err != nil {
			out.Invalid++
			continue
		}
		name, _, err := subscriptionYAMLScalar(fields, "name")
		if err != nil {
			out.Invalid++
			continue
		}
		out.add(address, name)
	}
	return out, true, nil
}

func validateSubscriptionYAMLTree(root *yaml.Node) error {
	stack := []*yaml.Node{root}
	count := 0
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		count++
		if count > proxySubscriptionMaxYAMLNodes {
			return errProxySubscriptionTooComplex
		}
		if node.Kind == yaml.AliasNode {
			return errProxySubscriptionTooComplex
		}
		stack = append(stack, node.Content...)
	}
	return nil
}
