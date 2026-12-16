// Package w3u clasifica los documentos W3U como un formato no soportado, con un
// motivo explícito. W3U no condiciona el cierre del producto ni exige un adaptador,
// muestras o documentación externa: se reconoce para rechazarlo con precisión y
// nunca se declara soportado (D8, doc 03 §8.1).
package w3u

import (
	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/detect"
)

// FormatState documenta en el código el estado del formato, no en un comentario.
type FormatState string

const (
	// FormatUnsupported es el único estado válido: no hay especificación pública
	// estable ni adaptador implementado y probado.
	FormatUnsupported FormatState = "unsupported"
)

// Status describe la clasificación del formato W3U.
type Status struct {
	Format   FormatState
	Reason   string
	Evidence string
}

// Current devuelve la clasificación real y comprobable: formato no soportado.
func Current() Status {
	return Status{
		Format:   FormatUnsupported,
		Reason:   "formato no soportado: no hay especificación pública estable ni adaptador implementado ni probado",
		Evidence: "SPEC.md §4.1/§11; docs/fase-1/03-reglas-de-funcionamiento.md §8.1",
	}
}

// UnsupportedError es el error tipado que se devuelve al pedir soporte W3U.
func UnsupportedError() *contract.Error {
	return apperr.New(contract.ClassUnsupported, "w3u", "w3u.unsupported", false,
		"W3U es un formato no soportado: no hay especificación verificable ni adaptador implementado")
}

// Detect sólo reconoce la firma declarada de un documento W3U para poder rechazarlo
// con precisión, sin afirmar que se sabe interpretarlo. Delega en la firma única del
// detector para que descubrimiento y validación no clasifiquen distinto el mismo byte.
func Detect(head []byte) bool {
	return detect.HasW3USignature(head)
}
