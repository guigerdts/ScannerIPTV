package atomicfile

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

// Pruebas alternativas al detector de carreras (no equivalentes a `-race`; ver
// docs/operatividad/bloqueo-race-arm64.md). Buscan interleavings observables de
// publicación concurrente: ningún lector debe ver un artefacto parcial y nunca debe
// quedar temporal huérfano.
func TestPublishAtomicUnderConcurrentWritersAndReaders(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ListaIPTV.m3u")

	payloads := make([][]byte, 4)
	valid := map[string]struct{}{}
	for i := range payloads {
		payloads[i] = []byte(fmt.Sprintf(
			"#EXTM3U\n#EXTINF:-1,Canal %d\nhttp://h.test/live/%d.ts\n", i, i))
		valid[string(payloads[i])] = struct{}{}
	}
	if err := Publish(path, writeBytes(payloads[0]), func(b []byte) error {
		if _, ok := valid[string(b)]; !ok {
			return fmt.Errorf("payload inesperado")
		}
		return nil
	}); err != nil {
		t.Fatalf("publicación inicial: %v", err)
	}

	const iterations = 40
	var writers sync.WaitGroup
	var readers sync.WaitGroup
	var stop atomic.Bool
	var badReads atomic.Int64
	var reads atomic.Int64

	for i, payload := range payloads {
		p := payload
		i := i
		writers.Add(1)
		go func() {
			defer writers.Done()
			for n := 0; n < iterations; n++ {
				err := PublishContext(context.Background(), path, writeBytes(p), func(b []byte) error {
					if string(b) != string(p) {
						return fmt.Errorf("verificación del escritor %d vio otro contenido", i)
					}
					return nil
				})
				if err != nil {
					t.Errorf("escritor %d iteración %d: %v", i, n, err)
					return
				}
			}
		}()
	}

	for r := 0; r < 4; r++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for !stop.Load() {
				data, err := os.ReadFile(path)
				if err != nil {
					continue // rename atómico reemplaza la entrada; un fallo transitorio no prueba parcialidad
				}
				reads.Add(1)
				if _, ok := valid[string(data)]; !ok {
					badReads.Add(1)
				}
			}
		}()
	}

	writers.Wait()
	stop.Store(true)
	readers.Wait()

	if badReads.Load() != 0 {
		t.Fatalf("lectores observaron %d artefactos parciales o mezclados", badReads.Load())
	}
	if reads.Load() == 0 {
		t.Fatal("los lectores no observaron el artefacto durante la prueba")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("artefacto final ausente: %v", err)
	}
	if _, ok := valid[string(data)]; !ok {
		t.Fatalf("artefacto final incompleto: %q", data)
	}
	noTemp(t, dir)
}

func TestPublishRepeatedIsIdempotentNoTempResidue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ListaIPTV.m3u")
	want := []byte("#EXTM3U\n#EXTINF:-1,Canal\nhttp://h.test/1.ts\n")
	for n := 0; n < 25; n++ {
		if err := Publish(path, writeBytes(want), func(b []byte) error {
			if !bytes.Equal(b, want) {
				return fmt.Errorf("relectura distinta en iteración %d", n)
			}
			return nil
		}); err != nil {
			t.Fatalf("iteración %d: %v", n, err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("contenido final = %q", got)
	}
	noTemp(t, dir)
}
