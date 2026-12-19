package gopipe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxPageBytes bounds a single decoded response page so a hostile source cannot
// stream an unbounded body into memory.
const maxPageBytes = 64 << 20 // 64 MiB

// maxPages bounds a single pull so a source that ignores offset/page and always
// returns a full page cannot loop forever. 10,000 pages at the default pageSize
// of 500 is 5M records — well beyond a sane v1 full refresh.
const maxPages = 10000

// restConnector reads REST responses with offset / cursor / page / none pagination.
// Responses may be a bare JSON array or an object wrapping the array (the cursor
// token is read from a response header or a field of that object).
type restConnector struct {
	baseURL      string
	resource     string
	pull         PullConfig
	auth         AuthProvider
	client       *http.Client
	allowedHosts []string
}

func newRESTConnector(def PipeDefinition, secrets Secrets) (*restConnector, error) {
	auth, err := NewAuthProvider(context.Background(), def.Source.Auth, secrets)
	if err != nil {
		return nil, err
	}
	c := &restConnector{
		baseURL:      def.Source.Connection.BaseURL,
		resource:     def.Source.Pull.Resource,
		pull:         def.Source.Pull,
		auth:         auth,
		client:       &http.Client{Timeout: 30 * time.Second},
		allowedHosts: def.Source.Connection.AllowedHosts,
	}
	// SSRF guard: when an allowlist is configured, fail closed if the base URL host,
	// the combined baseURL+resource host, or any redirect target host is not explicitly permitted.
	if len(c.allowedHosts) > 0 {
		u, perr := url.Parse(c.baseURL)
		if perr != nil {
			return nil, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid baseUrl"})
		}
		if err := c.validateHost(u); err != nil {
			return nil, err
		}
		fullURL, perr := url.Parse(c.baseURL + c.resource)
		if perr != nil {
			return nil, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid request URL"})
		}
		if err := c.validateHost(fullURL); err != nil {
			return nil, err
		}
	}
	c.client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("stopped after 10 redirects")
		}
		return c.validateHost(req.URL)
	}
	if tp, ok := auth.(TLSConfigProvider); ok {
		tlsCfg, terr := tp.TLSConfig(context.Background())
		if terr != nil {
			return nil, keyed(http.StatusBadGateway, PipeAuthFailed, map[string]any{"reason": "TLS configuration failed"})
		}
		if tlsCfg != nil {
			c.client.Transport = &http.Transport{TLSClientConfig: tlsCfg}
		}
	}
	return c, nil
}

func (c *restConnector) validateHost(u *url.URL) error {
	if len(c.allowedHosts) == 0 {
		return nil
	}
	if u == nil || !contains(c.allowedHosts, u.Host) {
		host := ""
		if u != nil {
			host = u.Host
		}
		return keyed(http.StatusForbidden, PipeSourceUnreachable, map[string]any{"reason": "host not in egress allowlist", "host": host})
	}
	return nil
}

func (c *restConnector) TestConnection(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+c.resource, nil)
	if err != nil {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid request URL"})
	}
	if err := c.auth.Authenticate(ctx, req); err != nil {
		return keyed(http.StatusBadGateway, PipeAuthFailed, map[string]any{"reason": "authentication failed"})
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"reason": "source unreachable"})
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return keyed(http.StatusBadGateway, PipeAuthFailed, map[string]any{"status": resp.StatusCode})
	case resp.StatusCode >= 500:
		return keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"status": resp.StatusCode})
	default:
		return nil
	}
}

func (c *restConnector) Close(context.Context) error { return nil }

func (c *restConnector) Read(ctx context.Context, req ReadRequest) (<-chan Batch, error) {
	if req.PageSize <= 0 {
		req.PageSize = defaultPageSize
	}
	ch := make(chan Batch)
	go func() {
		defer close(ch)
		cursor := req.Cursor
		for page := 0; page < maxPages; page++ {
			select {
			case <-ctx.Done():
				return
			default:
			}
			records, next, done, err := c.fetchPage(ctx, cursor, req.PageSize)
			if err != nil {
				sendBatch(ctx, ch, Batch{Done: true, Err: err})
				return
			}
			if !sendBatch(ctx, ch, Batch{Records: records, NextCursor: next, Done: done}) {
				return
			}
			if done {
				return
			}
			// Hard guard: a cursor that does not advance terminates the pull. This
			// prevents an infinite loop with a misconfigured/looping source.
			if next == "" || next == cursor {
				sendBatch(ctx, ch, Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeSourceUnreachable,
					map[string]any{"reason": "pagination cursor did not advance"})})
				return
			}
			cursor = next
		}
		// The page cap was reached: report truncation instead of silently ending.
		sendBatch(ctx, ch, Batch{Done: true, Err: keyed(http.StatusBadGateway, PipeTruncated,
			map[string]any{"reason": "page limit reached", "pages": maxPages})})
	}()
	return ch, nil
}

func (c *restConnector) fetchPage(ctx context.Context, cursor string, pageSize int) ([]RawRecord, string, bool, error) {
	u, err := url.Parse(c.baseURL + c.resource)
	if err != nil {
		return nil, "", true, err
	}
	q := u.Query()
	nextCursor := ""
	switch c.pull.Pagination {
	case PaginationOffset:
		off := 0
		if cursor != "" {
			fmt.Sscanf(cursor, "%d", &off)
		}
		q.Set("offset", fmt.Sprintf("%d", off))
		q.Set("limit", fmt.Sprintf("%d", pageSize))
		nextCursor = fmt.Sprintf("%d", off+pageSize)
	case PaginationPage:
		page := 1
		if cursor != "" {
			fmt.Sscanf(cursor, "%d", &page)
		}
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("per_page", fmt.Sprintf("%d", pageSize))
		nextCursor = fmt.Sprintf("%d", page+1)
	case PaginationCursor:
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		q.Set("limit", fmt.Sprintf("%d", pageSize))
	case PaginationNone, "":
		q.Set("limit", fmt.Sprintf("%d", pageSize))
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", true, err
	}
	if err := c.auth.Authenticate(ctx, req); err != nil {
		return nil, "", true, keyed(http.StatusBadGateway, PipeAuthFailed, map[string]any{"reason": "authentication failed"})
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", true, keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"reason": "source unreachable"})
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", true, keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"status": resp.StatusCode})
	}

	page, err := decodePage(resp.Body, resp.Header, c.pull)
	if err != nil {
		return nil, "", true, err
	}
	records := page.Records
	extracted := page.Cursor

	done := false
	switch c.pull.Pagination {
	case PaginationCursor:
		// Only a real, advancing next-cursor continues a cursor-paginated pull.
		if extracted == "" {
			done = true
			nextCursor = ""
		} else if cursor != "" && extracted == cursor {
			// The server echoed our cursor: it re-served the previous page. Drop it
			// so a looping source cannot duplicate records or inflate run counts.
			records = nil
			done = true
			nextCursor = ""
		} else {
			nextCursor = extracted
		}
	case PaginationOffset, PaginationPage:
		done = len(records) < pageSize
		if !done && page.Total != nil {
			total := int(numberExpr(page.Total))
			if c.pull.Pagination == PaginationOffset {
				off := 0
				if cursor != "" {
					fmt.Sscanf(cursor, "%d", &off)
				}
				if off+len(records) >= total {
					done = true
				}
			} else {
				current := 1
				if cursor != "" {
					fmt.Sscanf(cursor, "%d", &current)
				}
				if current*pageSize >= total {
					done = true
				}
			}
		}
		if done {
			nextCursor = ""
		}
	default: // none
		done = true
		nextCursor = ""
	}
	return records, nextCursor, done, nil
}

// decodePage decodes one REST page into records and an optional next-cursor token.
// It accepts either a bare JSON array or an object wrapping the array
// ("data"/"results"/"items"/"records"). The cursor is taken first from the response
// header (default X-Next-Cursor), then from the object's cursor field (default
// next_cursor, also nextCursor/cursor). Both are configurable on PullConfig.
type decodedPage struct {
	Records []RawRecord
	Cursor  string
	Total   any // envelope total count, or nil when the response omits it
}

// decodePage decodes one REST page into records, an optional next-cursor token,
// and an optional total count. It accepts a bare array or an object envelope;
// records can be found via RecordsPath (e.g. "data.items") or by searching the
// known data/results/items/records keys recursively.
func decodePage(r io.Reader, hdr http.Header, p PullConfig) (decodedPage, error) {
	headerName := p.CursorHeader
	if headerName == "" {
		headerName = "X-Next-Cursor"
	}
	headerCursor := hdr.Get(headerName)

	dec := json.NewDecoder(io.LimitReader(r, maxPageBytes))
	tok, err := dec.Token()
	if err != nil {
		return decodedPage{}, err
	}
	switch d := tok.(type) {
	case json.Delim:
		if d == '[' {
			var records []RawRecord
			for dec.More() {
				var m RawRecord
				if err := dec.Decode(&m); err != nil {
					return decodedPage{}, err
				}
				records = append(records, m)
			}
			_, _ = dec.Token() // ']'
			return decodedPage{Records: records, Cursor: headerCursor}, nil
		}
		if d == '{' {
			obj := map[string]any{}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return decodedPage{}, err
				}
				key, ok := keyTok.(string)
				if !ok {
					return decodedPage{}, fmt.Errorf("expected string key in response object")
				}
				var val any
				if err := dec.Decode(&val); err != nil {
					return decodedPage{}, err
				}
				obj[key] = val
			}
			_, _ = dec.Token() // '}'

			var records []RawRecord
			if p.RecordsPath != "" {
				raw, ok := nestedValue(obj, p.RecordsPath)
				if !ok {
					return decodedPage{}, fmt.Errorf("recordsPath %q not found in response", p.RecordsPath)
				}
				list, ok := raw.([]any)
				if !ok {
					return decodedPage{}, fmt.Errorf("recordsPath %q is not an array", p.RecordsPath)
				}
				records, err = rawListToRecords(list, p.RecordsPath)
				if err != nil {
					return decodedPage{}, err
				}
			} else {
				records, err = recordsFromObject(obj)
				if err != nil {
					return decodedPage{}, err
				}
			}

			cursor := headerCursor
			if cursor == "" {
				cursor = nestedCursor(obj, p)
			}
			total := envelopeTotal(obj, p)
			return decodedPage{Records: records, Cursor: cursor, Total: total}, nil
		}
	}
	return decodedPage{}, fmt.Errorf("expected top-level JSON array or object")
}

// nestedValue walks a dotted path through decoded JSON objects.
func nestedValue(obj map[string]any, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var current any = obj
	for _, part := range parts {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = m[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func nestedCursor(obj map[string]any, p PullConfig) string {
	keys := []string{"next_cursor", "nextCursor", "cursor"}
	if p.CursorField != "" {
		keys = append([]string{p.CursorField}, keys...)
	}
	for _, key := range keys {
		if v, ok := obj[key]; ok && v != nil {
			if s := toString(v); s != "" {
				return s
			}
		}
	}
	for _, parent := range []string{"data", "result", "meta"} {
		if nested, ok := obj[parent].(map[string]any); ok {
			for _, key := range keys {
				if v, ok := nested[key]; ok && v != nil {
					if s := toString(v); s != "" {
						return s
					}
				}
			}
		}
	}
	return ""
}

func envelopeTotal(obj map[string]any, p PullConfig) any {
	paths := []string{}
	if p.TotalField != "" {
		paths = append(paths, p.TotalField)
	}
	paths = append(paths, "data.total", "total")
	for _, path := range paths {
		if v, ok := nestedValue(obj, path); ok {
			return v
		}
	}
	return nil
}

func recordsFromObject(obj map[string]any) ([]RawRecord, error) {
	for _, key := range []string{"data", "results", "items", "records"} {
		raw, ok := obj[key]
		if !ok {
			continue
		}
		if raw == nil {
			return []RawRecord{}, nil // "data": null means an empty page
		}
		if list, ok := raw.([]any); ok {
			return rawListToRecords(list, key)
		}
		// Envelope: recurse into nested objects (e.g. data.items) instead of
		// failing just because this key holds another object.
		if nested, ok := raw.(map[string]any); ok {
			if records, err := recordsFromObject(nested); err == nil {
				return records, nil
			}
		}
		// Not a candidate — keep looking at the remaining keys.
	}
	return nil, fmt.Errorf("response object has no data/results/items/records array")
}

func rawListToRecords(list []any, field string) ([]RawRecord, error) {
	out := make([]RawRecord, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("response field %q contains a non-object element", field)
		}
		out = append(out, RawRecord(m))
	}
	return out, nil
}

func cursorFromObject(obj map[string]any, p PullConfig) string {
	keys := []string{"next_cursor", "nextCursor", "cursor"}
	if p.CursorField != "" {
		keys = append([]string{p.CursorField}, keys...)
	}
	for _, key := range keys {
		if v, ok := obj[key]; ok && v != nil {
			if s := toString(v); s != "" {
				return s
			}
		}
	}
	return ""
}
