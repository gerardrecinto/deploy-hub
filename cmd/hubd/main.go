// hubd runs the Temporal worker and the HTTP API in one process.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gerardrecinto/deploy-hub/internal/api"
	"github.com/gerardrecinto/deploy-hub/internal/argocd"
	"github.com/gerardrecinto/deploy-hub/internal/engine"
	"github.com/gerardrecinto/deploy-hub/internal/gitops"
	"github.com/gerardrecinto/deploy-hub/rollout"
	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	logger := tlog.NewStructuredLogger(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	c, err := client.Dial(client.Options{HostPort: env("TEMPORAL_ADDR", "localhost:7233"), Logger: logger})
	if err != nil {
		log.Fatalf("temporal: %v", err)
	}
	defer c.Close()

	appFmt := env("ARGOCD_APP_FORMAT", "hello-%s") // one Argo CD application per stage
	w := worker.New(c, rollout.TaskQueue, worker.Options{})
	w.RegisterWorkflow(rollout.Rollout)
	w.RegisterActivity(&rollout.Activities{
		Git:     gitops.Repo{Dir: env("REPO_DIR", "."), Overlays: env("OVERLAYS", "deploy/overlays")},
		Argo:    &argocd.Client{BaseURL: env("ARGOCD_URL", "http://localhost:8080"), Token: os.Getenv("ARGOCD_TOKEN")},
		AppName: func(stage string) string { return fmt.Sprintf(appFmt, stage) },
	})
	if err := w.Start(); err != nil {
		log.Fatalf("worker: %v", err)
	}
	defer w.Stop()

	srv := &http.Server{
		Addr:              env("ADDR", ":8088"),
		Handler:           (&api.Server{Engine: &engine.Temporal{C: c}, Token: os.Getenv("HUB_TOKEN"), AllowOrigin: os.Getenv("HUB_CORS_ORIGIN")}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	log.Printf("hubd listening on %s", srv.Addr)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
}
