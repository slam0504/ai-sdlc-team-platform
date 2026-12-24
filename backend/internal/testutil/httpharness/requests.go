package httpharness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// HeaderPrincipalResolver resolves identity.Principal from the X-Test-Principal JSON header.
type HeaderPrincipalResolver struct{}

func (HeaderPrincipalResolver) ResolvePrincipal(r *http.Request) (identity.Principal, error) {
	raw := r.Header.Get("X-Test-Principal")
	if raw == "" {
		return identity.Principal{}, fmt.Errorf("missing test principal")
	}
	var p identity.Principal
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return identity.Principal{}, err
	}
	return p, nil
}

// SpyIdempotencyStore wraps an IdempotencyStore and records LockScope, Get, and Save calls.
type SpyIdempotencyStore struct {
	Inner     auditstore.IdempotencyStore
	lockCalls atomic.Int64
	getCalls  atomic.Int64
	saveCalls atomic.Int64
}

func NewSpyIdempotencyStore(inner auditstore.IdempotencyStore) *SpyIdempotencyStore {
	return &SpyIdempotencyStore{Inner: inner}
}

func (s *SpyIdempotencyStore) LockScope(ctx context.Context, key auditstore.IdempotencyKey) error {
	s.lockCalls.Add(1)
	return s.Inner.LockScope(ctx, key)
}

func (s *SpyIdempotencyStore) Get(ctx context.Context, key auditstore.IdempotencyKey) (auditstore.IdempotencyRecord, bool, error) {
	s.getCalls.Add(1)
	return s.Inner.Get(ctx, key)
}

func (s *SpyIdempotencyStore) Save(ctx context.Context, rec auditstore.IdempotencyRecord) error {
	s.saveCalls.Add(1)
	return s.Inner.Save(ctx, rec)
}

func (s *SpyIdempotencyStore) Counts() (lock, get, save int64) {
	return s.lockCalls.Load(), s.getCalls.Load(), s.saveCalls.Load()
}

// AsyncHTTPResult captures the outcome of an asynchronous HTTP request.
type AsyncHTTPResult struct {
	Status int
	Header http.Header
	Body   []byte
	Err    error
}

// DoJSON sends a JSON request authenticated with X-Test-Principal.
func DoJSON(t *testing.T, method, targetURL string, principal identity.Principal, headers map[string]string, body any) (int, http.Header, []byte) {
	t.Helper()
	var rawBody []byte
	if body != nil {
		var err error
		rawBody, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
	}
	return DoRaw(t, method, targetURL, principal, headers, rawBody)
}

// DoRaw sends a raw byte body request authenticated with X-Test-Principal.
func DoRaw(t *testing.T, method, targetURL string, principal identity.Principal, headers map[string]string, rawBody []byte) (int, http.Header, []byte) {
	t.Helper()
	var reader io.Reader
	if rawBody != nil {
		reader = bytes.NewReader(rawBody)
	}
	req, err := http.NewRequest(method, targetURL, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	pBytes, err := json.Marshal(principal)
	if err != nil {
		t.Fatalf("marshal principal: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Principal", string(pBytes))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do %s %s: %v", method, targetURL, err)
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp.StatusCode, resp.Header, respBytes
}

// DoBearerJSON sends an HTTP request with optional JSON body and Bearer Authorization header.
func DoBearerJSON(t *testing.T, method, targetURL, bearer string, headers map[string]string, body any) (int, http.Header, []byte) {
	t.Helper()
	res := DoBearerJSONAsync(context.Background(), method, targetURL, bearer, headers, body)
	if res.Err != nil {
		t.Fatalf("%v", res.Err)
	}
	return res.Status, res.Header, res.Body
}

// DoBearerJSONAsync executes an HTTP request with Bearer token in a context-aware manner.
func DoBearerJSONAsync(ctx context.Context, method, targetURL, bearer string, headers map[string]string, body any) AsyncHTTPResult {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return AsyncHTTPResult{Err: fmt.Errorf("marshal body: %w", err)}
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, reader)
	if err != nil {
		return AsyncHTTPResult{Err: fmt.Errorf("new request: %w", err)}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return AsyncHTTPResult{Err: fmt.Errorf("do %s %s: %w", method, targetURL, err)}
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return AsyncHTTPResult{Err: fmt.Errorf("read response: %w", err)}
	}
	return AsyncHTTPResult{Status: resp.StatusCode, Header: resp.Header, Body: respBytes}
}

// MCPRPCResponse mirrors the JSON-RPC 2.0 response envelope returned by /mcp.
type MCPRPCResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  *struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	} `json:"result,omitempty"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// DoMCP invokes a JSON-RPC tools/call against serverURL/mcp.
func DoMCP(t *testing.T, serverURL, bearer, toolName string, args map[string]any) (int, MCPRPCResponse, []byte) {
	t.Helper()
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal mcp request: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, serverURL+"/mcp", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("new mcp http request: %v", err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post /mcp (%s): %v", toolName, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	var rpcResp MCPRPCResponse
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, &rpcResp); err != nil {
			t.Fatalf("unmarshal mcp rpc response (%s): %v, body=%s", toolName, err, string(body))
		}
	}
	return resp.StatusCode, rpcResp, body
}

// MCPErrorText extracts combined error text from an MCPRPCResponse.
func MCPErrorText(rpc MCPRPCResponse) string {
	if rpc.Error != nil {
		return rpc.Error.Message
	}
	if rpc.Result != nil {
		var parts []string
		for _, c := range rpc.Result.Content {
			if c.Text != "" {
				parts = append(parts, c.Text)
			}
		}
		return strings.Join(parts, "; ")
	}
	return ""
}

// DecodeMap unmarshals a JSON object body into map[string]any.
func DecodeMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("unmarshal json map: %v (body=%s)", err, string(body))
	}
	return out
}

// MustActor constructs an identity.Actor or fails the test.
func MustActor(t *testing.T, userID string, role identity.Role) identity.Actor {
	t.Helper()
	a, err := identity.NewActor(userID, role, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("NewActor(%s, %s): %v", userID, role, err)
	}
	return a
}

// SHA256Hex returns the lowercase hex SHA-256 digest of raw.
func SHA256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
