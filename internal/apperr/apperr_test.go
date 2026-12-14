package apperr

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

func TestFromStatusTaxonomy(t *testing.T) {
	cases := []struct {
		status    int
		class     contract.ErrorClass
		retryable bool
	}{
		{400, contract.ClassHTTPStatus, false},
		{401, contract.ClassAuth, false},
		{403, contract.ClassAuth, false},
		{404, contract.ClassHTTPStatus, false},
		{410, contract.ClassHTTPStatus, false},
		{408, contract.ClassTimeout, true},
		{429, contract.ClassHTTPStatus, true},
		{451, contract.ClassUnsupported, false},
		{500, contract.ClassHTTPStatus, true},
		{502, contract.ClassHTTPStatus, true},
		{503, contract.ClassHTTPStatus, true},
		{504, contract.ClassHTTPStatus, true},
		{418, contract.ClassHTTPStatus, false},
		{599, contract.ClassHTTPStatus, true},
		{200, contract.ClassHTTPStatus, false},
	}
	for _, tc := range cases {
		e := FromStatus("op", tc.status)
		if e.Class != tc.class || e.Retryable != tc.retryable {
			t.Errorf("%d: clase %s retry %v", tc.status, e.Class, e.Retryable)
		}
		if !strings.HasPrefix(e.Code, "http.") {
			t.Errorf("%d: código %q", tc.status, e.Code)
		}
	}
}

func TestFromNetCategories(t *testing.T) {
	cases := []struct {
		name string
		err  error
		cls  contract.ErrorClass
		code string
	}{
		{"cancelado", context.Canceled, contract.ClassCancelled, "ctx.cancelled"},
		{"deadline", context.DeadlineExceeded, contract.ClassTimeout, "ctx.deadline"},
		{"dns", &net.DNSError{Err: "no such host", Name: "x", IsNotFound: true}, contract.ClassDNS, "dns.not_found"},
		{"eof", errors.New("unexpected EOF"), contract.ClassConnect, "net.body_incomplete"},
		{"refused", errors.New("connection refused"), contract.ClassConnect, "net.connect"},
		{"x509", errors.New("x509: certificate signed by unknown authority"), contract.ClassTLS, "tls.certificate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := FromNet("op", tc.err)
			if e == nil {
				t.Fatal("nil")
			}
			if e.Class != tc.cls || e.Code != tc.code {
				t.Fatalf("clase %s código %s", e.Class, e.Code)
			}
		})
	}
}

func TestFromNetUnderURLWrapper(t *testing.T) {
	inner := &net.DNSError{Err: "no such host", Name: "x", IsNotFound: true}
	e := FromNet("op", &url.Error{Op: "Get", URL: "http://x", Err: inner})
	if e.Class != contract.ClassDNS {
		t.Fatalf("clase %s", e.Class)
	}
}

func TestFromNetPreservesTypedError(t *testing.T) {
	orig := New(contract.ClassLimit, "op", "limit.bytes", false, "grande")
	if got := FromNet("op", orig); got != orig {
		t.Fatal("debía devolver el mismo error tipado")
	}
}

func TestRetryAfterRoundTrip(t *testing.T) {
	base := New(contract.ClassHTTPStatus, "op", "http.429", true, "tasa")
	wrapped := WithRetryAfter(base, 2500*time.Millisecond)
	if wrapped.Error() != base.Error() {
		t.Fatalf("mensaje: %q", wrapped.Error())
	}
	after, ok := AsRetryAfter(wrapped)
	if !ok || after != 2500*time.Millisecond {
		t.Fatalf("retry-after: %v %v", after, ok)
	}
	if got := AsError(wrapped); got != base {
		t.Fatal("errors.As debe encontrar el error tipado")
	}
	if _, ok := AsRetryAfter(base); ok {
		t.Fatal("sin indicación no hay retry-after")
	}
}

func TestRedactedNeverStoresRawURL(t *testing.T) {
	raw := "https://user:pass@host.test/secret/stream.ts?token=abc123"
	e := Redacted(contract.ClassConnect, "op", "net.connect", true, raw)
	for _, secret := range []string{"pass", "abc123", "secret"} {
		if strings.Contains(e.Detail, secret) {
			t.Fatalf("detail filtra %q: %s", secret, e.Detail)
		}
	}
	if !strings.Contains(e.Detail, "host.test") {
		t.Fatalf("el host se conserva: %s", e.Detail)
	}
}

func TestWrapKeepsCause(t *testing.T) {
	cause := errors.New("raíz")
	e := Wrap(contract.ClassFormat, "op", "format.unreadable", false, cause)
	if !errors.Is(e, cause) {
		t.Fatal("la cadena se rompió")
	}
	if e.Detail != "" {
		t.Fatal("Wrap no inventa detalle")
	}
}

func TestRetryableNilSafe(t *testing.T) {
	if Retryable(nil) {
		t.Fatal("nil no es reintentable")
	}
	if !Retryable(New(contract.ClassTimeout, "op", "net.timeout", true, "")) {
		t.Fatal("timeout debía ser reintentable")
	}
}
