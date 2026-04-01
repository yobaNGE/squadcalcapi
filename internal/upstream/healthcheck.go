package upstream

import (
	"context"
	"log/slog"
	"time"

	"squadcalcapi/internal/observability"
)

type HealthcheckLoop struct {
	client   *Client
	interval time.Duration
	timeout  time.Duration
	logger   *slog.Logger
	metrics  *observability.Metrics
}

func NewHealthcheckLoop(client *Client, interval time.Duration, timeout time.Duration, logger *slog.Logger, metrics *observability.Metrics) *HealthcheckLoop {
	return &HealthcheckLoop{
		client:   client,
		interval: interval,
		timeout:  timeout,
		logger:   logger,
		metrics:  metrics,
	}
}

func (h *HealthcheckLoop) Run(ctx context.Context) {
	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()

	h.checkOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.checkOnce(ctx)
		}
	}
}

func (h *HealthcheckLoop) checkOnce(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, h.timeout)
	defer cancel()

	start := time.Now()
	err := h.client.CheckDirectHealth(ctx)
	elapsed := time.Since(start)
	duration := elapsed.Seconds()
	if err != nil {
		if h.metrics != nil {
			h.metrics.UpstreamHealthchecks.WithLabelValues("error").Inc()
			h.metrics.UpstreamHealthDuration.WithLabelValues("error").Observe(duration)
		}
		h.logger.Warn(
			"direct upstream healthcheck failed",
			slog.Any("error", err),
			slog.Int64("duration_ms", elapsed.Milliseconds()),
		)
		return
	}
	if h.metrics != nil {
		h.metrics.UpstreamHealthchecks.WithLabelValues("success").Inc()
		h.metrics.UpstreamHealthDuration.WithLabelValues("success").Observe(duration)
	}

	h.logger.Debug(
		"direct upstream healthcheck succeeded",
		slog.Int64("duration_ms", elapsed.Milliseconds()),
	)
}
