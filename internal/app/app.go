package app

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"squadcalcapi/internal/api"
	"squadcalcapi/internal/config"
	"squadcalcapi/internal/enrichment/layers"
	"squadcalcapi/internal/kube/leaderelection"
	"squadcalcapi/internal/observability"
	"squadcalcapi/internal/scraper"
	"squadcalcapi/internal/storage/manifest"
	"squadcalcapi/internal/storage/mirror"
	"squadcalcapi/internal/upstream"
)

type App struct {
	cfg            config.Config
	logger         *slog.Logger
	metrics        *observability.Metrics
	storageMetrics *observability.StorageReporter
	upstream       *upstream.Client
	upstreamHealth *upstream.HealthcheckLoop
	mirror         *mirror.Store
	manifest       *manifest.Store
	enrichment     *layers.Service
	scraper        *scraper.Service
	leaderControl  *leaderelection.Controller
	server         *api.Server
}

type runtimeStatus struct {
	leader   *leaderelection.Controller
	upstream *upstream.Client
}

func (r runtimeStatus) IsLeader() bool {
	return r.leader.IsLeader()
}

func (r runtimeStatus) DirectHealthy() bool {
	return r.upstream.DirectHealthy()
}

func New(cfg config.Config, logger *slog.Logger) (*App, error) {
	metrics := observability.NewMetrics()
	metrics.SetConfigInfo(cfg.Scraper.Enabled, cfg.LeaderElection.Enabled)

	upstreamClient, err := upstream.NewClient(cfg.Upstream, logger, metrics)
	if err != nil {
		return nil, fmt.Errorf("create upstream client: %w", err)
	}

	if err := os.MkdirAll(cfg.Storage.PVCRoot, 0o755); err != nil {
		return nil, fmt.Errorf("create pvc root: %w", err)
	}

	mirrorStore := mirror.New(cfg.Storage.PVCRoot)
	seedReport, err := mirror.SeedMissing(cfg.Storage.PVCRoot, cfg.Storage.MirrorSeedDir)
	if err != nil {
		return nil, fmt.Errorf("seed pvc root: %w", err)
	}
	if seedReport.SeededFiles > 0 || seedReport.SkippedFiles > 0 {
		logger.Info(
			"mirror seed applied",
			slog.String("seed_dir", cfg.Storage.MirrorSeedDir),
			slog.String("pvc_root", cfg.Storage.PVCRoot),
			slog.Int("seeded_files", seedReport.SeededFiles),
			slog.Int("skipped_files", seedReport.SkippedFiles),
		)
	}
	manifestStore := manifest.New(cfg.Storage.ManifestPath)
	if err := manifestStore.Load(); err != nil {
		return nil, fmt.Errorf("load manifest: %w", err)
	}

	enrichmentService := layers.New(cfg.Storage.LayerOverridesDir)
	scraperService := scraper.NewService(cfg.Scraper, cfg.HTTP.APIPrefix, logger, upstreamClient, mirrorStore, manifestStore, metrics)
	leaderController := leaderelection.New(cfg.LeaderElection, logger, scraperService, metrics.LeaderStatus)
	storageReporter := observability.NewStorageReporter(cfg.Storage.PVCRoot, cfg.Storage.ManifestPath, manifestStore, cfg.Observability.StorageScanInterval, logger, metrics)
	statusProvider := runtimeStatus{
		leader:   leaderController,
		upstream: upstreamClient,
	}

	httpServer := api.NewServer(
		cfg.HTTP,
		cfg.Storage.PVCRoot,
		logger,
		upstreamClient,
		mirrorStore,
		enrichmentService,
		metrics,
		statusProvider,
	)

	return &App{
		cfg:            cfg,
		logger:         logger,
		metrics:        metrics,
		storageMetrics: storageReporter,
		upstream:       upstreamClient,
		upstreamHealth: upstream.NewHealthcheckLoop(upstreamClient, cfg.Upstream.HealthcheckInterval, cfg.Upstream.HealthcheckTimeout, logger, metrics),
		mirror:         mirrorStore,
		manifest:       manifestStore,
		enrichment:     enrichmentService,
		scraper:        scraperService,
		leaderControl:  leaderController,
		server:         httpServer,
	}, nil
}

func (a *App) Run(ctx context.Context) error {
	errCh := make(chan error, 2)

	go a.upstreamHealth.Run(ctx)
	go a.storageMetrics.Run(ctx)

	go func() {
		errCh <- a.leaderControl.Run(ctx)
	}()

	go func() {
		errCh <- a.server.Run(ctx)
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errCh:
		return err
	}
}
