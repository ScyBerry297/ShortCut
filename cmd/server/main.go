// Command server loads a graph and its CH file once and serves the routing
// API (and optionally the built frontend).
//
//	server -graph data/region.graph -ch data/region.ch -static web/dist
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ScyBerry297/routing-engine/internal/api"
	"github.com/ScyBerry297/routing-engine/internal/ch"
	"github.com/ScyBerry297/routing-engine/internal/graph"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		os.Exit(1)
	}
}

func run() error {
	graphPath := flag.String("graph", "", "graph file (required)")
	chPath := flag.String("ch", "", "CH file (required)")
	addr := flag.String("addr", ":8080", "listen address")
	static := flag.String("static", "", "directory with the built frontend (optional)")
	cors := flag.String("cors-origin", "", "allowed CORS origin, e.g. http://localhost:5173 (optional)")
	maxSnap := flag.Float64("max-snap", api.DefaultMaxSnap, "reject points farther than this many meters from the road network")
	pool := flag.Int("pool", 0, "routers per algorithm (0 = number of CPUs)")
	stall := flag.Bool("stall", false, "use stall-on-demand in CH queries")
	flag.Parse()
	if *graphPath == "" || *chPath == "" {
		return errors.New("-graph and -ch are required")
	}

	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	t0 := time.Now()
	g, err := graph.ReadFile(*graphPath)
	if err != nil {
		return fmt.Errorf("loading graph: %w", err)
	}
	h, err := ch.ReadFile(*chPath)
	if err != nil {
		return fmt.Errorf("loading CH: %w", err)
	}
	srv, err := api.New(g, h, api.Options{MaxSnapMeters: *maxSnap, PoolSize: *pool, StallOnDemand: *stall,
		StaticDir: *static, CORSOrigin: *cors, Logger: log})
	if err != nil {
		return err
	}
	log.Info("loaded", "nodes", g.NumNodes(), "edges", g.NumEdges(), "shortcuts", h.NumShortcuts(), "load_ms", time.Since(t0).Milliseconds())

	hs := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      60 * time.Second, // a debug Dijkstra on a large graph can take a while
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", *addr, "static", *static)
		errCh <- hs.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := hs.Shutdown(sctx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
	}
	return nil
}
