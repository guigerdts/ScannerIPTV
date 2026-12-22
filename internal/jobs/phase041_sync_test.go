package jobs

import (
	"context"
	"testing"
	"time"
)

// Revisión determinista de la sincronización finalización/watchdog:
// repetir la ventana de vencimiento no debe producir job.stalled cuando el
// trabajo retorna éxito, ni perder el resultado parcial cuando observa
// cancelación real.
func TestWatchdogCompletionSynchronizationRepeated(t *testing.T) {
	for i := 0; i < 100; i++ {
		val, err := runOne(context.Background(), 5*time.Millisecond, i,
			func(ctx context.Context, _ int, _ func()) (int, error) {
				time.Sleep(6 * time.Millisecond)
				return i, nil
			})
		if err != nil || val != i {
			t.Fatalf("iteración %d: val=%d err=%v", i, val, err)
		}
	}
}

// Contrato v0.4.1: si work traga la cancelación del watchdog y retorna nil,
// el éxito prevalece (sin job.stalled falso). Complementa los tests D3, que
// exigen propagar ctx.Err() para conservar ClassTimeout con valor parcial.
func TestWatchdogSwallowedCancellationSucceeds(t *testing.T) {
	got, err := runOne(context.Background(), 30*time.Millisecond, 0,
		func(ctx context.Context, _ int, _ func()) (int, error) {
			<-ctx.Done()
			return 42, nil
		})
	if err != nil || got != 42 {
		t.Fatalf("got=%d err=%v, quiero 42/nil", got, err)
	}
}

func TestWatchdogManyConcurrentWorkersWithHeartbeats(t *testing.T) {
	e := New(Options{Workers: 8, PerHost: 8, StallTimeout: 40 * time.Millisecond})
	const n = 32
	ok := 0
	err := Run(context.Background(), e, n,
		func(int) string { return "host" },
		func(ctx context.Context, i int, progress func()) (int, error) {
			for k := 0; k < 4; k++ {
				progress()
				time.Sleep(15 * time.Millisecond)
			}
			return i, nil
		},
		func(_ int, _ int, werr error) {
			if werr == nil {
				ok++
			}
		})
	if err != nil || ok != n {
		t.Fatalf("ok=%d/%d err=%v", ok, n, err)
	}
}
