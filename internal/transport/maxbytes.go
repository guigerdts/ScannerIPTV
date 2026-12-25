package transport

import (
	"fmt"
	"io"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// maxBytesBody aplica FetchRequest.MaxBytes al cuerpo que realmente se lee.
// Entrega hasta max bytes sin error; el error tipado limit.bytes aparece cuando
// el lector intenta consumir un byte más. Leer exactamente el límite y detenerse
// (ventanas de sniff/prefix) sigue siendo válido, y un cuerpo de tamaño exacto
// termina en EOF normal.
type maxBytesBody struct {
	rc        io.ReadCloser
	remaining int64
	max       int64
	limitErr  *contract.Error
}

func limitBody(rc io.ReadCloser, max int64) io.ReadCloser {
	if max <= 0 {
		return rc
	}
	return &maxBytesBody{rc: rc, remaining: max, max: max}
}

func (b *maxBytesBody) limitError() *contract.Error {
	if b.limitErr == nil {
		b.limitErr = apperr.New(contract.ClassLimit, "read", "limit.bytes", false,
			fmt.Sprintf("respuesta mayor que %d bytes", b.max))
	}
	return b.limitErr
}

func (b *maxBytesBody) Read(p []byte) (int, error) {
	if b.limitErr != nil {
		return 0, b.limitErr
	}
	if len(p) == 0 {
		return 0, nil
	}
	if b.remaining == 0 {
		// Sondeo de un byte: solo si hay más datos se cruza el límite.
		var probe [1]byte
		n, err := b.rc.Read(probe[:])
		if n > 0 {
			return 0, b.limitError()
		}
		return 0, err
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.rc.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func (b *maxBytesBody) Close() error {
	return b.rc.Close()
}
