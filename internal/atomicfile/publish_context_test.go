package atomicfile

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// noTemp falla si quedó algún temporal en el directorio de publicación.
func noTemp(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("leer directorio: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporal huérfano: %s", e.Name())
		}
	}
}

// mustNotExist exige que el artefacto final no exista.
func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("el artefacto no debía existir: %v", err)
	}
}

func TestPublishContextCancelledBeforeStart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := PublishContext(ctx, path, writeBytes([]byte("#EXTM3U\n")), nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, se esperaba cancelación", err)
	}
	mustNotExist(t, path)
	noTemp(t, dir)
}

// La escritura escribe datos parciales y luego se cancela: el temporal debe
// eliminarse y el destino no debe quedar publicado ni a medias.
func TestPublishContextCancelledDuringWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	ctx, cancel := context.WithCancel(context.Background())

	err := PublishContext(ctx, path, func(w io.Writer) error {
		_, _ = w.Write([]byte("#EXTM3U\n"))
		cancel()
		return nil
	}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, se esperaba cancelación", err)
	}
	mustNotExist(t, path)
	noTemp(t, dir)
}

// La escritura bloquea; la cancelación llega mientras está en curso.
func TestPublishContextCancelledWhileWriteBlocks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		done <- PublishContext(ctx, path, func(w io.Writer) error {
			_, _ = w.Write([]byte("#EXTM3U\n"))
			close(started)
			<-release
			return nil
		}, nil)
	}()

	<-started
	cancel()
	close(release)

	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, se esperaba cancelación", err)
	}
	mustNotExist(t, path)
	noTemp(t, dir)
}

// La cancelación ocurre durante la relectura/verificación independiente: todavía no
// se renombró, así que no se publica.
func TestPublishContextCancelledDuringVerify(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	ctx, cancel := context.WithCancel(context.Background())

	err := PublishContext(ctx, path, writeBytes([]byte("#EXTM3U\n")), func(b []byte) error {
		if string(b) != "#EXTM3U\n" {
			t.Errorf("verificación recibió %q", b)
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, se esperaba cancelación", err)
	}
	mustNotExist(t, path)
	noTemp(t, dir)
}

// La cancelación llega justo antes del rename (comprobación final abortable): el
// destino previo, si existía, se conserva intacto y no aparece un artefacto nuevo.
func TestPublishContextCancelImmediatelyBeforeRenameKeepsDestination(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	if err := os.WriteFile(path, []byte("anterior"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())

	err := PublishContext(ctx, path, writeBytes([]byte("nuevo")), func([]byte) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, se esperaba cancelación", err)
	}
	data, rerr := os.ReadFile(path)
	if rerr != nil || string(data) != "anterior" {
		t.Fatalf("destino alterado: %v %q", rerr, data)
	}
	noTemp(t, dir)
}

// Antes del rename, una cancelación concurrente nunca deja un estado ambiguo: si el
// resultado es cancelación, no hay archivo; si hay archivo, el resultado es nil.
func TestPublishContextConcurrentCancelConsistency(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	ctx, cancel := context.WithCancel(context.Background())
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		done <- PublishContext(ctx, path, writeBytes([]byte("#EXTM3U\n")), func([]byte) error {
			close(entered)
			<-release
			return nil
		})
	}()

	<-entered
	cancel()
	close(release)
	err := <-done

	_, statErr := os.Stat(path)
	exists := statErr == nil
	if exists && err != nil {
		t.Fatalf("hay archivo publicado pero se devolvió error: %v", err)
	}
	if !exists && !errors.Is(err, context.Canceled) {
		t.Fatalf("sin archivo, el resultado debe ser cancelación; fue %v", err)
	}
	noTemp(t, dir)
}

// Publicación completada antes de cancelar: el resultado es éxito y el artefacto
// sigue existiendo aunque el contexto se cancele después.
func TestPublishContextPublishCompletedBeforeCancel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	ctx, cancel := context.WithCancel(context.Background())

	if err := PublishContext(ctx, path, writeBytes([]byte("#EXTM3U\n")), func([]byte) error { return nil }); err != nil {
		t.Fatalf("PublishContext: %v", err)
	}
	cancel()

	data, err := os.ReadFile(path)
	if err != nil || string(data) != "#EXTM3U\n" {
		t.Fatalf("el artefacto publicado debe persistir: %v %q", err, data)
	}
	noTemp(t, dir)
}

// Tras una cancelación que no publicó, un reintento con contexto fresco sí publica.
func TestPublishContextRetryAfterCancellation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := PublishContext(ctx, path, writeBytes([]byte("primero")), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("primer intento: %v", err)
	}
	mustNotExist(t, path)

	if err := PublishContext(context.Background(), path, writeBytes([]byte("#EXTM3U\n")), func(b []byte) error {
		if string(b) != "#EXTM3U\n" {
			t.Errorf("verificación recibió %q", b)
		}
		return nil
	}); err != nil {
		t.Fatalf("reintento: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "#EXTM3U\n" {
		t.Fatalf("reintento no publicó: %v %q", err, data)
	}
	noTemp(t, dir)
}

// Un fallo real de verificación (sin cancelación) sigue siendo un fallo de
// verificación, no una cancelación.
func TestPublishContextVerifyErrorIsNotCancellation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	err := PublishContext(context.Background(), path, writeBytes([]byte("x")), func([]byte) error {
		return errors.New("inválido")
	})
	if err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("se esperaba un fallo de verificación, no cancelación: %v", err)
	}
	mustNotExist(t, path)
	noTemp(t, dir)
}
