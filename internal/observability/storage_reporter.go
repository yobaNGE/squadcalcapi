package observability

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"squadcalcapi/internal/storage/manifest"
)

type StorageReporter struct {
	pvcRoot      string
	manifest     *manifest.Store
	manifestPath string
	interval     time.Duration
	logger       *slog.Logger
	metrics      *Metrics
}

func NewStorageReporter(pvcRoot string, manifestPath string, manifestStore *manifest.Store, interval time.Duration, logger *slog.Logger, metrics *Metrics) *StorageReporter {
	return &StorageReporter{
		pvcRoot:      pvcRoot,
		manifest:     manifestStore,
		manifestPath: manifestPath,
		interval:     interval,
		logger:       logger,
		metrics:      metrics,
	}
}

func (r *StorageReporter) Run(ctx context.Context) {
	if r.metrics == nil {
		return
	}

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	r.scanOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.scanOnce(ctx)
		}
	}
}

func (r *StorageReporter) scanOnce(ctx context.Context) {
	start := time.Now()

	var usedBytes int64
	var payloadBytes int64
	var metadataBytes int64
	var filesTotal int64
	var metadataFilesTotal int64

	err := filepath.WalkDir(r.pvcRoot, func(path string, d fs.DirEntry, walkErr error) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		size := info.Size()
		usedBytes += size

		switch {
		case strings.EqualFold(filepath.Clean(path), filepath.Clean(r.manifestPath)):
			metadataBytes += size
			metadataFilesTotal++
		case strings.HasSuffix(strings.ToLower(d.Name()), ".meta.json"):
			metadataBytes += size
			metadataFilesTotal++
		default:
			payloadBytes += size
			filesTotal++
		}

		return nil
	})

	if err != nil {
		r.metrics.PVCRootAccessible.Set(0)
		r.metrics.PVCRootUsedBytes.Set(0)
		r.metrics.PVCRootPayloadBytes.Set(0)
		r.metrics.PVCRootMetadataBytes.Set(0)
		r.metrics.PVCRootFilesTotal.Set(0)
		r.metrics.PVCRootMetadataFiles.Set(0)
		r.logger.Warn("storage scan failed", slog.Any("error", err))
		r.metrics.StorageScanDuration.Observe(time.Since(start).Seconds())
		return
	}

	r.metrics.PVCRootAccessible.Set(1)
	r.metrics.PVCRootUsedBytes.Set(float64(usedBytes))
	r.metrics.PVCRootPayloadBytes.Set(float64(payloadBytes))
	r.metrics.PVCRootMetadataBytes.Set(float64(metadataBytes))
	r.metrics.PVCRootFilesTotal.Set(float64(filesTotal))
	r.metrics.PVCRootMetadataFiles.Set(float64(metadataFilesTotal))

	if info, err := os.Stat(r.manifestPath); err == nil {
		r.metrics.ManifestSizeBytes.Set(float64(info.Size()))
	} else if os.IsNotExist(err) {
		r.metrics.ManifestSizeBytes.Set(0)
	} else {
		r.logger.Warn("manifest stat failed during storage scan", slog.Any("error", err))
	}

	snapshot := r.manifest.Snapshot()
	r.metrics.ManifestEntriesTotal.Set(float64(len(snapshot.Entries)))
	r.metrics.ManifestEntriesByType.Reset()
	r.metrics.ManifestEntriesByStatus.Reset()

	typeCounts := make(map[string]int)
	statusCounts := make(map[string]map[string]int)

	for _, entry := range snapshot.Entries {
		resourceType := entry.ResourceType
		if resourceType == "" {
			resourceType = "unknown"
		}
		status := entry.LastStatus
		if status == "" {
			status = "unknown"
		}

		typeCounts[resourceType]++
		if _, ok := statusCounts[resourceType]; !ok {
			statusCounts[resourceType] = make(map[string]int)
		}
		statusCounts[resourceType][status]++
	}

	for resourceType, count := range typeCounts {
		r.metrics.ManifestEntriesByType.WithLabelValues(resourceType).Set(float64(count))
	}
	for resourceType, counts := range statusCounts {
		for status, count := range counts {
			r.metrics.ManifestEntriesByStatus.WithLabelValues(resourceType, status).Set(float64(count))
		}
	}

	r.metrics.StorageScanDuration.Observe(time.Since(start).Seconds())
}
