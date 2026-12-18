package catalog

import (
	"bytes"
	"encoding/json"
	"strings"

	"scanneriptv/internal/contract"
)

// sanitizeJSON redacts URL-like strings and sensitive keys recursively before a
// JSON artifact or evidence blob is stored in the catalog. The catalog is a
// queryable index: full URLs are allowed only in channel_endpoints.url (D-A4).
func sanitizeJSON(data []byte) (string, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return "", nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", err
	}
	v = sanitizeValue(v)
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func sanitizeValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if isSensitiveKey(k) {
				t[k] = "***"
				continue
			}
			t[k] = sanitizeValue(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = sanitizeValue(t[i])
		}
		return t
	case string:
		return sanitizeText(t)
	default:
		return v
	}
}

func sanitizeStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if isSensitiveKey(k) {
			out[k] = "***"
			continue
		}
		out[k] = sanitizeText(v)
	}
	return out
}

func sanitizeText(s string) string {
	if strings.Contains(s, "://") {
		return contract.Redact(s)
	}
	return s
}

func isSensitiveKey(k string) bool {
	l := strings.ToLower(k)
	return strings.Contains(l, "password") || strings.Contains(l, "secret") || strings.Contains(l, "token")
}
