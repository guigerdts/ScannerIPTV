package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"scanneriptv/internal/catalog"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
)

func testProjectionCatalog(t *testing.T) (*catalog.Catalog, config.Config) {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.Path = filepath.Join(t.TempDir(), "catalog.sqlite")
	cat, err := catalog.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cat.Close() })
	return cat, cfg
}

func projectionChannels(n int) []contract.Channel {
	out := make([]contract.Channel, n)
	for i := range out {
		out[i] = contract.Channel{Seq: i + 1, Name: fmt.Sprintf("ch%d", i),
			URL: fmt.Sprintf("https://example.test/c%d.m3u8", i)}
	}
	return out
}

// N-09: concurrencia acotada y observada, sin escrituras simultáneas al catálogo.
func TestProjectChannelsBoundsConcurrency(t *testing.T) {
	cat, cfg := testProjectionCatalog(t)
	var active, maxActive int64
	validate := func(ctx context.Context, _ config.Config, _ contract.Channel) contract.Verdict {
		cur := atomic.AddInt64(&active, 1)
		for {
			prev := atomic.LoadInt64(&maxActive)
			if cur <= prev || atomic.CompareAndSwapInt64(&maxActive, prev, cur) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		atomic.AddInt64(&active, -1)
		return contract.Verdict{State: contract.StateIndeterminate, Level: contract.LevelStructure}
	}
	projected, states, err := projectChannels(context.Background(), cfg, cat, projectionChannels(9), "run-conc",
		io.Discard, projectConfig{Workers: 3, PerHost: 3, StallTimeout: time.Second, Validate: validate})
	if err != nil {
		t.Fatal(err)
	}
	if projected != 9 || states[contract.StateIndeterminate.String()] != 9 {
		t.Fatalf("projected=%d states=%#v", projected, states)
	}
	got := atomic.LoadInt64(&maxActive)
	if got < 2 || got > 3 {
		t.Fatalf("concurrencia observada = %d, quiero 1< n <= 3", got)
	}
}

// N-09: cancelación y timeout son efectivos y no proyectan canales pendientes.
func TestProjectChannelsCancellationAndTimeout(t *testing.T) {
	cat, cfg := testProjectionCatalog(t)
	validate := func(ctx context.Context, _ config.Config, _ contract.Channel) contract.Verdict {
		select {
		case <-time.After(80 * time.Millisecond):
		case <-ctx.Done():
		}
		return contract.Verdict{State: contract.StateIndeterminate}
	}
	opt := projectConfig{Workers: 2, PerHost: 2, StallTimeout: time.Second, Validate: validate}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := projectChannels(ctx, cfg, cat, projectionChannels(4), "run-cancel", io.Discard, opt)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelación no propagada: %v", err)
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel2()
	_, _, err = projectChannels(ctx2, cfg, cat, projectionChannels(4), "run-timeout", io.Discard, opt)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout no propagado: %v", err)
	}
}

// T8.2: el código de artefacto publicado con registro incompleto es distinto
// del de "sin artefacto" y de éxito pleno.
func TestExitCodeForPublishedIncomplete(t *testing.T) {
	if ExitPublishedIncomplete == ExitOK || ExitPublishedIncomplete == ExitNoArtifact ||
		ExitPublishedIncomplete == ExitUsage || ExitPublishedIncomplete == ExitCancelled {
		t.Fatalf("código no distintivo: %d", ExitPublishedIncomplete)
	}
}
