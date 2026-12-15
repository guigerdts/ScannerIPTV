package discovery

import (
	"strings"

	"scanneriptv/internal/contract"
)

// resolveSourceRights busca la declaración del operador para una fuente por sus
// claves exactas: huella de fuente, URL canónica, URL final o etiqueta redactada.
// Las claves más precisas se consultan primero. Sin declaración se devuelve el
// registro vacío para que ResolveRights aplique el default fail-closed.
func resolveSourceRights(decls map[string]contract.RightsRecord, keys ...string) contract.RightsRecord {
	if len(decls) == 0 {
		return contract.RightsRecord{}
	}
	for _, k := range keys {
		if k == "" {
			continue
		}
		if r, ok := decls[k]; ok {
			return r
		}
	}
	return contract.RightsRecord{}
}

// rightsEvidence traduce el registro de derechos al vocabulario acotado de
// evidencia de procedencia, con D6 aplicado y valores recortados al máximo
// permitido por NewRecord.
func rightsEvidence(r contract.RightsRecord) map[string]string {
	r = r.Redacted()
	out := map[string]string{"rights_state": string(r.State)}
	put := func(k, v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		out[k] = clipEvidence(v)
	}
	put("rights_license", r.License)
	put("rights_date", r.Date)
	put("rights_scope", r.Scope)
	put("rights_source", r.Source)
	if len(r.Evidence) > 0 {
		put("rights_evidence", strings.Join(r.Evidence, "; "))
	}
	if len(r.Restrictions) > 0 {
		put("rights_restrictions", strings.Join(r.Restrictions, "; "))
	}
	return out
}

// clipEvidence recorta un valor al techo de evidencia de procedencia (512 bytes),
// sin partir una secuencia UTF-8.
func clipEvidence(s string) string {
	const max = maxEvidenceValue
	if len(s) <= max {
		return s
	}
	cut := max - 3
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "..."
}
