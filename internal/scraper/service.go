package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"squadcalcapi/internal/config"
	"squadcalcapi/internal/observability"
	"squadcalcapi/internal/storage/manifest"
	"squadcalcapi/internal/storage/mirror"
	"squadcalcapi/internal/upstream"
)

type Service struct {
	cfg       config.ScraperConfig
	apiPrefix string
	logger    *slog.Logger
	upstream  *upstream.Client
	mirror    *mirror.Store
	manifest  *manifest.Store
	metrics   *observability.Metrics

	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
}

type layerRef struct {
	RawName string `json:"rawName"`
}

func NewService(
	cfg config.ScraperConfig,
	apiPrefix string,
	logger *slog.Logger,
	upstreamClient *upstream.Client,
	mirrorStore *mirror.Store,
	manifestStore *manifest.Store,
	metrics *observability.Metrics,
) *Service {
	return &Service{
		cfg:       cfg,
		apiPrefix: apiPrefix,
		logger:    logger,
		upstream:  upstreamClient,
		mirror:    mirrorStore,
		manifest:  manifestStore,
		metrics:   metrics,
	}
}

func (s *Service) Start(ctx context.Context) error {
	if !s.cfg.Enabled {
		s.logger.Info("scraper disabled")
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return nil
	}

	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.running = true

	go s.loop(runCtx)
	return nil
}

func (s *Service) Stop(ctx context.Context) error {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return nil
	}
	cancel := s.cancel
	s.running = false
	s.cancel = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}

func (s *Service) loop(ctx context.Context) {
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()

	s.runOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runOnce(ctx)
		}
	}
}

func (s *Service) runOnce(ctx context.Context) {
	start := time.Now()
	s.logger.Info("scraper run started")
	result := "success"

	burst := s.cfg.Concurrency
	if burst < 1 {
		burst = 1
	}
	limiter := rate.NewLimiter(rate.Limit(s.cfg.RPS), burst)
	sem := make(chan struct{}, s.cfg.Concurrency)

	layerNames, err := s.scrapeFoundational(ctx, limiter, sem)
	if err != nil {
		result = "error"
		s.logger.Error("foundational scrape failed", slog.Any("error", err))
		s.observeRunResult(result, start)
		return
	}

	if err := s.scrapeLayerDetails(ctx, limiter, sem, layerNames); err != nil {
		result = "error"
		s.logger.Error("layer detail scrape failed", slog.Any("error", err))
		s.observeRunResult(result, start)
		return
	}

	if err := s.scrapeStaticAssets(ctx, limiter, sem); err != nil {
		result = "error"
		s.logger.Error("static asset scrape failed", slog.Any("error", err))
		s.observeRunResult(result, start)
		return
	}

	s.logger.Info("scraper run completed")
	s.metrics.ScraperLastSuccess.Set(float64(time.Now().UTC().Unix()))
	s.observeRunResult(result, start)
}

func (s *Service) scrapeFoundational(ctx context.Context, limiter *rate.Limiter, sem chan struct{}) ([]string, error) {
	layerNames := make([]string, 0, 512)

	for _, entry := range s.cfg.MapCatalog {
		data, err := s.fetchAndStore(ctx, limiter, sem, scrapeJob{
			ResourceType: "layers",
			Path:         s.prefixed("/get/layers"),
			Query: url.Values{
				"map": []string{entry.Name},
			},
		})
		if err != nil {
			return nil, err
		}

		var layers []layerRef
		if err := json.Unmarshal(data, &layers); err != nil {
			return nil, fmt.Errorf("decode /get/layers payload for map %s: %w", entry.Name, err)
		}

		for _, layer := range layers {
			if layer.RawName == "" {
				continue
			}
			layerNames = append(layerNames, layer.RawName)
		}
	}

	return layerNames, nil
}

func (s *Service) scrapeLayerDetails(ctx context.Context, limiter *rate.Limiter, sem chan struct{}, layerNames []string) error {
	seen := make(map[string]struct{}, len(layerNames))
	for _, rawName := range layerNames {
		if _, ok := seen[rawName]; ok {
			continue
		}
		seen[rawName] = struct{}{}

		if _, err := s.fetchAndStore(ctx, limiter, sem, scrapeJob{
			ResourceType: "layer_detail",
			Path:         s.prefixed("/get/layer"),
			Query: url.Values{
				"name": []string{rawName},
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) scrapeStaticAssets(ctx context.Context, limiter *rate.Limiter, sem chan struct{}) error {
	for _, entry := range s.cfg.MapCatalog {
		for _, layer := range s.cfg.AssetLayers {
			if _, err := s.fetchAndStore(ctx, limiter, sem, scrapeJob{
				ResourceType: "static_asset",
				Path:         s.prefixed(fmt.Sprintf("/img/maps/%s/%s.webp", entry.Slug, layer)),
				SkipIfExists: true,
			}); err != nil {
				return err
			}
		}

		for _, assetName := range s.cfg.StaticAssetNames {
			if _, err := s.fetchAndStore(ctx, limiter, sem, scrapeJob{
				ResourceType: "static_asset",
				Path:         s.prefixed(fmt.Sprintf("/img/maps/%s/%s", entry.Slug, assetName)),
				SkipIfExists: true,
			}); err != nil {
				return err
			}
		}
	}

	return nil
}

type scrapeJob struct {
	ResourceType string
	Path         string
	Query        url.Values
	SkipIfExists bool
	Ignore404    bool
}

func (s *Service) fetchAndStore(ctx context.Context, limiter *rate.Limiter, sem chan struct{}, job scrapeJob) ([]byte, error) {
	jobStart := time.Now()
	s.metrics.ScraperInFlightJobs.Inc()
	defer s.metrics.ScraperInFlightJobs.Dec()

	select {
	case <-ctx.Done():
		s.observeJob(job.ResourceType, "canceled", jobStart)
		return nil, ctx.Err()
	case sem <- struct{}{}:
	}
	defer func() { <-sem }()

	if err := limiter.Wait(ctx); err != nil {
		s.observeJob(job.ResourceType, "canceled", jobStart)
		return nil, err
	}

	jobCtx, cancel := context.WithTimeout(ctx, s.cfg.JobTimeout)
	defer cancel()

	resource, err := mirror.FromURLPath(job.Path, job.Query)
	if err != nil {
		s.observeJob(job.ResourceType, "error", jobStart)
		return nil, err
	}

	if job.SkipIfExists {
		exists, err := s.mirror.Exists(resource)
		if err != nil {
			s.observeJob(job.ResourceType, "error", jobStart)
			return nil, err
		}
		if exists {
			s.logger.Debug(
				"scrape job skipped because file already exists",
				slog.String("resource_type", job.ResourceType),
				slog.String("path", job.Path),
			)
			s.observeJob(job.ResourceType, "skipped_exists", jobStart)
			return nil, nil
		}
	}

	resourceKey := job.Path
	if encoded := job.Query.Encode(); encoded != "" {
		resourceKey += "?" + encoded
	}

	requestStart := time.Now()
	response, err := s.upstream.Do(jobCtx, upstream.DoOptions{
		Method: http.MethodGet,
		Path:   job.Path,
		Query:  job.Query.Encode(),
	})
	if err != nil {
		_ = s.manifest.Upsert(jobCtx, manifest.Entry{
			ResourceKey:   resourceKey,
			ResourceType:  job.ResourceType,
			LastAttemptAt: time.Now().UTC(),
			LastStatus:    "error",
			LastError:     err.Error(),
		})
		s.observeJob(job.ResourceType, "error", jobStart)
		return nil, err
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if job.Ignore404 && response.StatusCode == http.StatusNotFound {
			_ = s.manifest.Upsert(jobCtx, manifest.Entry{
				ResourceKey:   resourceKey,
				ResourceType:  job.ResourceType,
				LastAttemptAt: time.Now().UTC(),
				LastStatus:    "missing",
				LastError:     "upstream returned 404",
			})
			s.logger.Debug(
				"scrape job skipped because upstream resource is missing",
				slog.String("resource_key", resourceKey),
				slog.String("resource_type", job.ResourceType),
			)
			s.observeJob(job.ResourceType, "missing", jobStart)
			return nil, nil
		}

		err := fmt.Errorf("unexpected upstream status %d", response.StatusCode)
		_ = s.manifest.Upsert(jobCtx, manifest.Entry{
			ResourceKey:   resourceKey,
			ResourceType:  job.ResourceType,
			LastAttemptAt: time.Now().UTC(),
			LastStatus:    "error",
			LastError:     err.Error(),
		})
		s.observeJob(job.ResourceType, "error", jobStart)
		return nil, err
	}

	data, err := io.ReadAll(response.Body)
	if err != nil {
		s.observeJob(job.ResourceType, "error", jobStart)
		return nil, err
	}

	fullPath, err := s.mirror.Write(jobCtx, resource, data)
	if err != nil {
		s.observeJob(job.ResourceType, "error", jobStart)
		return nil, err
	}

	if err := s.manifest.Upsert(jobCtx, manifest.Entry{
		ResourceKey:   resourceKey,
		ResourceType:  job.ResourceType,
		LastAttemptAt: time.Now().UTC(),
		LastSuccessAt: time.Now().UTC(),
		LastStatus:    "ok",
		Size:          int64(len(data)),
	}); err != nil {
		s.observeJob(job.ResourceType, "error", jobStart)
		return nil, err
	}

	s.metrics.ScraperBytesWritten.WithLabelValues(job.ResourceType).Add(float64(len(data)))
	s.metrics.ScraperLastResourceSuccess.WithLabelValues(job.ResourceType).Set(float64(time.Now().UTC().Unix()))
	s.observeJob(job.ResourceType, "success", jobStart)
	s.logger.Info(
		"scrape job completed",
		slog.String("resource_key", resourceKey),
		slog.String("resource_type", job.ResourceType),
		slog.String("storage_path", fullPath),
		slog.String("route_name", response.RouteName),
		slog.Bool("proxy_used", response.ProxyUsed),
		slog.Int("status", response.StatusCode),
		slog.Int64("bytes", int64(len(data))),
		slog.Int64("duration_ms", time.Since(requestStart).Milliseconds()),
	)

	return data, nil
}

func (s *Service) prefixed(path string) string {
	return strings.TrimRight(s.apiPrefix, "/") + path
}

func (s *Service) observeRunResult(result string, start time.Time) {
	s.metrics.ScraperRunsTotal.WithLabelValues(result).Inc()
	s.metrics.ScraperRunDuration.WithLabelValues(result).Observe(time.Since(start).Seconds())
}

func (s *Service) observeJob(resourceType string, result string, start time.Time) {
	s.metrics.ScraperJobsTotal.WithLabelValues(resourceType, result).Inc()
	s.metrics.ScraperJobDuration.WithLabelValues(resourceType, result).Observe(time.Since(start).Seconds())
}
