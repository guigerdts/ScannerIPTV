package discovery

import (
	"context"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/source"
)

// IPTVChannel es la entidad de canal existente (01 §2). Se reutiliza por alias, sin
// re-declarar campos ni su clave de dedupe: el canal no cambia en Fase 1 bis.
type IPTVChannel = contract.Channel

// DiscoveredSource es la fuente aceptada por el motor (01 §2). Su identidad es la
// huella de la URL canónica (`url_fingerprint`); `RawURL` es la referencia byte a byte
// que necesita el validador y solo vive en memoria. No transporta ningún estado de
// validación ni veredicto: eso es de `classify`.
type DiscoveredSource struct {
	SourceID   string // url_fingerprint de la URL canónica (06 §7)
	RawURL     string // URL raw byte a byte; nunca se persiste sin redactar
	Label      string // forma redactada para informes
	RunID      string
	Depth      int
	ProviderID string
	QueryID    string
	Lineage    []ReferenceEdge // caminos que justifican la fuente (I-D2)
	// Rights son las condiciones de uso resueltas para la fuente (A-D9). Sin
	// declaración del operador quedan en permission_unknown: la disponibilidad
	// pública no se interpreta como permiso de redistribución.
	Rights contract.RightsRecord
}

// DiscoveredSourceID es el `SourceID` con el que el run registra una fuente hallada:
// el único valor de enum autorizado, sin campos nuevos y sin cambiar `contract`.
func DiscoveredSourceID(ref string) contract.SourceID {
	return contract.SourceID{
		Kind:   contract.SourceDiscovered,
		Label:  contract.Redact(ref),
		Digest: contract.Fingerprint(ref),
	}
}

// Ingest convierte una fuente descubierta y sus canales listos para validación en
// entradas para el validador existente.
//
// Precondiciones: la fuente tiene identidad y al menos un camino de procedencia
// (I-D2); los canales ya recorrieron el eje D hasta `ready_for_validation`.
//
// Postcondiciones: cada canal recibe su `SourceID` con `SourceKind=discovered` y se
// produce un `source.Input` por canal, en el mismo orden, sin deduplicar. No se asigna
// ningún `contract.State`: el veredicto lo produce `classify`. Por fuente la ingesta es
// atómica: una cancelación no devuelve un lote parcial.
func Ingest(ctx context.Context, src DiscoveredSource, chans []IPTVChannel) ([]source.Input, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if src.SourceID == "" {
		return nil, apperr.New(contract.ClassInternal, "ingest", "ingest.source_id", false,
			"la fuente descubierta no tiene huella de identidad")
	}
	if src.RawURL == "" {
		return nil, apperr.New(contract.ClassInternal, "ingest", "ingest.source_url", false,
			"la fuente descubierta no tiene referencia raw")
	}
	if err := CheckLineage(contract.Fingerprint(src.RawURL), src.Lineage); err != nil {
		return nil, err
	}

	inputs := make([]source.Input, 0, len(chans))
	for i := range chans {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ref := chans[i].URL
		if ref == "" {
			ref = chans[i].RawURL
		}
		if ref == "" {
			return nil, apperr.New(contract.ClassInternal, "ingest", "ingest.channel_url", false,
				"canal sin referencia")
		}
		chans[i].Source = DiscoveredSourceID(ref)
		inputs = append(inputs, source.Input{Ref: ref, Headers: chans[i].HTTP, Rights: src.Rights})
	}
	return inputs, nil
}
