// Package w3u declara W3U como requisito pendiente no soportado (D8, doc 03 §8.1).
// Nunca se implementa por conjetura: sin especificación verificable no hay adaptador.
package w3u

import (
	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// RequirementState documenta el estado del requisito en el código, no en un comentario.
type RequirementState string

const (
	// StatePending es el único estado válido hoy: requisito abierto sin soporte.
	StatePending RequirementState = "pending"
	// StateSupported solo sería válido con un adaptador implementado y probado.
	StateSupported RequirementState = "supported"
)

// Status describe el requisito W3U.
type Status struct {
	Requirement RequirementState
	Reason      string
	Evidence    string
	ClosesA4    bool
}

// Current devuelve el estado real y comprobable: pendiente, y A4 no se puede cerrar.
func Current() Status {
	return Status{
		Requirement: StatePending,
		Reason:      "no hay especificación pública estable ni muestras verificables; la búsqueda web devolvió HTTP 402",
		Evidence:    "SPEC.md §4.1, §11 y criterio A4; docs/fase-1/03-reglas-de-funcionamiento.md §8.1",
		ClosesA4:    false,
	}
}

// UnsupportedError es el error tipado que se devuelve al pedir soporte W3U.
func UnsupportedError() *contract.Error {
	return apperr.New(contract.ClassUnsupported, "w3u", "w3u.unsupported", false,
		"W3U es un requisito pendiente sin especificación verificable; no se implementa por conjetura")
}

// Detect sólo reconoce la firma declarada de un documento W3U para poder rechazarlo
// con precisión, sin afirmar que se sabe interpretarlo.
func Detect(head []byte) bool {
	// Heurística conservadora: un objeto JSON con la clave "w3u" en los primeros bytes.
	// No se infiere el esquema ni se valida: solo se evita confundirlo con una lista M3U.
	const max = 512
	if len(head) > max {
		head = head[:max]
	}
	for i := 0; i+5 < len(head); i++ {
		if head[i] == '"' && string(head[i+1:i+4]) == "w3u" && head[i+4] == '"' {
			return true
		}
	}
	return false
}
