package discovery

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"sync"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// ProviderSettings agrupa los límites de red configurables de un proveedor. Todos
// provienen de `discovery.*`; el CLI los inyecta. Un valor cero toma el default
// documentado, nunca un literal escondido en la ruta de producción.
type ProviderSettings struct {
	// DNSTimeout, ConnectTimeout y TLSTimeout son las fases de red, provenientes de
	// `transport.*`. Cero significa "usa RequestTimeout" (solo construcción directa
	// en pruebas: el CLI siempre las configura).
	AllowLoopback  bool // solo desde transport.allow_loopback (pruebas/entorno controlado)
	DNSTimeout     time.Duration
	ConnectTimeout time.Duration
	TLSTimeout     time.Duration
	// RequestTimeout es el tiempo máximo de una solicitud (lectura incluida).
	RequestTimeout time.Duration
	// MaxRedirects acota la cadena de redirecciones del proveedor.
	MaxRedirects int
	// RetryMaxAttempts es el número total de intentos (1 = sin reintento).
	RetryMaxAttempts int
	// RetryBase, RetryFactor, RetryJitter y RetryCap definen el backoff
	// exponencial con jitter; todos provienen de `discovery.retry_backoff`.
	RetryBase   time.Duration
	RetryFactor float64
	RetryJitter float64
	RetryCap    time.Duration
	// RetrySeed hace reproducible el jitter en pruebas.
	RetrySeed int64
	// RobotsCacheTTL proviene de discovery.robots_cache_ttl; cero usa el default
	// documentado (DefaultRobotsTTL), nunca un literal en la ruta de producción.
	RobotsCacheTTL time.Duration
}

// providerTransportSettings traduce la configuración a los límites del transporte.
// Cada fase sale de `transport.*`; solo una construcción directa con valores en cero
// (pruebas) cae al timeout total de la solicitud. No hay literales por fase en la
// ruta de producción.
func providerTransportSettings(s ProviderSettings, userAgent string) transport.Settings {
	read := s.RequestTimeout
	if read <= 0 {
		read = 10 * time.Second // default documentado de discovery.request_timeout
	}
	phase := func(d time.Duration) time.Duration {
		if d <= 0 || d > read {
			return read
		}
		return d
	}
	return transport.Settings{
		AllowLoopback: s.AllowLoopback,
		DNS:           phase(s.DNSTimeout),
		Connect:       phase(s.ConnectTimeout),
		TLS:           phase(s.TLSTimeout),
		Read:          read,
		MaxRedirects:  s.MaxRedirects,
		UserAgent:     userAgent,
	}
}

// retryState ejecuta la política única de 02 §4.1 en la capa que hizo la solicitud:
// backoff exponencial `Base·Factorⁿ` con jitter `±Jitter·d`, acotado por intentos y por
// cancelación. Es la misma forma que aplica el crawler, sin reintento en el orquestador.
type retryState struct {
	attempts int
	base     time.Duration
	factor   float64
	jitter   float64
	cap      time.Duration
	rng      *rand.Rand
	mu       sync.Mutex
}

func newRetryState(s ProviderSettings) retryState {
	attempts := s.RetryMaxAttempts
	if attempts < 1 {
		attempts = 1
	}
	base := s.RetryBase
	if base <= 0 {
		base = time.Second
	}
	factor := s.RetryFactor
	if factor <= 0 {
		factor = 2
	}
	jitter := s.RetryJitter
	if jitter < 0 {
		jitter = 0
	}
	capd := s.RetryCap
	if capd < base {
		capd = 30 * time.Second
		if capd < base {
			capd = base
		}
	}
	return retryState{
		attempts: attempts,
		base:     base,
		factor:   factor,
		jitter:   jitter,
		cap:      capd,
		rng:      rand.New(rand.NewSource(s.RetrySeed)),
	}
}

func (r *retryState) backoff(attempt int) time.Duration {
	d := float64(r.base) * math.Pow(r.factor, float64(attempt-1))
	if d <= 0 || d > float64(r.cap) {
		d = float64(r.cap)
	}
	if d <= 0 {
		return 0
	}
	if r.jitter > 0 {
		r.mu.Lock()
		delta := (r.rng.Float64()*2 - 1) * r.jitter * d
		r.mu.Unlock()
		d += delta
	}
	return time.Duration(d)
}

func (r *retryState) sleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// doProviderGet ejecuta una solicitud con la política de reintentos del proveedor.
// Solo reintenta errores tipados reintentables (dns, connect, tls, timeout, 5xx);
// una cuota agotada, auth o format se devuelven de inmediato. La clasificación de
// una respuesta no-2xx la decide el proveedor con classify, que ya observó la cuota.
func doProviderGet(
	ctx context.Context,
	retry *retryState,
	get func(context.Context, contract.FetchRequest) (*contract.FetchResponse, error),
	req contract.FetchRequest,
	classify func(*contract.FetchResponse) error,
) (*contract.FetchResponse, error) {
	var last error
	for attempt := 1; attempt <= retry.attempts; attempt++ {
		resp, err := get(ctx, req)
		if err != nil {
			last = classifyProviderError(err)
		} else if resp.Status >= 400 {
			_ = resp.Body.Close()
			last = classify(resp)
		} else {
			return resp, nil
		}
		ce := apperr.AsError(last)
		if ce == nil || !ce.Retryable || attempt >= retry.attempts || ctx.Err() != nil {
			return nil, last
		}
		if !retry.sleep(ctx, retry.backoff(attempt)) {
			return nil, NewError(contract.ClassCancelled, "provider", "ctx.cancelled", false, "", ctx.Err())
		}
	}
	return nil, last
}

// bodyReadError conserva la clase tipada de un corte de cuerpo: un timeout de
// lectura sigue siendo timeout y una cancelación sigue siendo cancelación. Solo un
// fallo no tipado se informa como connect.
func bodyReadError(err error) *contract.Error {
	var ce *contract.Error
	if errors.As(err, &ce) {
		if ce.Class == contract.ClassTimeout || ce.Class == contract.ClassCancelled {
			return ce
		}
	}
	return NewError(contract.ClassConnect, "provider", "body.incomplete", true,
		"cuerpo de respuesta incompleto", err)
}
