package app

import (
	"context"

	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// ValidateChannel runs the existing L0–L5 pipeline once against one channel.
// It is the narrow façade used by the health monitor; it adds no rules and never
// changes validation, classification, D5 or the M3U writer.
func ValidateChannel(ctx context.Context, cfg config.Config, ch contract.Channel) contract.Verdict {
	if ctx == nil {
		ctx = context.Background()
	}
	router := routerFetcher{remote: transport.New(transport.Settings{
		AllowLoopback: cfg.Transport.AllowLoopback,
		DNS:           cfg.Transport.DNSTimeout.Std(),
		Connect:       cfg.Transport.ConnectTimeout.Std(),
		TLS:           cfg.Transport.TLSTimeout.Std(),
		Read:          cfg.Transport.ReadTimeout.Std(),
		MaxRedirects:  cfg.Transport.MaxRedirects,
		KeepAlive:     cfg.Transport.KeepAlive,
	})}
	return newValidator(cfg, router).validate(ctx, ch, func() {})
}
