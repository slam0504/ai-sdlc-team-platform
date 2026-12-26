package e2e_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

// @bdd-scenario S2_S06_1
func TestS2_S06_1_DockerComposeStage2MigrationAPIAndSPA(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S2_S06_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS2_S06_1_DockerComposeStage2MigrationAPIAndSPA",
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
	projectName := "sdlc-s2-e2e-" + hex.EncodeToString(rnd[:])
	webPort := allocateFreePort(t)
	envOverrides := buildIsolatedComposeEnv(os.Environ(), webPort)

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
	httpClient := &http.Client{Timeout: 10 * time.Second}

	deadline := time.Now().Add(120 * time.Second)
	healthy := false
	for time.Now().Before(deadline) {
		resp, err := httpClient.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				healthy = true
				break
			}
		}
		time.Sleep(1 * time.Second)
	}
	if !healthy {
		t.Fatalf("compose stack did not become healthy at %s/healthz", baseURL)
	}

	spaResp, err := httpClient.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	spaBody, _ := io.ReadAll(spaResp.Body)
	_ = spaResp.Body.Close()
	// AC-ASSERT: S2_S06_1 Docker Compose 啟動後 GET / 回傳 HTTP 200 並載入前端 SPA
	if spaResp.StatusCode != http.StatusOK || !strings.Contains(string(spaBody), `<div id="root">`) {
		t.Fatalf("GET / status=%d body=%s", spaResp.StatusCode, string(spaBody))
	}

	loginRaw, _ := json.Marshal(map[string]string{"email": "eason.seller@example.com"})
	loginResp, err := httpClient.Post(baseURL+"/api/v1/auth/dev-login", "application/json", bytes.NewReader(loginRaw))
	if err != nil {
		t.Fatalf("dev-login: %v", err)
	}
	loginBody, _ := io.ReadAll(loginResp.Body)
	_ = loginResp.Body.Close()
	var loginOut struct {
		AccessToken string `json:"access_token"`
	}
	if loginResp.StatusCode != http.StatusOK || json.Unmarshal(loginBody, &loginOut) != nil || loginOut.AccessToken == "" {
		t.Fatalf("dev-login failed: status=%d body=%s", loginResp.StatusCode, string(loginBody))
	}

	doAuth := func(method, path string, headers map[string]string, body any) (int, []byte) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, baseURL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+loginOut.AccessToken)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	stOv, bodyOv := doAuth(http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", nil, nil)
	stOps, bodyOps := doAuth(http.MethodGet, "/api/v1/business-units/bu-alpha/ops/feedback", nil, nil)
	stPlan, bodyPlan := doAuth(http.MethodPost, "/api/v1/business-units/bu-alpha/plans", map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{"title": "Compose E2E Plan", "goal": "Verify 002 migration and Stage 2 API"})

	var created struct {
		PlanID string `json:"plan_id"`
	}
	_ = json.Unmarshal(bodyPlan, &created)
	stPrev := 0
	var bodyPrev []byte
	if created.PlanID != "" {
		stPrev, bodyPrev = doAuth(http.MethodGet, "/api/v1/business-units/bu-alpha/plans/"+created.PlanID+"/impact-preview", nil, nil)
	}

	// AC-ASSERT: S2_S06_1 Docker Compose 套用 002 migration 後 Workspace、Ops Feedback、Plans 與 Impact Preview API 皆回應成功
	if stOv != http.StatusOK || stOps != http.StatusOK || !strings.Contains(string(bodyOps), "fb-bu-alpha-001") ||
		stPlan != http.StatusCreated || stPrev != http.StatusOK {
		t.Fatalf("Stage 2 Compose API failed: ov=%d (%s) ops=%d (%s) plan=%d (%s) prev=%d (%s)",
			stOv, string(bodyOv), stOps, string(bodyOps), stPlan, string(bodyPlan), stPrev, string(bodyPrev))
	}
}
