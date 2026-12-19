package wasmplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero/api"
)

// Host functions of the network interface. A module's build calls
// HostHTTPGet with a JSON request {"url": "...", "accept": "..."} and
// gets a handle and the length of the JSON response {"status": 200,
// "body": "<base64>", "error": "..."}, which HostHTTPRead copies into
// its memory.
const (
	// HostHTTPGet is http_get(req_ptr i32, req_len i32) -> i64: the
	// response handle in the high 32 bits and the response length in
	// the low 32 bits. It returns 0 once the build has made
	// maxRequestsPerBuild calls.
	HostHTTPGet = "http_get"
	// HostHTTPRead is http_read(handle i32, dst_ptr i32, dst_len i32)
	// -> i32: the bytes copied, or -1 when the handle is unknown or
	// dst_len is too small. A handle can be read once.
	HostHTTPRead = "http_read"
)

const (
	// maxHosts caps the hosts a manifest may declare.
	maxHosts = 16
	// maxHostLength is the longest DNS name.
	maxHostLength = 253
	// maxRequestsPerBuild caps the http_get calls of one build, refused
	// ones included.
	maxRequestsPerBuild = 200
	// maxCacheBytes caps the response bodies a run caches; past it,
	// responses are no longer cached.
	maxCacheBytes = 64 << 20
	// maxPendingBytes caps the responses of one call not yet read;
	// past it, http_get answers with an error until some are read.
	maxPendingBytes = 16 << 20
	// maxResponseBytes caps the body of one response.
	maxResponseBytes = 4 << 20
	// requestTimeout bounds one request, redirects included.
	requestTimeout = 15 * time.Second
	// maxRedirects caps the redirects one request follows.
	maxRedirects = 5
	// userAgent is the User-Agent of every request. It names the tool
	// only, never the account or the workflow.
	userAgent = "github-metrics"
	// defaultAccept is the Accept header of a request that names none.
	defaultAccept = "application/json"
)

var (
	// hostLabel is one label of a hostname.
	hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	// acceptPattern is the form an Accept header may take.
	acceptPattern = regexp.MustCompile(`^[a-z0-9.+*/-]+(;[ ]?[a-z0-9.=-]+)*(,[ ]?[a-z0-9.+*/-]+(;[ ]?[a-z0-9.=-]+)*)*$`)
)

// validHost reports whether host is a lowercase DNS hostname of at
// least two labels whose last label is not all digits, so it can be
// neither an IP address nor a bare name such as localhost.
func validHost(host string) bool {
	if len(host) > maxHostLength {
		return false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return strings.ContainsAny(labels[len(labels)-1], "abcdefghijklmnopqrstuvwxyz")
}

// NetworkOptions tunes NewNetwork.
type NetworkOptions struct {
	// Transport sends the requests; nil uses http.DefaultTransport.
	// Tests set it to answer from a local server.
	Transport http.RoundTripper
	// Disabled, when set, refuses every request and says why: the
	// run did not allow network access, or runs on mocked data.
	Disabled string
}

// Network sends the HTTPS requests of the WASM plugins of one run and
// caches their responses by URL and Accept header, so plugins asking
// for the same URL cost one request.
type Network struct {
	client   *http.Client
	disabled string
	logger   *slog.Logger

	mu         sync.Mutex
	cache      map[string]httpResponse
	cacheBytes int
}

// Disabled returns why every request is refused, or "" when requests
// are allowed.
func (network *Network) Disabled() string {
	if network == nil {
		return "no network"
	}
	return network.disabled
}

// NewNetwork returns the Network of one run.
func NewNetwork(logger *slog.Logger, opts NetworkOptions) *Network {
	if logger == nil {
		logger = slog.Default()
	}
	transport := opts.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &Network{
		client:   &http.Client{Transport: transport, Timeout: requestTimeout},
		disabled: opts.Disabled,
		logger:   logger,
		cache:    map[string]httpResponse{},
	}
}

// httpRequest is the JSON request a module passes to http_get.
type httpRequest struct {
	URL    string `json:"url"`
	Accept string `json:"accept"`
}

// httpResponse is the JSON response http_read returns. Body is base64
// encoded, so a body that is not UTF-8 arrives unchanged.
type httpResponse struct {
	Status int    `json:"status"`
	Body   []byte `json:"body"`
	Error  string `json:"error,omitempty"`
}

// sessionKey is the context key of a call's session.
type sessionKey struct{}

// callSession is the state the host functions keep for one call into a
// module: its network access and the responses not yet read, at most
// maxPendingBytes of them.
type callSession struct {
	module    *Module
	network   *Network
	responses map[uint32][]byte
	pending   int
	next      uint32
	calls     int
	requests  int
	cached    int
}

// newSession returns the session of a call into module. A nil network
// refuses every request.
func newSession(module *Module, network *Network) *callSession {
	return &callSession{module: module, network: network, responses: map[uint32][]byte{}}
}

// withSession returns ctx carrying session for the host functions.
func withSession(ctx context.Context, session *callSession) context.Context {
	return context.WithValue(ctx, sessionKey{}, session)
}

// sessionFrom returns the session ctx carries, or nil.
func sessionFrom(ctx context.Context) *callSession {
	session, _ := ctx.Value(sessionKey{}).(*callSession)
	return session
}

// logSummary logs, at Info, how many requests the call made.
func (session *callSession) logSummary() {
	if session.requests == 0 {
		return
	}
	session.module.logger.Info("wasm plugin network requests",
		"plugin", session.module.Slug, "requests", session.requests, "cached", session.cached)
}

// store keeps response for http_read and returns its handle and length
// packed as http_get returns them.
func (session *callSession) store(response httpResponse) uint64 {
	encoded, err := json.Marshal(response)
	if err != nil {
		encoded = []byte(`{"status":0,"body":"","error":"encode response"}`)
	}
	if session.pending+len(encoded) > maxPendingBytes {
		encoded = []byte(`{"status":0,"body":"","error":"too many unread responses; read them with http_read first"}`)
	}
	session.next++
	session.pending += len(encoded)
	session.responses[session.next] = encoded
	return uint64(session.next)<<32 | uint64(len(encoded))
}

// get performs the request a module passed to http_get.
func (session *callSession) get(ctx context.Context, raw []byte) httpResponse {
	if session.network == nil {
		return httpResponse{Error: "network access is only available during build"}
	}
	if session.network.disabled != "" {
		return httpResponse{Error: "network access is disabled: " + session.network.disabled}
	}
	var req httpRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return httpResponse{Error: "request is not JSON: " + err.Error()}
	}
	target, err := session.checkURL(req.URL)
	if err != nil {
		return httpResponse{Error: err.Error()}
	}
	accept := req.Accept
	if accept == "" {
		accept = defaultAccept
	}
	if !acceptPattern.MatchString(accept) {
		return httpResponse{Error: fmt.Sprintf("accept %q is not a media type list", accept)}
	}
	session.requests++
	return session.network.fetch(ctx, session, target, accept)
}

// checkURL parses rawURL and checks it is an https URL on port 443 of
// a host the module's manifest declares.
func (session *callSession) checkURL(rawURL string) (*url.URL, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, errors.New("url: not a valid URL")
	}
	if err := checkTarget(target, session.module.manifest.Hosts); err != nil {
		return nil, err
	}
	return target, nil
}

// checkTarget reports an error unless target is an https URL without
// credentials, on port 443 of one of hosts.
func checkTarget(target *url.URL, hosts []string) error {
	if target.Scheme != "https" {
		return fmt.Errorf("url %s: only https is allowed", logURL(target))
	}
	if target.User != nil {
		return errors.New("url: credentials are not allowed")
	}
	if port := target.Port(); port != "" && port != "443" {
		return fmt.Errorf("url %s: only port 443 is allowed", logURL(target))
	}
	if !slices.Contains(hosts, target.Hostname()) {
		return fmt.Errorf("url %s: host %q is not declared in the plugin's manifest", logURL(target), target.Hostname())
	}
	return nil
}

// fetch sends a GET request for target, or answers it from the cache.
func (network *Network) fetch(ctx context.Context, session *callSession, target *url.URL, accept string) httpResponse {
	key := accept + " " + target.String()
	network.mu.Lock()
	cached, hit := network.cache[key]
	network.mu.Unlock()
	if hit {
		session.cached++
		return cached
	}

	slug := session.module.Slug
	hosts := session.module.manifest.Hosts
	client := *network.client
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return fmt.Errorf("over %d redirects", maxRedirects)
		}
		return checkTarget(next.URL, hosts)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return httpResponse{Error: requestError(target, err)}
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", accept)
	network.logger.Debug("wasm plugin request", "plugin", slug, "url", logURL(target))
	resp, err := client.Do(req) // #nosec G107 -- checkTarget limits the URL to the plugin's declared hosts.
	if err != nil {
		return httpResponse{Error: requestError(target, err)}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return httpResponse{Status: resp.StatusCode, Error: "read body: " + err.Error()}
	}
	if len(body) > maxResponseBytes {
		return httpResponse{Status: resp.StatusCode, Error: fmt.Sprintf("response over the %d byte limit", maxResponseBytes)}
	}
	response := httpResponse{Status: resp.StatusCode, Body: body}
	network.mu.Lock()
	if network.cacheBytes+len(body) <= maxCacheBytes {
		network.cache[key] = response
		network.cacheBytes += len(body)
	}
	network.mu.Unlock()
	return response
}

// requestError describes err, which building or sending the request for
// target returned, naming target without its query or fragment. The
// *url.Error holds a full URL: the request's or, when a redirect is
// refused, the redirect's, whose query may hold the plugin's API key.
func requestError(target *url.URL, err error) string {
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return err.Error()
	}
	return fmt.Sprintf("%s %q: %s", urlErr.Op, logURL(target), urlErr.Err)
}

// logURL is target without its query or fragment, which may hold a
// plugin's API key, for logging.
func logURL(target *url.URL) string {
	return target.Scheme + "://" + target.Host + target.EscapedPath()
}

// httpGet implements HostHTTPGet.
func httpGet(ctx context.Context, module api.Module, reqPtr, reqLen uint32) uint64 {
	session := sessionFrom(ctx)
	if session == nil || session.calls >= maxRequestsPerBuild {
		return 0
	}
	session.calls++
	raw, ok := module.Memory().Read(reqPtr, reqLen)
	if !ok {
		return session.store(httpResponse{Error: "request is outside the module's memory"})
	}
	return session.store(session.get(ctx, raw))
}

// httpRead implements HostHTTPRead.
func httpRead(ctx context.Context, module api.Module, handle, dstPtr, dstLen uint32) int32 {
	session := sessionFrom(ctx)
	if session == nil {
		return -1
	}
	response, ok := session.responses[handle]
	if !ok || uint32(len(response)) > dstLen { // #nosec G115 -- a response is at most a few MiB.
		return -1
	}
	if !module.Memory().Write(dstPtr, response) {
		return -1
	}
	delete(session.responses, handle)
	session.pending -= len(response)
	return int32(len(response)) // #nosec G115 -- a response is at most a few MiB.
}
