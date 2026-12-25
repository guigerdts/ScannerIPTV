package source

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"scanneriptv/internal/contract"
)

// F-10: un archivo local cortado por MaxBytes antes de completar la primera
// entrada no debe reportarse como vacío: el límite fue la causa.
func TestTruncatedLocalPlaylistWithoutEntriesIsTruncated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cortada.m3u")
	content := "#EXTM3U\n#EXTINF:-1,Canal\nhttp://h.test/canal.ts\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	s := settings(nil)
	s.MaxBytes = 24 // corta dentro del #EXTINF, sin llegar a la línea de URL
	res := Load(context.Background(), s, Input{Ref: path})
	if res.State != StateTruncated {
		t.Fatalf("estado=%s, quiero truncated (err=%#v)", res.State, res.Err)
	}
	if len(res.Channels) != 0 {
		t.Fatalf("el corte se hizo antes de completar una entrada, canales=%d", len(res.Channels))
	}
	if res.Err == nil || res.Err.Class != contract.ClassLimit || res.Err.Code != "limit.bytes" {
		t.Fatalf("err=%#v, quiero limit.bytes", res.Err)
	}
}

// F-10: la misma situación por URL conserva el truncamiento y no se degrada a
// format_error/empty.
func TestTruncatedURLPlaylistWithoutEntriesIsTruncated(t *testing.T) {
	content := "#EXTM3U\n#EXTINF:-1,Canal\nhttp://h.test/canal.ts\n"
	f := &fakeFetcher{bodies: map[string]string{"http://in.test/cortada": content}}
	s := settings(f)
	s.MaxBytes = 24
	res := Load(context.Background(), s, Input{Ref: "http://in.test/cortada"})
	if res.State != StateTruncated {
		t.Fatalf("estado=%s, quiero truncated (err=%#v)", res.State, res.Err)
	}
	if len(res.Channels) != 0 {
		t.Fatalf("canales=%d, quiero 0", len(res.Channels))
	}
	if res.Err == nil || res.Err.Class != contract.ClassLimit {
		t.Fatalf("err=%#v, quiero clase limit", res.Err)
	}
}

// F-07: W3U se reporta con estado propio de formato no soportado.
func TestW3UHasUnsupportedState(t *testing.T) {
	f := &fakeFetcher{bodies: map[string]string{
		"http://in.test/w3u": `{"w3u":{"channels":[]}}`,
	}}
	res := Load(context.Background(), settings(f), Input{Ref: "http://in.test/w3u"})
	if res.State != StateUnsupported {
		t.Fatalf("estado=%s, quiero unsupported (err=%#v)", res.State, res.Err)
	}
	if res.Err == nil || res.Err.Class != contract.ClassUnsupported {
		t.Fatalf("err=%#v, quiero unsupported", res.Err)
	}
	_ = io.EOF
}
