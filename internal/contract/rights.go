package contract

import (
	"fmt"
	"strings"
)

// RightsState es el estado de condiciones de uso y permiso de redistribución de una
// fuente (SPEC §22.2 A-D9). Es un eje independiente de la capacidad técnica de
// validar el contenido: un canal puede alcanzar L5 y aun así no ser exportable.
type RightsState string

const (
	// RightsAuthorized: el operador registró permiso explícito de redistribución con
	// evidencia, fecha y alcance. No se infiere de HTTP 200, repo público ni ausencia
	// de autenticación.
	RightsAuthorized RightsState = "authorized"
	// RightsLicenseDeclared: una licencia o ToS declarada por la fuente permite la
	// redistribución bajo el alcance registrado.
	RightsLicenseDeclared RightsState = "license_declared"
	// RightsPermissionUnknown: no hay permiso declarado; falla cerrado y no exporta.
	RightsPermissionUnknown RightsState = "permission_unknown"
	// RightsRestricted: el permiso existe con restricciones que no cubren la
	// redistribución del M3U; no exporta.
	RightsRestricted RightsState = "restricted"
	// RightsProhibited: la fuente prohíbe la redistribución; no exporta.
	RightsProhibited RightsState = "prohibited"
	// RightsNotApplicable: entrada manual del operador fuera del alcance de A-D9
	// (el modo manual conserva su comportamiento); no autoriza fuentes descubiertas.
	RightsNotApplicable RightsState = "not_applicable"
)

// Valid informa si el estado pertenece a la enumeración cerrada de A-D9.
func (s RightsState) Valid() bool {
	switch s {
	case RightsAuthorized, RightsLicenseDeclared, RightsPermissionUnknown,
		RightsRestricted, RightsProhibited, RightsNotApplicable:
		return true
	}
	return false
}

// AllowsRedistribution informa si el estado permite reexportar contenido en el M3U.
// Solo authorized, license_declared y not_applicable lo permiten. restricted y
// prohibited no permiten redistribución; permission_unknown falla cerrado.
func (s RightsState) AllowsRedistribution() bool {
	switch s {
	case RightsAuthorized, RightsLicenseDeclared, RightsNotApplicable:
		return true
	}
	return false
}

// RightsRecord registra las condiciones de uso de una fuente con trazabilidad:
// fuente, evidencia, licencia, fecha, alcance, restricciones y estado. Un registro
// sin estado no es una declaración; se resuelve por defecto según el tipo de fuente.
type RightsRecord struct {
	State        RightsState `json:"state"`
	Source       string      `json:"source,omitempty"`
	Evidence     []string    `json:"evidence,omitempty"`
	License      string      `json:"license,omitempty"`
	Date         string      `json:"date,omitempty"`
	Scope        string      `json:"scope,omitempty"`
	Restrictions []string    `json:"restrictions,omitempty"`
}

// Declared informa si el registro contiene una declaración explícita de estado.
func (r RightsRecord) Declared() bool { return r.State != "" }

// Validate comprueba que el registro sea una declaración admisible. Una autorización
// o licencia declarada sin evidencia, fecha, alcance o licencia exigible no es
// válida: no se acepta una autorización incompleta o inventada.
func (r RightsRecord) Validate() error {
	if !r.State.Valid() {
		return fmt.Errorf("derechos: estado inválido %q", string(r.State))
	}
	switch r.State {
	case RightsAuthorized:
		if !hasNonEmpty(r.Evidence) {
			return fmt.Errorf("derechos: authorized requiere evidencia")
		}
		if strings.TrimSpace(r.Date) == "" {
			return fmt.Errorf("derechos: authorized requiere fecha")
		}
		if strings.TrimSpace(r.Scope) == "" {
			return fmt.Errorf("derechos: authorized requiere alcance")
		}
	case RightsLicenseDeclared:
		if strings.TrimSpace(r.License) == "" {
			return fmt.Errorf("derechos: license_declared requiere licencia")
		}
		if !hasNonEmpty(r.Evidence) {
			return fmt.Errorf("derechos: license_declared requiere evidencia")
		}
		if strings.TrimSpace(r.Date) == "" {
			return fmt.Errorf("derechos: license_declared requiere fecha")
		}
		if strings.TrimSpace(r.Scope) == "" {
			return fmt.Errorf("derechos: license_declared requiere alcance")
		}
	}
	return nil
}

// AllowsRedistribution informa si el registro es válido y su estado permite
// redistribución. Un registro inválido o no declarado nunca permite exportar.
func (r RightsRecord) AllowsRedistribution() bool {
	if err := r.Validate(); err != nil {
		return false
	}
	return r.State.AllowsRedistribution()
}

// ResolveRights completa el registro de una fuente y falla cerrado ante una
// declaración inválida o ausente. Las fuentes descubiertas sin declaración quedan en
// permission_unknown (nunca se infiere autorización a partir de su disponibilidad);
// las entradas manuales del operador quedan en not_applicable para preservar el modo
// manual sin alterar su contrato.
func ResolveRights(r RightsRecord, sourceLabel string, kind SourceKind) RightsRecord {
	if r.Source == "" {
		r.Source = sourceLabel
	}
	if !r.Declared() {
		if kind == SourceDiscovered {
			return RightsRecord{State: RightsPermissionUnknown, Source: r.Source}
		}
		return RightsRecord{State: RightsNotApplicable, Source: r.Source}
	}
	if err := r.Validate(); err != nil {
		return RightsRecord{
			State:        RightsPermissionUnknown,
			Source:       r.Source,
			Restrictions: []string{"declaración de derechos inválida: " + err.Error()},
		}
	}
	if kind == SourceDiscovered && r.State == RightsNotApplicable {
		// not_applicable describe solo entradas manuales del operador: no puede
		// usarse para saltar la compuerta de una fuente descubierta.
		return RightsRecord{
			State:        RightsPermissionUnknown,
			Source:       r.Source,
			Restrictions: []string{"not_applicable no autoriza fuentes descubiertas"},
		}
	}
	return r
}

// Redacted devuelve una copia con las referencias que sean URL redactadas por
// denegación (D6), para persistir el registro en procedencia sin filtrar secretos.
func (r RightsRecord) Redacted() RightsRecord {
	out := r
	out.Source = redactURLIn(out.Source)
	if r.Evidence != nil {
		out.Evidence = make([]string, len(r.Evidence))
		for i, e := range r.Evidence {
			out.Evidence[i] = redactURLIn(e)
		}
	}
	if r.Restrictions != nil {
		out.Restrictions = make([]string, len(r.Restrictions))
		for i, v := range r.Restrictions {
			out.Restrictions[i] = redactURLIn(v)
		}
	}
	return out
}

func hasNonEmpty(values []string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

// redactURLIn redacta todas las URL http(s) presentes en s, en cualquier orden.
// Antes se detenía en la primera y buscaba http:// antes que https://, dejando
// texto en claro cuando había varias URL o un https:// anterior.
func redactURLIn(s string) string {
	const (
		httpPrefix  = "http://"
		httpsPrefix = "https://"
	)
	var b strings.Builder
	i := 0
	for i < len(s) {
		hi := strings.Index(s[i:], httpPrefix)
		hsi := strings.Index(s[i:], httpsPrefix)
		next := -1
		switch {
		case hi < 0 && hsi < 0:
			b.WriteString(s[i:])
			return b.String()
		case hi < 0:
			next = i + hsi
		case hsi < 0:
			next = i + hi
		case hi < hsi:
			next = i + hi
		default:
			next = i + hsi
		}
		b.WriteString(s[i:next])
		end := len(s)
		if j := strings.IndexAny(s[next:], " \t\r\n"); j >= 0 {
			end = next + j
		}
		b.WriteString(Redact(s[next:end]))
		i = end
	}
	return b.String()
}
