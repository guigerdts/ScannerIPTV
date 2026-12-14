package atomicfile

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeBytes(b []byte) func(io.Writer) error {
	return func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	}
}

func TestPublishWritesAndVerifies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "ListaIPTV.m3u")
	var seen []byte
	err := Publish(path, writeBytes([]byte("#EXTM3U\n")), func(b []byte) error {
		seen = append([]byte(nil), b...)
		return nil
	})
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if string(seen) != "#EXTM3U\n" {
		t.Errorf("verificación recibió: %q", seen)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "#EXTM3U\n" {
		t.Fatalf("destino: %v %q", err, data)
	}
}

func TestPublishVerifyFailureKeepsDestination(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	if err := os.WriteFile(path, []byte("anterior"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Publish(path, writeBytes([]byte("nuevo")), func([]byte) error {
		return errors.New("inválido")
	})
	if err == nil {
		t.Fatal("debía fallar la verificación")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "anterior" {
		t.Fatalf("destino alterado: %q", data)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("temporal huérfano: %s", e.Name())
		}
	}
}

func TestPublishWriteFailureLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.m3u")
	err := Publish(path, func(w io.Writer) error {
		_, _ = w.Write([]byte("parcial"))
		return errors.New("corte")
	}, nil)
	if err == nil {
		t.Fatal("debía fallar")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("no debe existir destino")
	}
}

func TestRandomHexLength(t *testing.T) {
	got, err := RandomHex(3)
	if err != nil {
		t.Fatalf("RandomHex: %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("hex: %q", got)
	}
	a, err := RandomHex(8)
	if err != nil {
		t.Fatalf("RandomHex(8): %v", err)
	}
	b, err := RandomHex(8)
	if err != nil {
		t.Fatalf("RandomHex(8): %v", err)
	}
	if bytes.Equal([]byte(a), []byte(b)) {
		t.Errorf("dos identificadores iguales: %q", a)
	}
}
