package observability

import (
	"net/http"
	"runtime"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	Version = "dev"
	Commit  = "unknown"
)

type Metrics struct {
	HTTPRequestsTotal          *prometheus.CounterVec
	HTTPRequestDuration        *prometheus.HistogramVec
	HTTPInFlight               *prometheus.GaugeVec
	HTTPRequestBytesTotal      *prometheus.CounterVec
	HTTPResponseBytesTotal     *prometheus.CounterVec
	CacheRequestsTotal         *prometheus.CounterVec
	CacheFillTotal             *prometheus.CounterVec
	CacheFillDuration          *prometheus.HistogramVec
	CacheServedBytesTotal      *prometheus.CounterVec
	UpstreamRequestsTotal      *prometheus.CounterVec
	UpstreamRequestDuration    *prometheus.HistogramVec
	UpstreamDirectHealthy      prometheus.Gauge
	UpstreamRouteHealthy       *prometheus.GaugeVec
	UpstreamHealthchecks       *prometheus.CounterVec
	UpstreamHealthDuration     *prometheus.HistogramVec
	UpstreamFailoversTotal     *prometheus.CounterVec
	UpstreamRateLimited        *prometheus.CounterVec
	LeaderStatus               prometheus.Gauge
	ScraperRunsTotal           *prometheus.CounterVec
	ScraperRunDuration         *prometheus.HistogramVec
	ScraperLastSuccess         prometheus.Gauge
	ScraperJobsTotal           *prometheus.CounterVec
	ScraperJobDuration         *prometheus.HistogramVec
	ScraperInFlightJobs        prometheus.Gauge
	ScraperBytesWritten        *prometheus.CounterVec
	ScraperLastResourceSuccess *prometheus.GaugeVec
	PVCRootAccessible          prometheus.Gauge
	PVCRootUsedBytes           prometheus.Gauge
	PVCRootPayloadBytes        prometheus.Gauge
	PVCRootMetadataBytes       prometheus.Gauge
	PVCRootFilesTotal          prometheus.Gauge
	PVCRootMetadataFiles       prometheus.Gauge
	StorageScanDuration        prometheus.Histogram
	ManifestSizeBytes          prometheus.Gauge
	ManifestEntriesTotal       prometheus.Gauge
	ManifestEntriesByType      *prometheus.GaugeVec
	ManifestEntriesByStatus    *prometheus.GaugeVec
	BuildInfo                  *prometheus.GaugeVec
	ConfigInfo                 *prometheus.GaugeVec
}

func NewMetrics() *Metrics {
	metrics := &Metrics{
		HTTPRequestsTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_http_requests_total",
			Help: "Total HTTP requests grouped by method, path group, and status code.",
		}, []string{"method", "path_group", "status_code"}),
		HTTPRequestDuration: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "squadcalcapi_http_request_duration_seconds",
			Help:    "HTTP request duration in seconds grouped by method and path group.",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
		}, []string{"method", "path_group"}),
		HTTPInFlight: promauto.NewGaugeVec(prometheus.GaugeOpts{
			Name: "squadcalcapi_http_in_flight_requests",
			Help: "Current number of in-flight HTTP requests grouped by method and path group.",
		}, []string{"method", "path_group"}),
		HTTPRequestBytesTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_http_request_bytes_total",
			Help: "Total inbound HTTP request bytes grouped by method and path group.",
		}, []string{"method", "path_group"}),
		HTTPResponseBytesTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_http_response_bytes_total",
			Help: "Total outbound HTTP response bytes grouped by method and path group.",
		}, []string{"method", "path_group"}),
		CacheRequestsTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_cache_requests_total",
			Help: "Cache request outcomes grouped by path group and result.",
		}, []string{"path_group", "result"}),
		CacheFillTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_cache_fill_total",
			Help: "Cache fill outcomes grouped by path group, route name, proxy usage, and result.",
		}, []string{"path_group", "route_name", "proxy_used", "result"}),
		CacheFillDuration: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "squadcalcapi_cache_fill_duration_seconds",
			Help:    "Cache fill duration in seconds grouped by path group, route name, and proxy usage.",
			Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30},
		}, []string{"path_group", "route_name", "proxy_used"}),
		CacheServedBytesTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_cache_served_bytes_total",
			Help: "Total bytes served from cacheable endpoints grouped by path group and source.",
		}, []string{"path_group", "source"}),
		UpstreamRequestsTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_upstream_requests_total",
			Help: "Total upstream requests grouped by method, path group, route name, proxy usage, result, and status code.",
		}, []string{"method", "path_group", "route_name", "proxy_used", "result", "status_code"}),
		UpstreamRequestDuration: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "squadcalcapi_upstream_request_duration_seconds",
			Help:    "Upstream request duration in seconds grouped by method, path group, route name, and proxy usage.",
			Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30},
		}, []string{"method", "path_group", "route_name", "proxy_used"}),
		UpstreamDirectHealthy: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_upstream_direct_healthy",
			Help: "Direct upstream health status. 1 means healthy, 0 means unhealthy.",
		}),
		UpstreamRouteHealthy: promauto.NewGaugeVec(prometheus.GaugeOpts{
			Name: "squadcalcapi_upstream_route_healthy",
			Help: "Per-route upstream health/availability gauge. 1 means available, 0 means unavailable or cooling down.",
		}, []string{"route_name"}),
		UpstreamHealthchecks: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_upstream_healthchecks_total",
			Help: "Total direct upstream healthchecks grouped by result.",
		}, []string{"result"}),
		UpstreamHealthDuration: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "squadcalcapi_upstream_healthcheck_duration_seconds",
			Help:    "Direct upstream healthcheck duration in seconds grouped by result.",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5},
		}, []string{"result"}),
		UpstreamFailoversTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_upstream_failovers_total",
			Help: "Total upstream failovers grouped by path group, from-route, and to-route.",
		}, []string{"path_group", "from_route", "to_route"}),
		UpstreamRateLimited: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_upstream_rate_limited_total",
			Help: "Total upstream 429 responses grouped by method, path group, route name, and proxy usage.",
		}, []string{"method", "path_group", "route_name", "proxy_used"}),
		LeaderStatus: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_leader_status",
			Help: "Current leader status for this pod. 1 means leader, 0 means follower.",
		}),
		ScraperRunsTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_scraper_runs_total",
			Help: "Total scraper runs grouped by result.",
		}, []string{"result"}),
		ScraperRunDuration: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "squadcalcapi_scraper_run_duration_seconds",
			Help:    "Scraper run duration in seconds grouped by result.",
			Buckets: []float64{0.5, 1, 2, 5, 10, 30, 60, 120, 300, 600, 1800, 3600},
		}, []string{"result"}),
		ScraperLastSuccess: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_scraper_last_success_timestamp_seconds",
			Help: "Unix timestamp of the last successful scraper run.",
		}),
		ScraperJobsTotal: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_scraper_jobs_total",
			Help: "Total scraper jobs grouped by resource type and result.",
		}, []string{"resource_type", "result"}),
		ScraperJobDuration: promauto.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "squadcalcapi_scraper_job_duration_seconds",
			Help:    "Scraper job duration in seconds grouped by resource type and result.",
			Buckets: []float64{0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30, 60},
		}, []string{"resource_type", "result"}),
		ScraperInFlightJobs: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_scraper_in_flight_jobs",
			Help: "Current number of scraper jobs in flight.",
		}),
		ScraperBytesWritten: promauto.NewCounterVec(prometheus.CounterOpts{
			Name: "squadcalcapi_scraper_bytes_written_total",
			Help: "Total bytes written by scraper jobs grouped by resource type.",
		}, []string{"resource_type"}),
		ScraperLastResourceSuccess: promauto.NewGaugeVec(prometheus.GaugeOpts{
			Name: "squadcalcapi_scraper_last_resource_success_timestamp_seconds",
			Help: "Unix timestamp of the last successful scraper job grouped by resource type.",
		}, []string{"resource_type"}),
		PVCRootAccessible: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_pvc_root_accessible",
			Help: "Whether the PVC root is currently accessible to the application. 1 means accessible, 0 means inaccessible.",
		}),
		PVCRootUsedBytes: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_pvc_root_used_bytes",
			Help: "Approximate bytes used under the configured PVC root, as measured by application-side filesystem scan.",
		}),
		PVCRootPayloadBytes: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_pvc_root_payload_bytes",
			Help: "Approximate bytes used by mirrored payload files under the configured PVC root.",
		}),
		PVCRootMetadataBytes: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_pvc_root_metadata_bytes",
			Help: "Approximate bytes used by metadata and manifest files under the configured PVC root.",
		}),
		PVCRootFilesTotal: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_pvc_root_files_total",
			Help: "Total number of mirrored payload files under the configured PVC root.",
		}),
		PVCRootMetadataFiles: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_pvc_root_metadata_files_total",
			Help: "Total number of metadata and manifest files under the configured PVC root.",
		}),
		StorageScanDuration: promauto.NewHistogram(prometheus.HistogramOpts{
			Name:    "squadcalcapi_storage_scan_duration_seconds",
			Help:    "Duration of application-side storage and manifest scans in seconds.",
			Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30},
		}),
		ManifestSizeBytes: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_manifest_size_bytes",
			Help: "Manifest file size in bytes.",
		}),
		ManifestEntriesTotal: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "squadcalcapi_manifest_entries_total",
			Help: "Total number of manifest entries.",
		}),
		ManifestEntriesByType: promauto.NewGaugeVec(prometheus.GaugeOpts{
			Name: "squadcalcapi_manifest_entries_by_type",
			Help: "Current number of manifest entries grouped by resource type.",
		}, []string{"resource_type"}),
		ManifestEntriesByStatus: promauto.NewGaugeVec(prometheus.GaugeOpts{
			Name: "squadcalcapi_manifest_entries_by_status",
			Help: "Current number of manifest entries grouped by resource type and last status.",
		}, []string{"resource_type", "last_status"}),
		BuildInfo: promauto.NewGaugeVec(prometheus.GaugeOpts{
			Name: "squadcalcapi_build_info",
			Help: "Build information for the running binary.",
		}, []string{"version", "commit", "go_version"}),
		ConfigInfo: promauto.NewGaugeVec(prometheus.GaugeOpts{
			Name: "squadcalcapi_config_info",
			Help: "Selected runtime configuration exposed as informational labels.",
		}, []string{"scraper_enabled", "leader_election_enabled"}),
	}

	metrics.BuildInfo.WithLabelValues(Version, Commit, runtime.Version()).Set(1)
	return metrics
}

func (m *Metrics) SetConfigInfo(scraperEnabled bool, leaderElectionEnabled bool) {
	m.ConfigInfo.Reset()
	m.ConfigInfo.WithLabelValues(BoolString(scraperEnabled), BoolString(leaderElectionEnabled)).Set(1)
}

func Handler() http.Handler {
	return promhttp.Handler()
}

func BoolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
