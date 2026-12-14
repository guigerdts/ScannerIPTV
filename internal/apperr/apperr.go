// Package apperr construye y clasifica contract.Error. El error describe la causa;
// el clasificador decide el estado. Ningún paquete de transporte asigna estados.
package apperr

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"scanneriptv/internal/contract"
)

// New construye un error tipado.
func New(class contract.ErrorClass, op, code string, retryable bool, detail string) *contract.Error {
	return &contract.Error{Class: class, Op: op, Code: code, Retryable: retryable, Detail: detail}
}

// Wrap envuelve una causa preservando la cadena de errores.
func Wrap(class contract.ErrorClass, op, code string, retryable bool, err error) *contract.Error {
	return &contract.Error{Class: class, Op: op, Code: code, Retryable: retryable, Err: err}
}

// Redacted envuelve una causa cuya descripción podría contener secretos: guarda solo el
// código y una URL redactada, nunca el mensaje crudo.
func Redacted(class contract.ErrorClass, op, code string, retryable bool, rawURL string) *contract.Error {
	return &contract.Error{Class: class, Op: op, Code: code, Retryable: retryable, Detail: contract.Redact(rawURL)}
}

// RetryAfterError añade la indicación Retry-After de un 429/503.
// No embebe *contract.Error: el campo se llamaría Error y taparía el método Error().
type RetryAfterError struct {
	Cause *contract.Error
	After time.Duration
}

// Error delega en el error tipado.
func (e *RetryAfterError) Error() string { return e.Cause.Error() }

// RetryAfter implementa la interfaz consultada por la capa de reintentos.
func (e *RetryAfterError) RetryAfter() time.Duration { return e.After }

// Unwrap devuelve el error tipado para que errors.As lo encuentre en la cadena.
func (e *RetryAfterError) Unwrap() error { return e.Cause }

// WithRetryAfter envuelve un error con su espera indicada por el servidor.
func WithRetryAfter(e *contract.Error, after time.Duration) error {
	return &RetryAfterError{Cause: e, After: after}
}

// AsRetryAfter extrae la espera indicada por el servidor, si existe.
func AsRetryAfter(err error) (time.Duration, bool) {
	var ra interface{ RetryAfter() time.Duration }
	if errors.As(err, &ra) {
		return ra.RetryAfter(), true
	}
	return 0, false
}

// AsError extrae el contract.Error de una cadena de errores.
func AsError(err error) *contract.Error {
	var ce *contract.Error
	if errors.As(err, &ce) {
		return ce
	}
	return nil
}

// FromStatus traduce un status HTTP a la taxonomía aprobada (doc 03 §3).
func FromStatus(op string, status int) *contract.Error {
	code := fmt.Sprintf("http.%d", status)
	switch status {
	case 400:
		return New(contract.ClassHTTPStatus, op, code, false, "petición inválida")
	case 401, 403:
		return New(contract.ClassAuth, op, code, false, "credenciales o autorización rechazadas")
	case 404, 410:
		return New(contract.ClassHTTPStatus, op, code, false, "recurso persistente ausente")
	case 408, 425:
		return New(contract.ClassTimeout, op, code, true, "timeout transitorio declarado")
	case 429:
		return New(contract.ClassHTTPStatus, op, code, true, "límite de tasa del proveedor")
	case 451:
		return New(contract.ClassUnsupported, op, code, false, "restricción legal")
	case 500, 502, 503, 504:
		return New(contract.ClassHTTPStatus, op, code, true, "error del proveedor")
	}
	if status >= 400 && status < 500 {
		return New(contract.ClassHTTPStatus, op, code, false, "status no reintentable")
	}
	if status >= 500 {
		return New(contract.ClassHTTPStatus, op, code, true, "status del proveedor")
	}
	return New(contract.ClassHTTPStatus, op, code, false, "status inesperado")
}

// FromNet clasifica un error de red de la biblioteca estándar.
func FromNet(op string, err error) *contract.Error {
	if err == nil {
		return nil
	}
	var ce *contract.Error
	if errors.As(err, &ce) {
		return ce
	}
	switch {
	case errors.Is(err, context.Canceled):
		return Wrap(contract.ClassCancelled, op, "ctx.cancelled", false, err)
	case errors.Is(err, context.DeadlineExceeded):
		return Wrap(contract.ClassTimeout, op, "ctx.deadline", true, err)
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		code := "dns.failure"
		retry := true
		if dnsErr.IsNotFound {
			code, retry = "dns.not_found", false
		}
		return Wrap(contract.ClassDNS, op, code, retry, dnsErr)
	}
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return Wrap(contract.ClassTLS, op, "tls.certificate", false, err)
	}
	var unknownAuth x509.UnknownAuthorityError
	if errors.As(err, &unknownAuth) {
		return Wrap(contract.ClassTLS, op, "tls.unknown_authority", false, err)
	}
	var hostErr x509.HostnameError
	if errors.As(err, &hostErr) {
		return Wrap(contract.ClassTLS, op, "tls.hostname", false, err)
	}
	var invalidCert x509.CertificateInvalidError
	if errors.As(err, &invalidCert) {
		return Wrap(contract.ClassTLS, op, "tls.invalid_certificate", false, err)
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		// La causa del url.Error ya viene envuelta; se clasifica hacia adentro.
		inner := FromNet(op, urlErr.Err)
		if inner != nil {
			return inner
		}
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return Wrap(contract.ClassTimeout, op, "net.timeout", true, err)
		}
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "certificate"), strings.Contains(msg, "x509"):
		return Wrap(contract.ClassTLS, op, "tls.certificate", false, err)
	case strings.Contains(msg, "handshake"):
		return Wrap(contract.ClassTLS, op, "tls.handshake", true, err)
	case strings.Contains(msg, "connection refused"),
		strings.Contains(msg, "connection reset"),
		strings.Contains(msg, "broken pipe"),
		strings.Contains(msg, "no route to host"):
		return Wrap(contract.ClassConnect, op, "net.connect", true, err)
	case strings.Contains(msg, "unexpected eof"),
		strings.Contains(msg, "eof"):
		// El enum de ErrorClass no tiene una clase "network": el cuerpo incompleto es un
		// fallo de conexión transitorio (hallazgo H-01 del informe de Fase 2).
		return Wrap(contract.ClassConnect, op, "net.body_incomplete", true, err)
	}
	return Wrap(contract.ClassInternal, op, "internal", false, err)
}

// Retryable informa si la causa admite reintento automático.
func Retryable(e *contract.Error) bool {
	return e != nil && e.Retryable
}
