package e2e

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/m3u"
)

// buildLargePlaylist construye una lista M3U determinista de n entradas con metadatos
// variados, para medir parseo y verificación sin depender de red ni de mocks de datos.
func buildLargePlaylist(n int) []byte {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b,
			"#EXTINF:-1 tvg-id=\"c%d\" tvg-name=\"Canal %d\" group-title=\"G%d\",Canal %d\n"+
				"http://127.0.0.1:1/stream/%d.ts?token=%d\n",
			i, i, i%20, i, i, i)
	}
	return []byte(b.String())
}

// BenchmarkParseLargePlaylist mide el parseo de una lista de 5000 entradas.
func BenchmarkParseLargePlaylist(b *testing.B) {
	data := buildLargePlaylist(5000)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := m3u.Parse(bytes.NewReader(data), contract.ParseOptions{}); err != nil {
			b.Fatalf("parse: %v", err)
		}
	}
}

// BenchmarkVerifyOutput mide la relectura/verificación independiente del artefacto.
func BenchmarkVerifyOutput(b *testing.B) {
	data := buildLargePlaylist(5000)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n, err := m3u.Verify(bytes.NewReader(data), true)
		if err != nil {
			b.Fatalf("verify: %v", err)
		}
		if n != 5000 {
			b.Fatalf("entradas verificadas: %d", n)
		}
	}
}

// benchSizes son los tamaños de entrada de las mediciones escaladas. Se mantienen
// pequeños para no agotar disco ni memoria en el entorno medido.
var benchSizes = []struct {
	name string
	n    int
}{
	{"small", 100},
	{"medium", 1000},
	{"large", 5000},
}

// BenchmarkParsePlaylistSizes mide el parseo en entradas pequeña, mediana y grande.
func BenchmarkParsePlaylistSizes(b *testing.B) {
	for _, sz := range benchSizes {
		data := buildLargePlaylist(sz.n)
		b.Run(sz.name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := m3u.Parse(bytes.NewReader(data), contract.ParseOptions{}); err != nil {
					b.Fatalf("parse: %v", err)
				}
			}
		})
	}
}

// BenchmarkVerifyOutputSizes mide la verificación independiente en los tres tamaños.
func BenchmarkVerifyOutputSizes(b *testing.B) {
	for _, sz := range benchSizes {
		data := buildLargePlaylist(sz.n)
		b.Run(sz.name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				n, err := m3u.Verify(bytes.NewReader(data), true)
				if err != nil {
					b.Fatalf("verify: %v", err)
				}
				if n != sz.n {
					b.Fatalf("entradas verificadas: %d, se esperaban %d", n, sz.n)
				}
			}
		})
	}
}

// BenchmarkParsePlaylistParallel mide el parseo concurrente: el parseo no comparte
// estado entre goroutines y es la operación que el pipeline repite por fuente.
func BenchmarkParsePlaylistParallel(b *testing.B) {
	data := buildLargePlaylist(1000)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := m3u.Parse(bytes.NewReader(data), contract.ParseOptions{}); err != nil {
				b.Fatalf("parse: %v", err)
			}
		}
	})
}
