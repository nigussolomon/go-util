// Package e2e is a black-box verification gate for the go-util demo API.
//
// It builds the real `app` binary, runs it (twice: once with rate limiting and
// login lockout disabled for deterministic bulk testing, once with the security
// defaults ON for the abuse suite), and exercises every feature of go-error,
// go-auth, go-crud, and go-file over real HTTP against a real PostgreSQL + MinIO
// backend.
//
// The gate is fail-closed: a committed manifest (see manifest.go) enumerates every
// claim -> route -> scenario, and zz_coverage_test.go fails the run if any
// scenario is untested, any registered/ documented route is uncovered, or any
// secret leaks into a response body.
package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// ---- shared suite state -------------------------------------------------------

var (
	baseURL   string // rate-limit-disabled server (bulk suite)
	abuseURL  string // rate-limit + lockout ON server (abuse suite)
	multiURL  string // multi-session server (session-policy suite)
	verifyURL string // verification-enabled server (email verification suite)
	botURL    string // go-bot-enabled server

	ginLogPath     string // captured stdout/stderr of the bulk server (route table)
	codeCaptureDir string // dir holding the per-run code-capture file
	defaultGOCache string // developer's default GOCACHE (see TestMain); ""

	recMu    sync.Mutex
	recorded []recordedBody // every response body observed (for the secret sweep)

	resultsMu sync.Mutex
	results   = map[string]bool{} // scenario id -> covered
)

// TestMain builds and boots two demo servers (one with rate limiting/lockout off
// for the bulk suite, one with the security defaults ON for the abuse suite),
// obtains the admin token, then runs every scenario. Coverage checks live in
// zz_coverage_test.go and run as ordinary tests.
func TestMain(m *testing.M) {
	// The app binary is built by a `go build` subprocess of this test. `go test`
	// itself sets GOCACHE to a sandboxed directory that may hold a stale `app`
	// object from an earlier run, so force the build to use the developer's
	// default GOCACHE (content-hashed; warmed by normal `go build`).
	if out, err := exec.Command("go", "env", "GOCACHE").Output(); err == nil {
		defaultGOCache = strings.TrimSpace(string(out))
	}
	codeCaptureDir = filepath.Join(os.TempDir(), fmt.Sprintf("go-util-e2e-codes-%d", os.Getpid()))
	_ = os.MkdirAll(codeCaptureDir, 0o700)
	ginLogPath = filepath.Join(os.TempDir(), fmt.Sprintf("go-util-e2e-gin-%d.log", os.Getpid()))

	// Free the fixed ports in case an interrupted prior run left servers orphaned.
	killListenersOnPort(18080)
	killListenersOnPort(18081)
	killListenersOnPort(18082)
	killListenersOnPort(18083)
	killListenersOnPort(18084)
	cleanupStaleBinaries()

	http.DefaultClient.Timeout = 30 * time.Second

	bulkURL, stopBulk := startServer(18080, true, ginLogPath)
	baseURL = bulkURL
	var stopAbuse func()
	abuseURL, stopAbuse = startServer(18081, false, filepath.Join(os.TempDir(), fmt.Sprintf("go-util-e2e-gin-abuse-%d.log", os.Getpid())))
	var stopMulti func()
	multiURL, stopMulti = startServerWithEnv(18082, true, filepath.Join(os.TempDir(), fmt.Sprintf("go-util-e2e-gin-multi-%d.log", os.Getpid())),
		[]string{"SESSION_MULTI=true", "SESSION_MAX=3"})
	var stopVerify func()
	verifyURL, stopVerify = startServerWithEnv(18083, true, filepath.Join(os.TempDir(), fmt.Sprintf("go-util-e2e-gin-verify-%d.log", os.Getpid())),
		[]string{"VERIFICATION_ENABLED=true"})
	var stopBot func()
	botURL, stopBot = startServerWithEnv(18084, true, filepath.Join(os.TempDir(), fmt.Sprintf("go-util-e2e-gin-bot-%d.log", os.Getpid())),
		[]string{
			"ENABLE_BOT=true",
			"BOT_TOKEN_ENCRYPTION_KEY=" + envOr("E2E_BOT_KEY", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="),
			"BOT_WEBHOOK_BASE_URL=http://localhost:18084/api",
		})

	code := m.Run()
	stopBulk()
	stopAbuse()
	stopMulti()
	stopVerify()
	stopBot()
	_ = os.RemoveAll(codeCaptureDir)
	os.Exit(code)
}

type recordedBody struct {
	body   string
	exempt bool // true only for API-key create/rotate responses
}

// rawAPIKey holds the most recent raw key returned by create/rotate; rawAPIKeys
// keeps every raw key issued during the run so the secret sweep can require each
// one to appear in exactly one exempt response and nowhere else.
var (
	rawAPIKey  string
	rawAPIKeys []string
)

func markPass(id string) {
	resultsMu.Lock()
	results[id] = true
	resultsMu.Unlock()
}

// cleanupStaleBinaries removes leftover go-util-e2e-* binaries from the temp dir,
// which can accumulate across runs that panicked before their stop func ran.
func cleanupStaleBinaries() {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), "go-util-e2e-") {
			_ = os.Remove(filepath.Join(os.TempDir(), e.Name()))
		}
	}
}

func record(body string, exempt bool) {
	recMu.Lock()
	recorded = append(recorded, recordedBody{body: body, exempt: exempt})
	recMu.Unlock()
}

// ---- HTTP client helpers -----------------------------------------------------

func do(url, method, path, token, body string) (int, map[string]any, []byte) {
	return doExempt(url, method, path, token, body, false)
}

// doExempt is like do but records the response body as exempt from the secret
// sweep (used for the single legitimate place a raw API key may appear).
func doExempt(url, method, path, token, body string, exempt bool) (int, map[string]any, []byte) {
	reqObj, err := http.NewRequest(method, url+path, strings.NewReader(body))
	if err != nil {
		panic(err)
	}
	if token != "" {
		reqObj.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		reqObj.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(reqObj)
	if err != nil {
		panic(fmt.Sprintf("request %s %s failed: %v", method, path, err))
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	record(string(b), exempt)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return resp.StatusCode, m, b
}

// req is the bulk-suite request helper (rate limiting off).
func req(method, path, token, body string) (int, map[string]any, []byte) {
	return do(baseURL, method, path, token, body)
}

// areq targets the abuse server (rate limiting + lockout on).
func areq(method, path, token, body string) (int, map[string]any, []byte) {
	return do(abuseURL, method, path, token, body)
}

// reqWithKey issues a request authenticated by an API key (x-api-key header).
func reqWithKey(apiKey, method, path, body string) (int, map[string]any, []byte) {
	reqObj, err := http.NewRequest(method, baseURL+path, strings.NewReader(body))
	if err != nil {
		panic(err)
	}
	if apiKey != "" {
		reqObj.Header.Set("x-api-key", apiKey)
	}
	if body != "" {
		reqObj.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(reqObj)
	if err != nil {
		panic(fmt.Sprintf("api-key request %s %s failed: %v", method, path, err))
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	record(string(b), false)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return resp.StatusCode, m, b
}

// reqExempt records a response as the one legitimate place a raw API key may
// appear, and captures the raw key for the secret sweep. The body is recorded a
// single time (as exempt) by doExempt.
func reqExempt(method, path, token, body string) (int, map[string]any, []byte) {
	code, m, b := doExempt(baseURL, method, path, token, body, true)
	if key, ok := m["data"].(map[string]any)["key"].(string); ok && key != "" {
		rawAPIKey = key
		seen := false
		for _, existing := range rawAPIKeys {
			if existing == key {
				seen = true
				break
			}
		}
		if !seen {
			rawAPIKeys = append(rawAPIKeys, key)
		}
	}
	return code, m, b
}

// ---- auth helpers ------------------------------------------------------------

// adminTok returns a fresh admin access token. The demo invalidates the admin's
// prior server-side token on each login, so a single captured token would be
// invalidated by any other admin login in the suite; re-login per use is cheap
// (the bulk server has rate limiting disabled) and always yields a valid token.
func adminTok() string {
	return login("admin@example.com", "password123")
}

// login authenticates a user and returns the access token.
func login(email, password string) string {
	code, m, _ := req(http.MethodPost, "/api/auth/login",
		"", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
	if code != http.StatusOK {
		panic(fmt.Sprintf("login %s -> %d", email, code))
	}
	data, _ := m["data"].(map[string]any)
	return data["accessToken"].(string)
}

// registerAndVerify creates a user via the registration endpoint and returns a
// token. The demo disables VerificationOptions, so registration completes
// immediately and issues tokens; logging in afterwards keeps the helper's
// original contract of returning a fresh, long-lived token.
func registerAndVerify(email, password string) string {
	code, m, _ := req(http.MethodPost, "/api/auth/register",
		"", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
	if code != http.StatusCreated {
		panic(fmt.Sprintf("register %s -> %d: %v", email, code, m))
	}
	return login(email, password)
}

// lookupCode reads the latest delivered code for identifier from the capture file,
// polling until it appears (the code is written after the request returns).
func lookupCode(identifier string) string {
	path := filepath.Join(codeCaptureDir, "codes.log")
	deadline := time.Now().Add(20 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				parts := strings.SplitN(line, "\t", 2)
				if len(parts) == 2 && parts[0] == identifier {
					last = parts[1]
				}
			}
			if last != "" {
				return last
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	panic(fmt.Sprintf("no delivered code found for %s in %s", identifier, path))
}

// ---- unique identifiers -------------------------------------------------------

var uniqueCounter int64

func uniqueEmail() string {
	uniqueCounter++
	return fmt.Sprintf("e2e_%d_%d@example.com", time.Now().UnixNano(), uniqueCounter)
}

func uniqueName(prefix string) string {
	uniqueCounter++
	return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano()+uniqueCounter)
}

// ---- server lifecycle --------------------------------------------------------

func repoRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	// tests run with cwd == e2e/ ; the repository root is the parent.
	return filepath.Dir(wd)
}

var buildSeq int64

func buildBinary() string {
	root := repoRoot()
	seq := atomic.AddInt64(&buildSeq, 1)
	bin := filepath.Join(os.TempDir(), fmt.Sprintf("go-util-e2e-%d-%d", os.Getpid(), seq))
	cmd := exec.Command("go", "build", "-tags", "e2e", "-o", bin, "./app")
	cmd.Dir = root
	// `go test` may set GOCACHE to a sandbox holding a stale `app` object from a
	// previous run (built before the local app.go was edited). Force the build to
	// use the developer's default GOCACHE, which is content-hashed and warmed by
	// ordinary `go build`, so edits to app.go always produce a correct binary.
	cmd.Env = mergeEnv(os.Environ(), []string{"GOCACHE=" + defaultGOCache})
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("build app failed: %v\n%s", err, out))
	}
	return bin
}

// killListenersOnPort best-effort frees a TCP port by killing any process that is
// already listening on it. A previous (interrupted) e2e run can leave its demo
// server orphaned on the fixed ports; without this, the freshly started server
// would fail to bind and every request would silently hit the stale server.
func killListenersOnPort(port int) {
	if out, err := exec.Command("ss", "-ltnpH", fmt.Sprintf("sport = :%d", port)).Output(); err == nil {
		re := regexp.MustCompile(`pid=(\d+)`)
		for _, line := range strings.Split(string(out), "\n") {
			for _, m := range re.FindAllStringSubmatch(line, -1) {
				if pid, e := strconv.Atoi(m[1]); e == nil && pid != os.Getpid() {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
	}
	// Fallback for hosts without ss.
	_ = exec.Command("fuser", "-k", fmt.Sprintf("%d/tcp", port)).Run()
	time.Sleep(500 * time.Millisecond)
}

// mergeEnv overlays override entries (K=V) onto a base environment, replacing any
// existing value for the same key (Go's exec uses the first match on most
// platforms, so duplicates must be eliminated rather than appended).
func mergeEnv(base, overrides []string) []string {
	seen := map[string]int{}
	for _, kv := range overrides {
		if i := strings.IndexByte(kv, '='); i >= 0 {
			seen[kv[:i]] = -1
		}
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		if i := strings.IndexByte(kv, '='); i >= 0 {
			if _, dup := seen[kv[:i]]; dup {
				continue
			}
		}
		out = append(out, kv)
	}
	out = append(out, overrides...)
	return out
}

func envFor(port int, disableRateLimit bool) []string {
	return []string{
		"APP_ENV=dev",
		"SEED_DEMO_DATA=true",
		"ENABLE_SWAGGER=true",
		"GIN_MODE=debug", // force the route table log so the parity gate can read it
		"PORT=" + fmt.Sprint(port),
		"DATABASE_DSN=" + envOr("E2E_DB_DSN", "host=localhost user=postgres password=postgres dbname=go_util port=5432 sslmode=disable"),
		"S3_ENDPOINT=" + envOr("E2E_S3_ENDPOINT", "http://localhost:9000"),
		"S3_REGION=" + envOr("E2E_S3_REGION", "us-east-1"),
		"S3_BUCKET=" + envOr("E2E_S3_BUCKET", "go-util"),
		"S3_PUBLIC_URL=" + envOr("E2E_S3_PUBLIC_URL", "http://localhost:9000/go-util"),
		"AWS_ACCESS_KEY_ID=" + envOr("E2E_S3_ACCESS_KEY", "minioadmin"),
		"AWS_SECRET_ACCESS_KEY=" + envOr("E2E_S3_SECRET_KEY", "minioadmin"),
		"JWT_SECRET=" + envOr("E2E_JWT_SECRET", "e2e-jwt-secret-0123456789abcdef0123456789"),
		"REFRESH_TOKEN_SECRET=" + envOr("E2E_REFRESH_SECRET", "e2e-refresh-secret-0123456789abcdef012345"),
		"OTP_ENABLED=true",
		"PASSWORD_RESET_ENABLED=true",
		"E2E_DISABLE_RATE_LIMIT=" + fmt.Sprint(disableRateLimit),
		"E2E_CODE_CAPTURE_FILE=" + filepath.Join(codeCaptureDir, "codes.log"),
	}
}

func startServer(port int, disableRateLimit bool, logPath string) (string, func()) {
	return startServerWithEnv(port, disableRateLimit, logPath, nil)
}

func startServerWithEnv(port int, disableRateLimit bool, logPath string, extra []string) (string, func()) {
	// Free the port in case an interrupted prior run left a server orphaned on it.
	killListenersOnPort(port)
	bin := buildBinary()
	logf, err := os.Create(logPath)
	if err != nil {
		panic(err)
	}
	cmd := exec.Command(bin)
	cmd.Env = mergeEnv(os.Environ(), append(envFor(port, disableRateLimit), extra...))
	cmd.Stdout = logf
	cmd.Stderr = logf
	// Run in its own process group and have it killed if this test process dies,
	// so an interrupted run cannot leave an orphaned demo server holding the port.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		panic(fmt.Sprintf("start server: %v", err))
	}
	pgid := cmd.Process.Pid
	url := fmt.Sprintf("http://localhost:%d", port)
	waitReady(cmd, logf, url)
	return url, func() {
		_ = syscall.Kill(-pgid, syscall.SIGKILL) // kill the whole process group
		_ = cmd.Wait()
		_ = logf.Close()
		_ = os.Remove(bin)
	}
}

func waitReady(cmd *exec.Cmd, logf *os.File, url string) {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		// If the server process already died, surface its logs instead of
		// silently polling a stale server that happens to answer /health.
		if cmd.Process != nil {
			if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
				logf.Sync()
				buf, _ := os.ReadFile(logf.Name())
				panic(fmt.Sprintf("demo server on %s exited before ready. log:\n%s", url, tail(string(buf), 40)))
			}
		}
		resp, err := http.Get(url + "/api/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				// give the router a moment to finish printing the route table
				time.Sleep(300 * time.Millisecond)
				return
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	panic("server did not become ready at " + url + "/api/health")
}

// tail returns the last n lines of s.
func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// ---- route-parsing for the parity gate ---------------------------------------

var ginRouteRE = regexp.MustCompile(`\[GIN-debug\]\s+(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(\S+)\s+-->`)

// parseGinRoutes reads the captured server log and returns method+path pairs for
// every route the router registered.
func parseGinRoutes(logPath string) []string {
	f, err := os.Open(logPath)
	if err != nil {
		return nil
	}
	defer f.Close()
	var routes []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if m := ginRouteRE.FindStringSubmatch(line); m != nil {
			routes = append(routes, m[1]+" "+m[2])
		}
	}
	return routes
}

// docPaths returns the set of method+route pairs documented in the live swagger
// spec (converted to /api-prefixed :param form to match gin).
func docPaths(t *testing.T) []string {
	code, m, _ := do(baseURL, http.MethodGet, "/swagger/doc.json", "", "")
	if code != http.StatusOK {
		t.Fatalf("doc.json -> %d", code)
	}
	paths, _ := m["paths"].(map[string]any)
	var out []string
	for p, v := range paths {
		full := "/api" + p
		full = strings.ReplaceAll(full, "{", ":")
		full = strings.ReplaceAll(full, "}", "")
		if mm, ok := v.(map[string]any); ok {
			for meth := range mm {
				out = append(out, strings.ToUpper(meth)+" "+full)
			}
		} else {
			out = append(out, full)
		}
	}
	return out
}

// assertStruct checks that a response body contains the listed keys at the top
// level of `data` and does NOT contain the listed keys.
func assertStruct(t *testing.T, m map[string]any, has, missing []string) {
	t.Helper()
	data, ok := m["data"].(map[string]any)
	if !ok {
		// some responses nest under data; if data is missing, check the body map.
		data = m
	}
	for _, k := range has {
		if _, present := data[k]; !present {
			t.Errorf("expected key %q in response data, got %#v", k, data)
		}
	}
	for _, k := range missing {
		if _, present := data[k]; present {
			t.Errorf("did not expect key %q in response data, but it was present: %#v", k, data)
		}
	}
}

// assertStatus fails the test if the code is not one of the allowed values.
func assertStatus(t *testing.T, code int, allowed ...int) {
	t.Helper()
	for _, a := range allowed {
		if code == a {
			return
		}
	}
	t.Fatalf("unexpected status %d; allowed %v", code, allowed)
}

// jsonString renders a value as a compact JSON string (helper for request bodies).
func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// dataID extracts the string id from a response's data envelope.
func dataID(m map[string]any) string {
	data, ok := m["data"].(map[string]any)
	if !ok {
		return ""
	}
	switch v := data["id"].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%d", int64(v))
	}
	return ""
}

// dataField extracts a field from the response's data envelope.
func dataField(m map[string]any, key string) any {
	data, ok := m["data"].(map[string]any)
	if !ok {
		return nil
	}
	return data[key]
}

// str safely extracts a string field from a generic map.
func str(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

// num safely extracts a numeric field from a generic map.
func num(m map[string]any, key string) float64 {
	if v, ok := m[key].(float64); ok {
		return v
	}
	return 0
}

// isSuccess reports whether the envelope status is "success".
func isSuccess(m map[string]any) bool {
	return str(m, "status") == "success"
}

var _ = bytes.MinRead // keep bytes imported for future extensions
