// Package classify aplica la precedencia congelada de doc 02 §3 y la matriz de
// exportación D5. Es el único lugar que decide estados y exportación.
package classify

import (
	"strings"

	"scanneriptv/internal/contract"
)

// Códigos de evidencia que las capas superiores emiten.
const (
	CodeDRMDeclared      = "drm.declared"
	CodeSchemeRejected   = "scheme.rejected"
	CodeContainerUnsupp  = "container.unsupported"
	CodeStabilityFailed  = "stability.failed"
	CodeAdvanceOK        = "advance.ok"
	CodeAdvanceInsuffic  = "advance.insufficient_window"
	CodeAdvanceBudget    = "advance.budget_exhausted"
	CodeFormatUnreadable = "format.unreadable"
)

// Options configura la política.
type Options struct {
	IncludeWarnings bool // --include-warnings o export.include_warnings
	Strict          bool // --strict anula include_warnings
}

// Policy implementa contract.Policy.
type Policy struct {
	opt Options
}

// New construye la política.
func New(opt Options) Policy { return Policy{opt: opt} }

// Classify aplica la precedencia estricta. La primera regla que aplica gana.
func (p Policy) Classify(ev []contract.Evidence, ws []contract.Warning, err *contract.Error) (contract.State, contract.Level) {
	level := Level(ev)

	// Regla 1: DRM, esquema prohibido o contenedor fuera del perfil.
	if err != nil && err.Class == contract.ClassUnsupported {
		return contract.StateIncompatible, level
	}
	for _, e := range ev {
		switch e.Code {
		case CodeDRMDeclared, CodeSchemeRejected, CodeContainerUnsupp:
			return contract.StateIncompatible, level
		}
	}
	// Regla 2: autenticación.
	if err != nil && err.Class == contract.ClassAuth {
		return contract.StateAuthError, level
	}
	// Regla 3: cuerpo no interpretable o límite excedido.
	if err != nil && (err.Class == contract.ClassFormat || err.Class == contract.ClassLimit) {
		return contract.StateFormatError, level
	}
	// Regla 4: red agotada.
	if err != nil {
		switch err.Class {
		case contract.ClassDNS, contract.ClassConnect, contract.ClassTLS, contract.ClassTimeout:
			return contract.StateNetworkError, level
		}
	}
	// Regla 5: 404/410 persistentes.
	if err != nil && err.Class == contract.ClassHTTPStatus {
		if err.Code == "http.404" || err.Code == "http.410" {
			return contract.StateUnavailable, level
		}
		if err.Retryable {
			// 429/5xx agotados los reintentos: el proveedor no respondió bien. Es un
			// fallo transitorio de red del origen (doc 03 §3), no un cuerpo ilegible.
			return contract.StateNetworkError, level
		}
		// Otro status no reintentable no es una lista interpretable.
		return contract.StateFormatError, level
	}
	// Cancelación por señal: no es veredicto del canal.
	if err != nil && err.Class == contract.ClassCancelled {
		return contract.StateIndeterminate, level
	}
	// Regla 6: L5 alcanzado y falló después en la ventana de estabilidad.
	for _, e := range ev {
		if e.Code == CodeStabilityFailed {
			return contract.StateUnstable, level
		}
	}
	// Regla 7: sin L5 no hay estado funcional.
	if !HasLevel(ev, contract.LevelAdvance, true) {
		return contract.StateIndeterminate, level
	}
	// Reglas 8 y 9: L5 con o sin advertencias de reproducción.
	if HasPlaybackWarning(ws) {
		return contract.StateFunctionalWithWarnings, level
	}
	return contract.StateFunctional, level
}

// Export aplica la matriz D5. Un error o un estado no funcional nunca se exporta.
func (p Policy) Export(s contract.State) bool {
	switch s {
	case contract.StateFunctional:
		return true
	case contract.StateFunctionalWithWarnings:
		return p.opt.IncludeWarnings && !p.opt.Strict
	}
	return false
}

// ExportWithRights integra la capacidad técnica (D5) con el permiso de
// redistribución (A-D9). Un canal funcional sin derecho de redistribución no se
// exporta; el estado técnico no cambia por esta compuerta.
func (p Policy) ExportWithRights(s contract.State, rights contract.RightsRecord) bool {
	return p.Export(s) && rights.AllowsRedistribution()
}

// Level devuelve el nivel más alto alcanzado con evidencia correcta.
func Level(ev []contract.Evidence) contract.Level {
	var max contract.Level
	for _, e := range ev {
		if e.OK && e.Level > max && e.Level <= contract.LevelAdvance {
			max = e.Level
		}
	}
	return max
}

// HasLevel informa si un nivel aparece con el resultado pedido.
func HasLevel(ev []contract.Evidence, l contract.Level, ok bool) bool {
	for _, e := range ev {
		if e.Level == l && e.OK == ok {
			return true
		}
	}
	return false
}

// HasPlaybackWarning informa si hay al menos una advertencia que rebaja el canal.
func HasPlaybackWarning(ws []contract.Warning) bool {
	for _, w := range ws {
		if w.Class == contract.WarningPlayback {
			return true
		}
	}
	return false
}

// CodePrefixUnknown indica un código de evidencia fuera del vocabulario. Solo se usa
// en pruebas para detectar erratas.
func CodePrefixUnknown(code string) bool {
	if code == "" {
		return true
	}
	switch {
	case strings.HasPrefix(code, "dns."), strings.HasPrefix(code, "net."),
		strings.HasPrefix(code, "tls."), strings.HasPrefix(code, "http."),
		strings.HasPrefix(code, "detect."), strings.HasPrefix(code, "parse."),
		strings.HasPrefix(code, "structure."), strings.HasPrefix(code, "resources."),
		strings.HasPrefix(code, "probe."), strings.HasPrefix(code, "advance."),
		strings.HasPrefix(code, "stability."), strings.HasPrefix(code, "drm."),
		strings.HasPrefix(code, "scheme."), strings.HasPrefix(code, "container."),
		strings.HasPrefix(code, "format."), strings.HasPrefix(code, "budget."),
		strings.HasPrefix(code, "limit."), strings.HasPrefix(code, "source."),
		strings.HasPrefix(code, "epg."), strings.HasPrefix(code, "media."):
		return false
	}
	return true
}
