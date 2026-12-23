package e2e_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type composeConfigJSON struct {
	Services struct {
		API struct {
			Environment map[string]string `json:"environment"`
		} `json:"api"`
		Web struct {
			Ports []struct {
				HostIP    string `json:"host_ip"`
				Target    int    `json:"target"`
				Published string `json:"published"`
				Protocol  string `json:"protocol"`
			} `json:"ports"`
		} `json:"web"`
	} `json:"services"`
}

func minimalComposeEnv(baseEnv []string, overrides ...string) []string {
	safeExact := map[string]struct{}{
		"PATH":            {},
		"HOME":            {},
		"USER":            {},
		"LOGNAME":         {},
		"TMPDIR":          {},
		"TEMP":            {},
		"TMP":             {},
		"LANG":            {},
		"TERM":            {},
		"SHELL":           {},
		"XDG_RUNTIME_DIR": {},
		"XDG_CONFIG_HOME": {},
		"XDG_DATA_HOME":   {},
	}
	out := make([]string, 0, len(overrides)+12)
	for _, entry := range baseEnv {
		key, _, hasEq := strings.Cut(entry, "=")
		if !hasEq {
			continue
		}
		if _, ok := safeExact[key]; ok || strings.HasPrefix(key, "LC_") || strings.HasPrefix(key, "DOCKER_") {
			out = append(out, entry)
		}
	}
	return append(out, overrides...)
}

func stripEnvKeys(baseEnv []string, keys ...string) []string {
	drop := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		drop[k] = struct{}{}
	}
	out := make([]string, 0, len(baseEnv))
	for _, entry := range baseEnv {
		key, _, hasEq := strings.Cut(entry, "=")
		if !hasEq {
			continue
		}
		if _, found := drop[key]; found {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func TestP5_B2_ComposeProductionAndStagingFailFastWithoutSecrets(t *testing.T) {
	root := repoRootDir(t)
	composeFile := filepath.Join(root, "docker-compose.yml")

	// 1. Verify docker compose config renders empty JWT_SECRET and COOKIE_SECRET when unset.
	cfgEnv := minimalComposeEnv(
		os.Environ(),
		"APP_ENV=production",
		"JWT_SECRET=",
		"COOKIE_SECRET=",
	)
	cfgCtx, cfgCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cfgCancel()
	cfgOut, err := runDockerCompose(cfgCtx, root, "", composeFile, cfgEnv, "config", "--format", "json")
	if err != nil {
		t.Fatalf("docker compose config failed: %v", err)
	}
	if strings.Contains(cfgOut, "local-dev-jwt-secret") || strings.Contains(cfgOut, "local-dev-cookie-secret") {
		t.Fatalf("docker-compose config leaked hardcoded default secret")
	}
	var parsed composeConfigJSON
	if err := json.Unmarshal([]byte(cfgOut), &parsed); err != nil {
		t.Fatalf("unmarshal compose config json (len=%d): %v", len(cfgOut), err)
	}
	if got := parsed.Services.API.Environment["JWT_SECRET"]; got != "" {
		t.Fatalf("JWT_SECRET in compose config is non-empty (len=%d), want empty string", len(got))
	}
	if got := parsed.Services.API.Environment["COOKIE_SECRET"]; got != "" {
		t.Fatalf("COOKIE_SECRET in compose config is non-empty (len=%d), want empty string", len(got))
	}

	// 2. Build api image and verify staging/production fail fast (non-zero exit) without secrets.
	var rnd [4]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		t.Fatalf("rand project suffix: %v", err)
	}
	projectName := "sdlc-e2e-b2-" + hex.EncodeToString(rnd[:])
	cleanEnv := buildIsolatedComposeEnv(os.Environ(), 18080)

	t.Cleanup(func() {
		downCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := runDockerCompose(downCtx, root, projectName, composeFile, cleanEnv, "down", "-v", "--remove-orphans")
		if err != nil {
			t.Errorf("docker compose down -v --remove-orphans failed (%v): %s", err, out)
		}
	})

	buildCtx, buildCancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer buildCancel()
	if out, err := runDockerCompose(buildCtx, root, projectName, composeFile, cleanEnv, "build", "api"); err != nil {
		t.Fatalf("docker compose build api failed: %v\noutput:\n%s", err, out)
	}

	for _, envMode := range []string{"production", "staging"} {
		t.Run(envMode, func(t *testing.T) {
			runCtx, runCancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer runCancel()
			out, err := runDockerCompose(
				runCtx,
				root,
				projectName,
				composeFile,
				cleanEnv,
				"run", "--rm", "--no-deps",
				"-e", "APP_ENV="+envMode,
				"-e", "DATABASE_URL=postgres://x:y@postgres:5432/z?sslmode=disable",
				"-e", "JWT_SECRET=",
				"-e", "COOKIE_SECRET=",
				"api",
			)
			if err == nil {
				t.Fatalf("expected api container to fail fast in %s without secrets, but exited 0\noutput:\n%s", envMode, out)
			}
			if !strings.Contains(out, "JWT_SECRET") && !strings.Contains(out, "COOKIE_SECRET") {
				t.Fatalf("expected fail-fast error mentioning JWT_SECRET or COOKIE_SECRET in %s, got:\n%s", envMode, out)
			}
		})
	}
}

func TestP5_B3_ComposeDefaultPortBindsLoopbackOnly(t *testing.T) {
	root := repoRootDir(t)
	composeFile := filepath.Join(root, "docker-compose.yml")

	cleanEnv := minimalComposeEnv(os.Environ())
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cfgOut, err := runDockerCompose(ctx, root, "", composeFile, cleanEnv, "config", "--format", "json")
	if err != nil {
		t.Fatalf("docker compose config failed: %v", err)
	}

	var parsed composeConfigJSON
	if err := json.Unmarshal([]byte(cfgOut), &parsed); err != nil {
		t.Fatalf("unmarshal compose config json (len=%d): %v", len(cfgOut), err)
	}
	if len(parsed.Services.Web.Ports) == 0 {
		t.Fatalf("expected web service to publish at least one port, got 0")
	}
	port := parsed.Services.Web.Ports[0]
	if port.HostIP != "127.0.0.1" {
		t.Fatalf("web port host_ip = %q, want %q", port.HostIP, "127.0.0.1")
	}
	if port.Target != 80 || port.Published != "8080" {
		t.Fatalf("unexpected default web port mapping: target=%d published=%q", port.Target, port.Published)
	}
}

func TestP5_B4_DockerE2EEnvIsolatesHostDatabaseURL(t *testing.T) {
	root := repoRootDir(t)
	composeFile := filepath.Join(root, "docker-compose.yml")

	hostEnv := append(
		stripEnvKeys(os.Environ(), "DATABASE_URL", "POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB", "JWT_SECRET", "COOKIE_SECRET", "WEB_BIND_HOST", "WEB_PORT", "OIDC_CLIENT_SECRET"),
		"DATABASE_URL=postgres://external-prod.invalid:5432/prod?sslmode=require",
		"POSTGRES_USER=external_prod_user",
		"POSTGRES_PASSWORD=external_prod_pw",
		"POSTGRES_DB=external_prod_db",
		"JWT_SECRET=host-leaked-jwt-secret-value-123456",
		"COOKIE_SECRET=host-leaked-cookie-secret-value-123456",
		"OIDC_CLIENT_SECRET=host-leaked-oidc-secret",
		"WEB_BIND_HOST=0.0.0.0",
		"WEB_PORT=9999",
	)

	isolatedEnv := buildIsolatedComposeEnv(hostEnv, 19090)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfgOut, err := runDockerCompose(ctx, root, "", composeFile, isolatedEnv, "config", "--format", "json")
	if err != nil {
		t.Fatalf("docker compose config failed: %v", err)
	}

	for _, forbidden := range []string{
		"external-prod.invalid",
		"external_prod_user",
		"external_prod_pw",
		"external_prod_db",
		"host-leaked-jwt-secret",
		"host-leaked-cookie-secret",
		"host-leaked-oidc-secret",
	} {
		if strings.Contains(cfgOut, forbidden) {
			t.Fatalf("isolated compose config leaked host env %q", forbidden)
		}
	}

	var parsed composeConfigJSON
	if err := json.Unmarshal([]byte(cfgOut), &parsed); err != nil {
		t.Fatalf("unmarshal compose config json (len=%d): %v", len(cfgOut), err)
	}
	wantDB := "postgres://sdlc_e2e:sdlc_e2e_pw@postgres:5432/sdlc_e2e?sslmode=disable"
	if got := parsed.Services.API.Environment["DATABASE_URL"]; got != wantDB {
		t.Fatalf("api DATABASE_URL = %q, want %q", got, wantDB)
	}
	if len(parsed.Services.Web.Ports) == 0 || parsed.Services.Web.Ports[0].HostIP != "127.0.0.1" || parsed.Services.Web.Ports[0].Published != "19090" {
		t.Fatalf("unexpected web ports after isolation: %+v", parsed.Services.Web.Ports)
	}
}
