package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"scanneriptv/internal/app"
	"scanneriptv/internal/catalog"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/jobs"
)

// projectConfig fija el presupuesto observable de la proyección (N-09).
type projectConfig struct {
	Workers      int
	PerHost      int
	StallTimeout time.Duration
	// Validate es inyectable para probar concurrencia y cancelación sin red.
	Validate func(context.Context, config.Config, contract.Channel) contract.Verdict
}

func hostOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "local"
	}
	if h := u.Hostname(); h != "" {
		return h
	}
	return "local"
}

func (p projectConfig) withDefaults(cfg config.Config) projectConfig {
	if p.Workers <= 0 {
		p.Workers = cfg.Jobs.Workers
	}
	if p.Workers <= 0 {
		p.Workers = 1
	}
	if p.PerHost <= 0 {
		p.PerHost = cfg.Jobs.PerHost
	}
	if p.PerHost <= 0 {
		p.PerHost = 1
	}
	if p.StallTimeout <= 0 {
		p.StallTimeout = cfg.Jobs.StallTimeout.Std()
	}
	if p.Validate == nil {
		p.Validate = app.ValidateChannel
	}
	return p
}

// projectChannels valida con concurrencia acotada y proyecta en orden estable.
// La proyección ocurre en el callback de jobs.Run, que emite de forma serial:
// una sola conexión SQLite, sin escrituras simultáneas.
func projectChannels(ctx context.Context, cfg config.Config, cat *catalog.Catalog, channels []contract.Channel, runID string, stderr io.Writer, opt projectConfig) (int, map[string]int, error) {
	opt = opt.withDefaults(cfg)
	states := map[string]int{}
	projected := 0
	var firstErr error
	exec := jobs.New(jobs.Options{
		Workers: opt.Workers, PerHost: opt.PerHost, StallTimeout: opt.StallTimeout,
	})
	err := jobs.Run(ctx, exec, len(channels),
		func(i int) string { return hostOfURL(channels[i].URL) },
		func(wctx context.Context, i int, progress func()) (contract.Verdict, error) {
			progress()
			return opt.Validate(wctx, cfg, channels[i]), nil
		},
		func(i int, v contract.Verdict, jerr error) {
			if jerr != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("validar canal %d: %w", i, jerr)
				}
				return
			}
			if _, perr := cat.ProjectChannel(ctx, catalog.ChannelProjection{
				Channel: channels[i], State: v.State, MaxLevel: v.Level, RunID: runID,
			}); perr != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("proyectar canal %d: %w", i, perr)
				}
				return
			}
			states[v.State.String()]++
			projected++
		})
	if firstErr != nil {
		return projected, states, firstErr
	}
	if err != nil {
		return projected, states, err
	}
	if cerr := ctx.Err(); cerr != nil {
		return projected, states, cerr
	}
	_ = stderr
	return projected, states, nil
}
