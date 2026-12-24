package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

const pkceCookieName = "sdlc_oidc_pkce"

type pkceCookiePayload struct {
	State    string `json:"state"`
	Verifier string `json:"verifier"`
	Exp      int64  `json:"exp"`
}

func (h *AuthHandler) signPKCECookie(p pkceCookiePayload) (string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, h.cfg.CookieSecret)
	_, _ = mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig, nil
}

func (h *AuthHandler) verifyPKCECookie(val string) (pkceCookiePayload, error) {
	parts := strings.Split(val, ".")
	if len(parts) != 2 {
		return pkceCookiePayload{}, errors.New("malformed pkce cookie")
	}
	mac := hmac.New(sha256.New, h.cfg.CookieSecret)
	_, _ = mac.Write([]byte(parts[0]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(expectedSig)) != 1 {
		return pkceCookiePayload{}, errors.New("invalid pkce cookie signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return pkceCookiePayload{}, err
	}
	var p pkceCookiePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return pkceCookiePayload{}, err
	}
	if p.State == "" || p.Verifier == "" || time.Now().UTC().Unix() > p.Exp {
		return pkceCookiePayload{}, errors.New("expired or incomplete pkce cookie")
	}
	return p, nil
}

func (h *AuthHandler) isCookieSecure(r *http.Request) bool {
	return h.cfg.CookieSecure ||
		strings.EqualFold(strings.TrimSpace(h.cfg.AppEnv), "production") ||
		(r != nil && (r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")))
}

func clearPKCECookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     pkceCookieName,
		Value:    "",
		Path:     "/api/v1/auth/google",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
