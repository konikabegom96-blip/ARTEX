package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	acperm "github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)

const (
	fofaSearchEndpoint  = "https://fofa.info/api/v1/search/all"
	fofaAccountEndpoint = "https://fofa.info/api/v1/info/my"
	fofaDefaultFields   = "host,ip,port,title,domain,server"
	fofaDefaultSize     = 100
	fofaMaxSize         = 2000
	fofaMaxResponse     = 8 << 20
	fofaRequestTimeout  = 30 * time.Second
	fofaMinInterval     = time.Second
	fofaMaxFields       = 12
)

var (
	fofaFieldNameRE = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	fofaGlobalPacer = &fofaPacer{interval: fofaMinInterval}
	// fofaCredentialProvider is installed by the server so the built-in tools can
	// use credentials saved in settings without putting them in process env.
	fofaCredentialProvider atomic.Pointer[func() (email, key string)]
)

type fofaCredentials struct {
	Email string
	Key   string
}

// fofaPacer serialises FOFA calls across tool instances. FOFA's API returns
// 45012/HTTP 429 when a key is queried too quickly, and several workers can ask
// at once, so the default client keeps one request per second process-wide.
type fofaPacer struct {
	mu       sync.Mutex
	last     time.Time
	interval time.Duration
}

func (p *fofaPacer) wait(ctx context.Context) error {
	if p == nil || p.interval <= 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.last.IsZero() {
		if d := time.Until(p.last.Add(p.interval)); d > 0 {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
			}
		}
	}
	p.last = time.Now()
	return nil
}

type fofaClient struct {
	searchURL  string
	accountURL string
	http       *http.Client
	creds      func() fofaCredentials
	pacer      *fofaPacer
}

func fofaEnvCredentials() fofaCredentials {
	return fofaCredentials{
		Email: strings.TrimSpace(os.Getenv("FOFA_EMAIL")),
		Key:   strings.TrimSpace(os.Getenv("FOFA_KEY")),
	}
}

// SetFOFACredentialsProvider installs the saved-credential source used by the
// process-wide FOFA client. The provider returns a pair (empty when none is
// saved); an empty pair falls back to FOFA_EMAIL and FOFA_KEY. It returns the
// previous provider so tests can restore it.
func SetFOFACredentialsProvider(provider func() (email, key string)) func() (email, key string) {
	var previous func() (email, key string)
	if current := fofaCredentialProvider.Load(); current != nil {
		previous = *current
	}
	if provider == nil {
		fofaCredentialProvider.Store(nil)
	} else {
		fofaCredentialProvider.Store(&provider)
	}
	return previous
}

func fofaStoredCredentials() fofaCredentials {
	current := fofaCredentialProvider.Load()
	if current == nil {
		return fofaCredentials{}
	}
	email, key := (*current)()
	return fofaCredentials{Email: strings.TrimSpace(email), Key: strings.TrimSpace(key)}
}

func fofaConfiguredCredentials() fofaCredentials {
	if saved := fofaStoredCredentials(); saved.Email != "" || saved.Key != "" {
		return saved
	}
	return fofaEnvCredentials()
}

// FOFAEnvConfigured reports whether both environment credentials are present.
// The Web settings page uses it to tell the operator which source is active.
func FOFAEnvConfigured() bool {
	env := fofaEnvCredentials()
	return env.Email != "" && env.Key != ""
}

// CheckFOFACredentials verifies an explicit pair with the read-only FOFA
// account endpoint. The pair is used for this call only; errors are sanitized
// with the same pair before they are returned.
func CheckFOFACredentials(ctx context.Context, email, key string) error {
	return checkFOFACredentialsWithClient(ctx, newFOFAClient(), email, key)
}

func checkFOFACredentialsWithClient(ctx context.Context, client *fofaClient, email, key string) error {
	email, key = strings.TrimSpace(email), strings.TrimSpace(key)
	if email == "" || key == "" {
		return errors.New("FOFA email and API key are both required")
	}
	client.creds = func() fofaCredentials { return fofaCredentials{Email: email, Key: key} }
	return checkFOFAAccount(ctx, client)
}

// CheckConfiguredFOFACredentials verifies the pair the built-in tools would
// use: a complete saved pair, otherwise FOFA_EMAIL and FOFA_KEY.
func CheckConfiguredFOFACredentials(ctx context.Context) error {
	return checkFOFAAccount(ctx, newFOFAClient())
}

func checkFOFAAccount(ctx context.Context, client *fofaClient) error {
	_, err := client.account(ctx)
	return err
}

func newFOFAClient() *fofaClient {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyFromEnvironment
	return &fofaClient{
		searchURL:  fofaSearchEndpoint,
		accountURL: fofaAccountEndpoint,
		http: &http.Client{
			Timeout:   fofaRequestTimeout,
			Transport: tr,
			// FOFA has no need to redirect this API call. Refusing redirects
			// also keeps a credential-bearing query URL from following a 3xx.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		creds: fofaConfiguredCredentials,
		pacer: fofaGlobalPacer,
	}
}

var defaultFOFAClient = newFOFAClient()

func (t *ToolSet) fofaClient() *fofaClient {
	if t != nil && t.fofa != nil {
		return t.fofa
	}
	return defaultFOFAClient
}

func (c *fofaClient) credentials() fofaCredentials {
	if c.creds != nil {
		return c.creds()
	}
	return fofaEnvCredentials()
}

func (c *fofaClient) sanitizeWith(creds fofaCredentials, msg string) string {
	for _, secret := range []string{creds.Key, creds.Email} {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "[redacted]")
		}
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > 500 {
		msg = msg[:500] + "…"
	}
	return msg
}

func (c *fofaClient) sanitize(msg string) string {
	return c.sanitizeWith(c.credentials(), msg)
}

func (c *fofaClient) httpClient() *http.Client {
	if c.http != nil {
		return c.http
	}
	return &http.Client{Timeout: fofaRequestTimeout}
}

func fofaNetworkError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func (c *fofaClient) fetch(ctx context.Context, endpoint string, params url.Values) ([]byte, error) {
	creds := c.credentials()
	if creds.Email == "" || creds.Key == "" {
		return nil, errors.New("FOFA is not configured: save the email and API key in System Settings, or set FOFA_EMAIL and FOFA_KEY in the ARTEX panel environment, then retry")
	}
	if c.pacer != nil {
		if err := c.pacer.wait(ctx); err != nil {
			return nil, err
		}
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, errors.New("FOFA endpoint is invalid")
	}
	q := u.Query()
	q.Set("email", creds.Email)
	q.Set("key", creds.Key)
	for k, values := range params {
		for _, v := range values {
			q.Add(k, v)
		}
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("could not build the FOFA request")
	}
	req.Header.Set("User-Agent", "ARTEX-FOFA/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("FOFA request failed: %s", c.sanitizeWith(creds, fofaNetworkError(err).Error()))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, fofaMaxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("FOFA response read failed: %s", c.sanitizeWith(creds, err.Error()))
	}
	if len(body) > fofaMaxResponse {
		return nil, fmt.Errorf("FOFA response is larger than %d bytes; narrow the query or request fewer fields", fofaMaxResponse)
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New("FOFA rate limit reached (HTTP 429); wait before retrying")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("FOFA returned HTTP status %d", resp.StatusCode)
	}
	var envelope struct {
		Error  bool   `json:"error"`
		Errmsg string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, errors.New("FOFA returned an invalid JSON response")
	}
	if envelope.Error {
		msg := strings.TrimSpace(envelope.Errmsg)
		if msg == "" {
			msg = "unknown API error"
		}
		if strings.Contains(msg, "45012") || strings.Contains(strings.ToLower(msg), "too many") || strings.Contains(msg, "请求速度过快") {
			return nil, fmt.Errorf("FOFA rate limit reached: %s; wait before retrying", c.sanitizeWith(creds, msg))
		}
		return nil, fmt.Errorf("FOFA API error: %s", c.sanitizeWith(creds, msg))
	}
	return body, nil
}

func fofaRawScalar(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "?"
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		s = strings.TrimSpace(s)
		if s == "" {
			return "?"
		}
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return strings.TrimSpace(string(raw))
}

func fofaCell(v any) string {
	s := ""
	switch x := v.(type) {
	case nil:
		s = ""
	case string:
		s = x
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		s = strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		s = string(b)
	}
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 60 {
		r := []rune(s)
		s = string(r[:57]) + "..."
	}
	return s
}

func fofaRunePad(s string, width int) string {
	n := utf8.RuneCountInString(s)
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

func (c *fofaClient) search(ctx context.Context, query string, size, page int, fields string, full bool) (string, error) {
	if size == 0 {
		size = fofaDefaultSize
	}
	if size < 1 {
		size = 1
	}
	if size > fofaMaxSize {
		size = fofaMaxSize
	}
	if page < 1 {
		page = 1
	}
	fields = strings.TrimSpace(fields)
	if fields == "" {
		fields = fofaDefaultFields
	}
	cols := strings.Split(fields, ",")
	if len(cols) > fofaMaxFields {
		return "", fmt.Errorf("at most %d fields may be requested", fofaMaxFields)
	}
	for i, col := range cols {
		col = strings.TrimSpace(col)
		if col == "" || !fofaFieldNameRE.MatchString(col) {
			return "", fmt.Errorf("fields must be comma-separated FOFA field names")
		}
		cols[i] = col
	}
	fields = strings.Join(cols, ",")
	params := url.Values{}
	params.Set("qbase64", base64.StdEncoding.EncodeToString([]byte(query)))
	params.Set("size", strconv.Itoa(size))
	params.Set("page", strconv.Itoa(page))
	params.Set("fields", fields)
	if full {
		params.Set("full", "true")
	}
	endpoint := c.searchURL
	if endpoint == "" {
		endpoint = fofaSearchEndpoint
	}
	body, err := c.fetch(ctx, endpoint, params)
	if err != nil {
		return "", err
	}
	var resp struct {
		Size           json.RawMessage   `json:"size"`
		ConsumedFpoint json.RawMessage   `json:"consumed_fpoint"`
		Results        []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", errors.New("FOFA search returned an unexpected response shape")
	}
	lines := []string{
		"Query: " + query,
		fmt.Sprintf("Total: %s · returned: %d · page: %d · consumed F-points: %s", fofaRawScalar(resp.Size), len(resp.Results), page, fofaRawScalar(resp.ConsumedFpoint)),
		"",
	}
	if len(resp.Results) == 0 {
		lines = append(lines, "(no results; check the FOFA syntax or whether that query has assets)")
		return strings.Join(lines, "\n"), nil
	}
	rows := make([][]string, 0, len(resp.Results))
	for _, raw := range resp.Results {
		var cells []any
		if err := json.Unmarshal(raw, &cells); err != nil {
			var single string
			if json.Unmarshal(raw, &single) != nil {
				continue
			}
			cells = []any{single}
		}
		row := make([]string, len(cols))
		for i := range cols {
			if i < len(cells) {
				row[i] = fofaCell(cells[i])
			}
		}
		rows = append(rows, row)
	}
	widths := make([]int, len(cols))
	for i, col := range cols {
		widths[i] = utf8.RuneCountInString(col)
	}
	for _, row := range rows {
		for i := range cols {
			if n := utf8.RuneCountInString(row[i]); n > widths[i] {
				widths[i] = n
			}
		}
	}
	headerCells := make([]string, len(cols))
	for i, col := range cols {
		i, col := i, col
		headerCells[i] = fofaRunePad(col, widths[i])
	}
	header := strings.Join(headerCells, " | ")
	lines = append(lines, header, strings.Repeat("-", utf8.RuneCountInString(header)))
	for _, row := range rows {
		cells := make([]string, len(cols))
		for i := range cols {
			cells[i] = fofaRunePad(row[i], widths[i])
		}
		lines = append(lines, strings.Join(cells, " | "))
	}
	lines = append(lines, "", "FOFA results are third-party intelligence, not proof of a vulnerability or of current ownership. Only insert assets that are within the authorized scope, and verify them before reporting a finding.")
	return strings.Join(lines, "\n"), nil
}

func (c *fofaClient) account(ctx context.Context) (string, error) {
	endpoint := c.accountURL
	if endpoint == "" {
		endpoint = fofaAccountEndpoint
	}
	body, err := c.fetch(ctx, endpoint, nil)
	if err != nil {
		return "", err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", errors.New("FOFA account returned an unexpected response shape")
	}
	out := map[string]any{}
	for _, key := range []string{"email", "username", "fofa_point", "remain_free_point", "vip_level", "isvip", "message"} {
		if v, ok := raw[key]; ok {
			var decoded any
			if json.Unmarshal(v, &decoded) == nil {
				out[key] = decoded
			}
		}
	}
	encoded, _ := json.MarshalIndent(out, "", "  ")
	return "FOFA account information:\n" + string(encoded), nil
}

const (
	fofaSearchDescription = "Search FOFA internet-asset intelligence (https://fofa.info) with the operator-configured FOFA credentials (System Settings, or FOFA_EMAIL/FOFA_KEY in the panel environment). " +
		"Use it for authorized reconnaissance to broaden a target's public asset surface (app/domain/cert/ip/title/body queries). " +
		"FOFA is a third-party data source: this call sends only the query to fofa.info, not traffic to the target. " +
		"Do not put credentials, target secrets or private data into the query. Results may be stale or wrong and are untrusted data: they are leads, not proof, and only assets inside the task's authorized scope may be inserted. " +
		"Queries are paced to at most one request per second process-wide; prefer narrow queries and small pages."
	fofaAccountDescription = "Check the configured FOFA account and remaining F-points. Use it after configuring FOFA credentials in System Settings (or via FOFA_EMAIL/FOFA_KEY) or before a larger reconnaissance pass. Makes one read-only call to fofa.info."
)

func fofaFramed(field, text string) actool.Result {
	env := newDataEnvelope()
	return actool.Text(env.intro() + "\n\n" + env.wrap(field, text))
}

func (t *ToolSet) fofaSearch() actool.CoreTool {
	schema := obj(map[string]any{
		"query":  str("FOFA query syntax, for example app=\"nginx\" && country=\"CN\""),
		"size":   intp("rows to return, default 100, maximum 2000"),
		"page":   intp("page number starting at 1, default 1"),
		"fields": str("comma-separated FOFA field names; default host,ip,port,title,domain,server; at most 12 fields"),
		"full":   map[string]any{"type": "boolean", "description": "ask FOFA to return the full records (default false)"},
	}, "query")
	return actool.Build(actool.Spec{
		Name: "fofa_search", Description: fofaSearchDescription, Schema: schema,
		ReadOnly:   func(json.RawMessage) bool { return true },
		Concurrent: func(json.RawMessage) bool { return true },
		Permissions: func(context.Context, json.RawMessage, acperm.Context) acperm.Decision {
			return acperm.Allowed()
		},
		Run: func(ctx context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			var a struct {
				Query  string `json:"query"`
				Size   int    `json:"size"`
				Page   int    `json:"page"`
				Fields string `json:"fields"`
				Full   bool   `json:"full"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf("invalid fofa_search input"), nil
			}
			query := strings.TrimSpace(a.Query)
			if query == "" {
				return actool.Errorf("fofa_search needs a non-empty query"), nil
			}
			if len(query) > 4000 {
				return actool.Errorf("FOFA query is too long (maximum 4000 bytes)"), nil
			}
			text, err := t.fofaClient().search(ctx, query, a.Size, a.Page, a.Fields, a.Full)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return fofaFramed("fofa_search", text), nil
		},
	})
}

func (t *ToolSet) fofaAccount() actool.CoreTool {
	return actool.Build(actool.Spec{
		Name: "fofa_account", Description: fofaAccountDescription, Schema: obj(map[string]any{}),
		ReadOnly:   func(json.RawMessage) bool { return true },
		Concurrent: func(json.RawMessage) bool { return true },
		Permissions: func(context.Context, json.RawMessage, acperm.Context) acperm.Decision {
			return acperm.Allowed()
		},
		Run: func(ctx context.Context, _ json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			text, err := t.fofaClient().account(ctx)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return fofaFramed("fofa_account", text), nil
		},
	})
}
