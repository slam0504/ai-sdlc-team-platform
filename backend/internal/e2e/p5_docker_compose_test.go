package e2e_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func repoRootDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path via runtime.Caller")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

func allocateFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate free tcp port: %v", err)
	}
	defer ln.Close()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener addr type: %T", ln.Addr())
	}
	return addr.Port
}

var composeIsolatedEnvKeys = map[string]struct{}{
	"DATABASE_URL":        {},
	"POSTGRES_USER":       {},
	"POSTGRES_PASSWORD":   {},
	"POSTGRES_DB":         {},
	"JWT_SECRET":          {},
	"COOKIE_SECRET":       {},
	"JWT_ISSUER":          {},
	"COOKIE_SECURE":       {},
	"WEB_BIND_HOST":       {},
	"WEB_PORT":            {},
	"APP_ENV":             {},
	"DEV_MOCK_LOGIN":      {},
	"LLM_PROVIDER":        {},
	"LLM_BASE_URL":        {},
	"LLM_API_KEY":         {},
	"LLM_MODEL":           {},
	"LLM_TIMEOUT_SECONDS": {},
	"MCP_ENDPOINT":        {},
	"MOCK_EMAIL_ALIASES":  {},
}

func buildIsolatedComposeEnv(baseEnv []string, freePort int) []string {
	filtered := make([]string, 0, len(baseEnv)+11)
	for _, entry := range baseEnv {
		key, _, hasEq := strings.Cut(entry, "=")
		if !hasEq {
			continue
		}
		if _, strip := composeIsolatedEnvKeys[key]; strip || strings.HasPrefix(key, "OIDC_") {
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered,
		"POSTGRES_USER=sdlc_e2e",
		"POSTGRES_PASSWORD=sdlc_e2e_pw",
		"POSTGRES_DB=sdlc_e2e",
		"DATABASE_URL=postgres://sdlc_e2e:sdlc_e2e_pw@postgres:5432/sdlc_e2e?sslmode=disable",
		"WEB_BIND_HOST=127.0.0.1",
		fmt.Sprintf("WEB_PORT=%d", freePort),
		"APP_ENV=development",
		"DEV_MOCK_LOGIN=true",
		"LLM_PROVIDER=mock",
		"JWT_SECRET=",
		"COOKIE_SECRET=",
	)
}

func runDockerCompose(ctx context.Context, repoRoot, projectName, composeFile string, env []string, args ...string) (string, error) {
	fullArgs := []string{"compose", "--env-file", "/dev/null"}
	if projectName != "" {
		fullArgs = append(fullArgs, "-p", projectName)
	}
	fullArgs = append(fullArgs, "-f", composeFile)
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, "docker", fullArgs...)
	cmd.Dir = repoRoot
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// @bdd-scenario S1MVP_S07_2
// AC-ASSERT: S1MVP_S07_2 Docker Compose builds and boots postgres + api + web, passes /healthz, serves React SPA at /, verifies DB & seed via /api/v1/health, verifies dev-login + /api/v1/me, verifies /mcp fails closed 401 without token, and tears down cleanly
func TestS1MVP_S07_2_DockerComposeStackHealthAndRouting(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S07_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS1MVP_S07_2_DockerComposeStackHealthAndRouting",
		"fake",
		"本機 Docker Compose 以獨立測試 project name 與暫時 port 啟動並於 teardown 清除",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	root := repoRootDir(t)
	composeFile := filepath.Join(root, "docker-compose.yml")
	if _, err := os.Stat(composeFile); err != nil {
		t.Fatalf("docker-compose.yml missing: %v", err)
	}

	var rnd [4]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		t.Fatalf("rand project suffix: %v", err)
	}
	projectName := "sdlc-e2e-" + hex.EncodeToString(rnd[:])
	webPort := allocateFreePort(t)
	envOverrides := buildIsolatedComposeEnv(os.Environ(), webPort)

	// Always tear down containers, networks, and named volumes even on failure.
	t.Cleanup(func() {
		downCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := runDockerCompose(downCtx, root, projectName, composeFile, envOverrides, "down", "-v", "--remove-orphans")
		if err != nil {
			t.Errorf("docker compose down -v --remove-orphans failed (%v): %s", err, out)
		}
	})

	upCtx, upCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer upCancel()
	if out, err := runDockerCompose(upCtx, root, projectName, composeFile, envOverrides, "up", "-d", "--build"); err != nil {
		logsCtx, logsCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer logsCancel()
		logsOut, _ := runDockerCompose(logsCtx, root, projectName, composeFile, envOverrides, "logs", "--no-color")
		t.Fatalf("docker compose up -d --build failed: %v\noutput:\n%s\nlogs:\n%s", err, out, logsOut)
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", webPort)
	httpClient := &http.Client{Timeout: 5 * time.Second}

	// Wait up to 120s for /healthz -> 200
	deadline := time.Now().Add(120 * time.Second)
	var lastHealthErr string
	healthy := false
	for time.Now().Before(deadline) {
		resp, err := httpClient.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				healthy = true
				break
			}
			lastHealthErr = fmt.Sprintf("status=%d", resp.StatusCode)
		} else {
			lastHealthErr = err.Error()
		}
		time.Sleep(1 * time.Second)
	}
	if !healthy {
		logsCtx, logsCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer logsCancel()
		psOut, _ := runDockerCompose(logsCtx, root, projectName, composeFile, envOverrides, "ps")
		logsOut, _ := runDockerCompose(logsCtx, root, projectName, composeFile, envOverrides, "logs", "--no-color")
		t.Fatalf("stack did not become healthy at %s/healthz within 120s (%s)\nps:\n%s\nlogs:\n%s", baseURL, lastHealthErr, psOut, logsOut)
	}

	// 1. Verify GET /healthz -> 200
	healthzResp, err := httpClient.Get(baseURL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = healthzResp.Body.Close()
	if healthzResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", healthzResp.StatusCode)
	}

	// 2. Verify GET / serves built React SPA (non-placeholder)
	spaResp, err := httpClient.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	spaBodyBytes, err := io.ReadAll(spaResp.Body)
	_ = spaResp.Body.Close()
	if err != nil {
		t.Fatalf("read GET / body: %v", err)
	}
	spaBody := string(spaBodyBytes)
	if spaResp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", spaResp.StatusCode)
	}
	if ct := spaResp.Header.Get("Content-Type"); !strings.Contains(strings.ToLower(ct), "text/html") {
		t.Fatalf("GET / Content-Type = %q, want text/html", ct)
	}
	if !strings.Contains(spaBody, `<div id="root">`) || !strings.Contains(spaBody, `/assets/`) || strings.Contains(spaBody, "Not implemented") {
		t.Fatalf("GET / did not serve built React SPA bundle: %s", spaBody)
	}

	// 3. Verify GET /api/v1/health JSON payload
	apiHealthResp, err := httpClient.Get(baseURL + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET /api/v1/health: %v", err)
	}
	apiHealthBytes, err := io.ReadAll(apiHealthResp.Body)
	_ = apiHealthResp.Body.Close()
	if err != nil {
		t.Fatalf("read /api/v1/health: %v", err)
	}
	if apiHealthResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/health status = %d, want 200, body=%s", apiHealthResp.StatusCode, string(apiHealthBytes))
	}
	var healthPayload struct {
		Status              string `json:"status"`
		Database            string `json:"database"`
		SeededUsers         int64  `json:"seeded_users"`
		SeededBusinessUnits int64  `json:"seeded_business_units"`
	}
	if err := json.Unmarshal(apiHealthBytes, &healthPayload); err != nil {
		t.Fatalf("decode /api/v1/health: %v (body=%s)", err, string(apiHealthBytes))
	}
	if healthPayload.Status != "ok" || healthPayload.Database != "connected" || healthPayload.SeededUsers < 10 || healthPayload.SeededBusinessUnits < 2 {
		t.Fatalf("unexpected /api/v1/health payload: %+v", healthPayload)
	}

	// 4. Verify POST /api/v1/auth/dev-login + GET /api/v1/me through Nginx proxy
	loginBody, _ := json.Marshal(map[string]string{"email": "dev.builder@example.com"})
	loginResp, err := httpClient.Post(baseURL+"/api/v1/auth/dev-login", "application/json", bytes.NewReader(loginBody))
	if err != nil {
		t.Fatalf("POST /api/v1/auth/dev-login: %v", err)
	}
	loginBytes, err := io.ReadAll(loginResp.Body)
	_ = loginResp.Body.Close()
	if err != nil {
		t.Fatalf("read dev-login body: %v", err)
	}
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/v1/auth/dev-login status = %d, want 200, body=%s", loginResp.StatusCode, string(loginBytes))
	}
	var loginPayload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(loginBytes, &loginPayload); err != nil || loginPayload.AccessToken == "" {
		t.Fatalf("invalid dev-login response: err=%v body=%s", err, string(loginBytes))
	}

	meReq, err := http.NewRequest(http.MethodGet, baseURL+"/api/v1/me", nil)
	if err != nil {
		t.Fatalf("new GET /api/v1/me request: %v", err)
	}
	meReq.Header.Set("Authorization", "Bearer "+loginPayload.AccessToken)
	meResp, err := httpClient.Do(meReq)
	if err != nil {
		t.Fatalf("GET /api/v1/me: %v", err)
	}
	meBytes, err := io.ReadAll(meResp.Body)
	_ = meResp.Body.Close()
	if err != nil {
		t.Fatalf("read /api/v1/me: %v", err)
	}
	if meResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/me status = %d, want 200, body=%s", meResp.StatusCode, string(meBytes))
	}
	var mePayload struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(meBytes, &mePayload); err != nil || mePayload.UserID != "usr-alpha-builder" {
		t.Fatalf("GET /api/v1/me user_id = %q, want usr-alpha-builder (body=%s)", mePayload.UserID, string(meBytes))
	}

	// 5. Verify unauthenticated POST /mcp is proxied to Go API and fails closed with 401 (not SPA fallback)
	mcpReq, err := http.NewRequest(http.MethodPost, baseURL+"/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	if err != nil {
		t.Fatalf("new POST /mcp request: %v", err)
	}
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpResp, err := httpClient.Do(mcpReq)
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	_ = mcpResp.Body.Close()
	if mcpResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /mcp status = %d, want 401", mcpResp.StatusCode)
	}
}
