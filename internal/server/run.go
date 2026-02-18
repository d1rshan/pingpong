package server

import (
	"context"
	"log"
	"net/http"
)

func Run(ctx context.Context, cfg Config) error {
	hub := NewHub(cfg.Limits(), cfg.OutboundQueueLen)
	mux := NewMux(hub, cfg)

	srv := &http.Server{
		Addr:    cfg.Addr(),
		Handler: mux,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("chat server listening on %s", cfg.Addr())
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		_ = srv.Close()
		return nil
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}
