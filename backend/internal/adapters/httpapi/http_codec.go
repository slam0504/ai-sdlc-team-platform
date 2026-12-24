package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
)

const maxRequestBodyBytes = 1 << 20

func readLimitedBody(body io.Reader) ([]byte, error) {
	rawBody, err := io.ReadAll(io.LimitReader(body, maxRequestBodyBytes+1))
	if err != nil {
		return nil, errorsx.Wrap(errorsx.CodeInvalidArgument, "failed to read request body", err)
	}
	if len(rawBody) > maxRequestBodyBytes {
		return nil, &payloadTooLargeError{limitBytes: maxRequestBodyBytes}
	}
	return rawBody, nil
}

func parseWriteHeaders(r *http.Request) (int64, string, error) {
	ver, err := txkit.ParseIfMatchVersion(r.Header.Get("If-Match"))
	if err != nil {
		return 0, "", err
	}
	idemKey, err := txkit.ParseIdempotencyUUID(r.Header.Get("Idempotency-Key"))
	if err != nil {
		return 0, "", err
	}
	return ver, idemKey, nil
}

func hashRequestBody(raw []byte) string {
	canon, err := txkit.CanonicalJSON(raw)
	if err != nil {
		canon = bytes.TrimSpace(raw)
	}
	sum := sha256.Sum256(canon)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validateStrictJSONObject(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errorsx.New(errorsx.CodeInvalidArgument, "request body is required")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid JSON request body", err)
	}
	if tok != json.Delim('{') {
		return errorsx.New(errorsx.CodeInvalidArgument, "request body must be a JSON object")
	}
	if err := validateStrictJSONObjectBody(dec); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errorsx.New(errorsx.CodeInvalidArgument, "request body must contain a single JSON value")
	}
	return nil
}

func validateStrictJSONObjectBody(dec *json.Decoder) error {
	seen := make(map[string]struct{})
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid JSON request body", err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return errorsx.New(errorsx.CodeInvalidArgument, "invalid JSON object key")
		}
		lowerKey := strings.ToLower(key)
		if _, dup := seen[lowerKey]; dup {
			return errorsx.New(errorsx.CodeInvalidArgument, fmt.Sprintf("duplicate or ambiguous JSON key %q", key))
		}
		seen[lowerKey] = struct{}{}
		if err := validateStrictJSONValue(dec); err != nil {
			return err
		}
	}
	endTok, err := dec.Token()
	if err != nil || endTok != json.Delim('}') {
		return errorsx.New(errorsx.CodeInvalidArgument, "invalid JSON object terminator")
	}
	return nil
}

func validateStrictJSONValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid JSON request body", err)
	}
	switch tok {
	case json.Delim('{'):
		return validateStrictJSONObjectBody(dec)
	case json.Delim('['):
		for dec.More() {
			if err := validateStrictJSONValue(dec); err != nil {
				return err
			}
		}
		endTok, err := dec.Token()
		if err != nil || endTok != json.Delim(']') {
			return errorsx.New(errorsx.CodeInvalidArgument, "invalid JSON array terminator")
		}
		return nil
	default:
		return nil
	}
}

func decodeStrictJSON(raw []byte, dst any) (string, error) {
	if err := validateStrictJSONObject(raw); err != nil {
		return "", err
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return "", errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid JSON request body", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "request body must contain a single JSON value")
	}
	canonStruct, err := json.Marshal(dst)
	if err != nil {
		return "", errorsx.Wrap(errorsx.CodeInternal, "marshal canonical request", err)
	}
	return hashRequestBody(canonStruct), nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
