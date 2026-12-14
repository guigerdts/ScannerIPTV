// Package atomicfile publica archivos de forma atómica: temporal en el mismo
// directorio, relectura independiente y solo entonces rename. Nunca se presenta un
// artefacto truncado como éxito.
package atomicfile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Publish escribe path mediante write, relee los bytes con verify y hace rename atómico.
// Si verify falla, el temporal se elimina y el destino no se toca.
//
// Es PublishContext sin cancelación: se conserva para usos sin contexto (por ejemplo,
// el summary.json del journal, que se escribe al cerrar y no depende de una corrida).
func Publish(path string, write func(io.Writer) error, verify func([]byte) error) error {
	return PublishContext(context.Background(), path, write, verify)
}

// PublishContext publica path respetando ctx. El punto de commit es el rename exitoso:
//
//   - Antes del rename, una cancelación elimina el temporal y devuelve el error de
//     cancelación; el destino nunca queda publicado ni a medias.
//   - Tras el rename, la publicación está confirmada. Una cancelación posterior no
//     cambia el resultado: se devuelve nil, porque el artefacto final ya existe y es
//     verificable.
//
// La cancelación se comprueba antes de crear el temporal, tras la escritura, tras la
// verificación independiente y justo antes del rename. Nunca se presenta como éxito un
// artefacto que no llegó a publicarse.
func PublishContext(ctx context.Context, path string, write func(io.Writer) error, verify func([]byte) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("crear directorio de salida: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".iptvscan-*.tmp")
	if err != nil {
		return fmt.Errorf("crear temporal: %w", err)
	}
	tmpName := tmp.Name()
	clean := func() { _ = os.Remove(tmpName) }

	if err := write(tmp); err != nil {
		_ = tmp.Close()
		clean()
		// Si la operación fue cancelada, la causa es la cancelación, no un fallo de
		// escritura derivado: se devuelve el error de contexto para que el llamador lo
		// distinga de un fallo real.
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return fmt.Errorf("escribir temporal: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = tmp.Close()
		clean()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		clean()
		return fmt.Errorf("sincronizar temporal: %w", err)
	}
	if err := tmp.Close(); err != nil {
		clean()
		return fmt.Errorf("cerrar temporal: %w", err)
	}
	if verify != nil {
		data, err := os.ReadFile(tmpName)
		if err != nil {
			clean()
			return fmt.Errorf("releer temporal: %w", err)
		}
		if err := verify(data); err != nil {
			clean()
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			return fmt.Errorf("verificación independiente: %w", err)
		}
	}
	// Último punto abortable: todavía podemos no publicar.
	if err := ctx.Err(); err != nil {
		clean()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		clean()
		return fmt.Errorf("publicar: %w", err)
	}
	// A partir de aquí la publicación está confirmada. No se vuelve a consultar ctx:
	// una cancelación posterior no puede convertir un artefacto publicado en un fallo.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// RandomHex devuelve n bytes aleatorios en hex, para identificadores de corrida.
//
// Un fallo de crypto/rand se propaga como error: nunca se devuelve una cadena
// constante ni un identificador predecible. Los identificadores que no tienen
// implicaciones de seguridad no deben usar esta función para evitar el error; el
// único uso actual (el id de corrida del journal) sí lo propaga.
func RandomHex(n int) (string, error) {
	return RandomHexFrom(rand.Reader, n)
}

// RandomHexFrom es RandomHex con una fuente de aleatoriedad inyectable. Usa
// io.ReadFull: una lectura corta es un error, nunca un identificador truncado o
// rellenado con ceros.
func RandomHexFrom(r io.Reader, n int) (string, error) {
	if n <= 0 {
		return "", fmt.Errorf("longitud de identificador inválida: %d", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", fmt.Errorf("generar identificador aleatorio: %w", err)
	}
	return hex.EncodeToString(b), nil
}
