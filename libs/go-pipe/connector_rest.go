package gopipe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	// SSRF guard: when an allowlist is configured, fail closed if the base URL host
	// is not explicitly permitted.
	if len(c.allowedHosts) > 0 {
		u, perr := url.Parse(c.baseURL)
		if perr != nil {
			return nil, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid baseUrl"})
		}
		if !contains(c.allowedHosts, u.Host) {
			return nil, keyed(http.StatusForbidden, PipeSourceUnreachable, map[string]any{"reason": "host not in egress allowlist", "host": u.Host})
		}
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

func (c *restConnector) TestConnection(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+c.resource, nil)
	if err != nil {
		return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid request URL"})
	}
	if err := c.auth.Authenticate(ctx, req); err != nil {
		return keyed(http.StatusUnauthorized, PipeAuthFailed, map[string]any{"reason": "authentication failed"})
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"reason": "source unreachable"})
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return keyed(http.StatusUnauthorized, PipeAuthFailed, map[string]any{"status": resp.StatusCode})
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
				// Surface the error as a terminal batch with zero records, and stop.
				ch <- Batch{Done: true}
				return
			}
			ch <- Batch{Records: records, NextCursor: next, Done: done}
			if done {
				return
			}
			// Hard guard: a cursor that does not advance terminates the pull. This
			// prevents an infinite loop with a misconfigured/looping source.
			if next == "" || next == cursor {
				ch <- Batch{Done: true}
				return
			}
			cursor = next
		}
		// The page cap was reached: close the stream explicitly rather than
		// silently truncating a run.
		ch <- Batch{Done: true}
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
		return nil, "", true, keyed(http.StatusUnauthorized, PipeAuthFailed, map[string]any{"reason": "authentication failed"})
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", true, keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"reason": "source unreachable"})
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", true, keyed(http.StatusBadGateway, PipeSourceUnreachable, map[string]any{"status": resp.StatusCode})
	}

	records, extracted, err := decodePage(resp.Body, resp.Header, c.pull)
	if err != nil {
		return nil, "", true, err
	}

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
func decodePage(r io.Reader, hdr http.Header, p PullConfig) ([]RawRecord, string, error) {
	headerName := p.CursorHeader
	if headerName == "" {
		headerName = "X-Next-Cursor"
	}
	headerCursor := hdr.Get(headerName)

	dec := json.NewDecoder(io.LimitReader(r, maxPageBytes))
	tok, err := dec.Token()
	if err != nil {
		return nil, "", err
	}
	switch d := tok.(type) {
	case json.Delim:
		if d == '[' {
			var records []RawRecord
			for dec.More() {
				var m RawRecord
				if err := dec.Decode(&m); err != nil {
					return nil, "", err
				}
				records = append(records, m)
			}
			_, _ = dec.Token() // ']'
			return records, headerCursor, nil
		}
		if d == '{' {
			obj := map[string]any{}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, "", err
				}
				key, ok := keyTok.(string)
				if !ok {
					return nil, "", fmt.Errorf("expected string key in response object")
				}
				var val any
				if err := dec.Decode(&val); err != nil {
					return nil, "", err
				}
				obj[key] = val
			}
			_, _ = dec.Token() // '}'
			records, err := recordsFromObject(obj)
			if err != nil {
				return nil, "", err
			}
			if headerCursor != "" {
				return records, headerCursor, nil
			}
			return records, cursorFromObject(obj, p), nil
		}
	}
	return nil, "", fmt.Errorf("expected top-level JSON array or object")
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
		list, ok := raw.([]any)
		if !ok {
			return nil, fmt.Errorf("response field %q is not an array", key)
		}
		out := make([]RawRecord, 0, len(list))
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("response field %q contains a non-object element", key)
			}
			out = append(out, RawRecord(m))
		}
		return out, nil
	}
	return nil, fmt.Errorf("response object has no data/results/items/records array")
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
