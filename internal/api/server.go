package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"os"
	"strings"
	"time"

	"squadcalcapi/internal/config"
	"squadcalcapi/internal/enrichment/layers"
	"squadcalcapi/internal/observability"
	"squadcalcapi/internal/storage/mirror"
	"squadcalcapi/internal/upstream"
)

type StatusProvider interface {
	IsLeader() bool
	DirectHealthy() bool
}

type Server struct {
	cfg        config.HTTPConfig
	logger     *slog.Logger
	upstream   *upstream.Client
	mirror     *mirror.Store
	enrichment *layers.Service
	metrics    *observability.Metrics
	status     StatusProvider
	server     *http.Server
	pvcRoot    string
}

func NewServer(
	cfg config.HTTPConfig,
	pvcRoot string,
	logger *slog.Logger,
	upstreamClient *upstream.Client,
	mirrorStore *mirror.Store,
	enrichmentService *layers.Service,
	metrics *observability.Metrics,
	status StatusProvider,
) *Server {
	s := &Server{
		cfg:        cfg,
		logger:     logger,
		upstream:   upstreamClient,
		mirror:     mirrorStore,
		enrichment: enrichmentService,
		metrics:    metrics,
		status:     status,
		pvcRoot:    pvcRoot,
	}

	router := http.NewServeMux()
	router.Handle("/metrics", observability.Handler())
	router.HandleFunc("/livez", s.handleLivez)
	router.HandleFunc("/readyz", s.handleReadyz)
	router.HandleFunc("/healthz", s.handleHealthz)
	router.Handle("/", Chain(
		http.HandlerFunc(s.dispatch),
		CORSMiddleware(cfg, logger),
		MetricsMiddleware(metrics, cfg.APIPrefix),
		RequestIDMiddleware(logger),
		RecoverMiddleware(logger),
		AccessLogMiddleware(logger, cfg.APIPrefix),
	))

	s.server = &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           router,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	return s
}

func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		s.logger.Info("http server listening", slog.String("listen_addr", s.cfg.ListenAddr))
		errCh <- s.server.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
		defer cancel()
		return s.server.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *Server) dispatch(w http.ResponseWriter, r *http.Request) {
	switch ClassifyPath(r.Method, r.URL.Path, s.cfg.APIPrefix) {
	case RouteClassProxyWebSocket:
		s.handleProxyWebSocket(w, r)
	case RouteClassProxyGet:
		s.handleProxyGet(w, r)
	case RouteClassProxyPost:
		s.handleProxyPost(w, r)
	case RouteClassLayersGet:
		s.handleLayersGet(w, r)
	case RouteClassMirrorGet:
		s.handleMirrorGet(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleLivez(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
	})
}

func (s *Server) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	_, err := os.Stat(s.pvcRoot)
	statusCode := http.StatusOK
	status := "ready"
	if err != nil {
		statusCode = http.StatusServiceUnavailable
		status = "not_ready"
	}

	writeJSON(w, statusCode, map[string]any{
		"status":          status,
		"pvc_root":        s.pvcRoot,
		"direct_upstream": s.status.DirectHealthy(),
		"is_leader":       s.status.IsLeader(),
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"timestamp":       time.Now().UTC(),
		"direct_upstream": s.status.DirectHealthy(),
		"is_leader":       s.status.IsLeader(),
	})
}

func (s *Server) handleProxyGet(w http.ResponseWriter, r *http.Request) {
	s.handleProxyRequest(w, r)
}

func (s *Server) handleProxyPost(w http.ResponseWriter, r *http.Request) {
	s.handleProxyRequest(w, r)
}

func (s *Server) handleProxyWebSocket(w http.ResponseWriter, r *http.Request) {
	if !isWebSocketUpgrade(r) {
		w.Header().Set("Connection", "close")
		w.Header().Set("Upgrade", "websocket")
		http.Error(w, http.StatusText(http.StatusUpgradeRequired), http.StatusUpgradeRequired)
		return
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" && len(s.cfg.CORSAllowedOrigins) > 0 && !originAllowed(origin, s.cfg.CORSAllowedOrigins) {
		s.logger.Warn("websocket origin rejected", slog.String("path", r.URL.Path), slog.String("origin", origin))
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}

	targets, err := s.upstream.PrepareProxyTargets(r.Method, r.URL.Path, r.URL.RawQuery)
	if err != nil {
		s.logger.Error("websocket proxy target preparation failed", slog.String("path", r.URL.Path), slog.Any("error", err))
		http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		return
	}

	s.proxyWebSocketAttempt(w, r, targets, 0, time.Now())
}

func (s *Server) proxyWebSocketAttempt(w http.ResponseWriter, r *http.Request, targets []upstream.ProxyTarget, attempt int, start time.Time) {
	target := targets[attempt]
	proxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = target.URL.Scheme
			req.URL.Host = target.URL.Host
			req.URL.Path = target.URL.Path
			req.URL.RawPath = target.URL.RawPath
			req.URL.RawQuery = target.URL.RawQuery
			req.Host = target.URL.Host
			req.Header.Set("X-API-Key", target.APIKey)
		},
		Transport:     target.Transport,
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0),
		ModifyResponse: func(response *http.Response) error {
			s.upstream.ReportProxyResponse(r.Method, r.URL.Path, target.RouteName, target.ProxyUsed, response.StatusCode, time.Since(start))
			s.logger.Info(
				"websocket upstream handshake completed",
				slog.String("path", r.URL.Path),
				slog.String("route_name", target.RouteName),
				slog.Bool("proxy_used", target.ProxyUsed),
				slog.Int("status", response.StatusCode),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			)
			return nil
		},
		ErrorHandler: func(writer http.ResponseWriter, request *http.Request, proxyErr error) {
			s.upstream.ReportProxyTransportError(r.Method, r.URL.Path, target.RouteName, target.ProxyUsed, time.Since(start))
			s.logger.Warn(
				"websocket proxy route failed",
				slog.String("path", r.URL.Path),
				slog.String("route_name", target.RouteName),
				slog.Bool("proxy_used", target.ProxyUsed),
				slog.Any("error", proxyErr),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			)

			if attempt+1 < len(targets) {
				nextTarget := targets[attempt+1]
				if s.metrics != nil {
					pathGroup := observability.PathGroup(r.Method, r.URL.Path, s.cfg.APIPrefix)
					s.metrics.UpstreamFailoversTotal.WithLabelValues(pathGroup, target.RouteName, nextTarget.RouteName).Inc()
				}
				s.proxyWebSocketAttempt(writer, request, targets, attempt+1, start)
				return
			}

			s.logger.Error(
				"websocket proxy failed with no fallback routes left",
				slog.String("path", r.URL.Path),
				slog.String("route_name", target.RouteName),
				slog.Bool("proxy_used", target.ProxyUsed),
				slog.Any("error", proxyErr),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			)
			http.Error(writer, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		},
	}

	proxy.ServeHTTP(w, r)
}

func (s *Server) handleProxyRequest(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	response, err := s.upstream.Do(r.Context(), upstream.DoOptions{
		Method:      r.Method,
		Path:        r.URL.Path,
		Query:       r.URL.RawQuery,
		Headers:     r.Header.Clone(),
		Body:        r.Body,
		ContentType: r.Header.Get("Content-Type"),
	})
	if err != nil {
		s.logger.Error("proxy request failed", slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.Any("error", err))
		http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		return
	}
	defer response.Body.Close()

	copyResponseHeaders(w.Header(), response.Header)
	w.WriteHeader(response.StatusCode)
	if _, err := io.Copy(w, response.Body); err != nil {
		s.logger.Error("proxy response copy failed", slog.Any("error", err))
	}

	s.logger.Info(
		"proxy request completed",
		slog.String("method", r.Method),
		slog.String("path", r.URL.Path),
		slog.String("route_name", response.RouteName),
		slog.Bool("proxy_used", response.ProxyUsed),
		slog.Int("status", response.StatusCode),
		slog.Int64("duration_ms", time.Since(start).Milliseconds()),
	)
}

func (s *Server) handleMirrorGet(w http.ResponseWriter, r *http.Request) {
	resource, err := mirror.FromRequest(r)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	pathGroup := observability.PathGroup(r.Method, r.URL.Path, s.cfg.APIPrefix)

	if s.writeNotModifiedIfPossible(w, r, resource, pathGroup) {
		return
	}

	result, statusCode, err := s.loadCachedResource(r, resource, pathGroup)
	if err != nil {
		http.Error(w, http.StatusText(statusCode), statusCode)
		return
	}

	s.writeCachedResponse(w, result)
}

func (s *Server) handleLayersGet(w http.ResponseWriter, r *http.Request) {
	mapName := r.URL.Query().Get("map")
	if mapName == "" {
		http.Error(w, "missing map query parameter", http.StatusBadRequest)
		return
	}

	resource, err := mirror.FromRequest(r)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	pathGroup := observability.PathGroup(r.Method, r.URL.Path, s.cfg.APIPrefix)

	result, statusCode, err := s.loadCachedResource(r, resource, pathGroup)
	if err != nil {
		http.Error(w, http.StatusText(statusCode), statusCode)
		return
	}

	if result.StatusCode < 200 || result.StatusCode >= 300 {
		s.writeCachedResponse(w, result)
		return
	}

	data, err := s.enrichment.Enrich(mapName, result.Data)
	if err != nil {
		s.logger.Error("layer enrichment failed", slog.String("map_name", mapName), slog.Any("error", err))
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

type cachedResourceResult struct {
	Data             []byte
	ContentType      string
	StatusCode       int
	Source           string
	RouteName        string
	ProxyUsed        bool
	Metadata         mirror.Metadata
	BrowserCacheable bool
}

func cacheLogFields(r *http.Request, resource mirror.Resource) []any {
	fields := []any{
		slog.String("path", r.URL.Path),
		slog.String("query", r.URL.RawQuery),
		slog.String("resource_key", resourceLogKey(resource)),
	}

	if layerName := r.URL.Query().Get("name"); layerName != "" {
		fields = append(fields, slog.String("layer_name", layerName))
	}
	if mapName := r.URL.Query().Get("map"); mapName != "" {
		fields = append(fields, slog.String("map_name", mapName))
	}

	return fields
}

func resourceLogKey(resource mirror.Resource) string {
	key := strings.Trim(resource.RelativePath, "/")
	if resource.FileName == "" || resource.FileName == "index.json" {
		return key
	}
	if key == "" {
		return resource.FileName
	}
	return key + "/" + resource.FileName
}

func appendLogFields(base []any, extra ...any) []any {
	fields := make([]any, 0, len(base)+len(extra))
	fields = append(fields, base...)
	fields = append(fields, extra...)
	return fields
}

func (s *Server) loadCachedResource(r *http.Request, resource mirror.Resource, pathGroup string) (cachedResourceResult, int, error) {
	logFields := cacheLogFields(r, resource)
	cacheResult := "miss"
	blob, err := s.mirror.Read(r.Context(), resource)
	if err == nil {
		if isLikelyCompressedJSON(resource, blob.Data) {
			cacheResult = "bypass_corrupt"
			s.logger.Warn("cached resource looks compressed and will be bypassed", logFields...)
		} else {
			if s.metrics != nil {
				s.metrics.CacheRequestsTotal.WithLabelValues(pathGroup, "hit").Inc()
				s.metrics.CacheServedBytesTotal.WithLabelValues(pathGroup, "mirror").Add(float64(len(blob.Data)))
			}
			return cachedResourceResult{
				Data:             blob.Data,
				ContentType:      blob.ContentType,
				StatusCode:       http.StatusOK,
				Source:           "mirror",
				Metadata:         blob.Metadata,
				BrowserCacheable: isBrowserCacheableResource(resource),
			}, http.StatusOK, nil
		}
	}
	if err != nil && !os.IsNotExist(err) {
		s.logger.Error("mirror read failed", appendLogFields(logFields, slog.Any("error", err))...)
		return cachedResourceResult{}, http.StatusInternalServerError, err
	}
	if s.metrics != nil {
		s.metrics.CacheRequestsTotal.WithLabelValues(pathGroup, cacheResult).Inc()
	}

	start := time.Now()
	response, err := s.upstream.Do(r.Context(), upstream.DoOptions{
		Method: http.MethodGet,
		Path:   r.URL.Path,
		Query:  r.URL.RawQuery,
	})
	if err != nil {
		if s.metrics != nil {
			s.metrics.CacheFillTotal.WithLabelValues(pathGroup, "unknown", "false", "upstream_error").Inc()
			s.metrics.CacheFillDuration.WithLabelValues(pathGroup, "unknown", "false").Observe(time.Since(start).Seconds())
		}
		s.logger.Error("read-through upstream fetch failed", appendLogFields(logFields, slog.Any("error", err))...)
		return cachedResourceResult{}, http.StatusBadGateway, err
	}
	defer response.Body.Close()

	data, err := io.ReadAll(response.Body)
	if err != nil {
		s.logger.Error("read-through upstream read failed", appendLogFields(logFields, slog.Any("error", err))...)
		return cachedResourceResult{}, http.StatusBadGateway, err
	}

	data, err = normalizeUpstreamPayload(resource, response.Header, data)
	if err != nil {
		s.logger.Error("read-through upstream payload normalization failed", appendLogFields(logFields, slog.Any("error", err))...)
		return cachedResourceResult{}, http.StatusBadGateway, err
	}

	contentType := response.Header.Get("Content-Type")
	if contentType == "" {
		contentType = resource.ContentType
	}

	result := cachedResourceResult{
		Data:             data,
		ContentType:      contentType,
		StatusCode:       response.StatusCode,
		Source:           "upstream",
		RouteName:        response.RouteName,
		ProxyUsed:        response.ProxyUsed,
		BrowserCacheable: isBrowserCacheableResource(resource),
	}

	if response.StatusCode >= 200 && response.StatusCode < 300 {
		cacheCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if _, err := s.mirror.Write(cacheCtx, resource, data); err != nil {
			if s.metrics != nil {
				s.metrics.CacheFillTotal.WithLabelValues(pathGroup, response.RouteName, observability.BoolString(response.ProxyUsed), "write_error").Inc()
				s.metrics.CacheFillDuration.WithLabelValues(pathGroup, response.RouteName, observability.BoolString(response.ProxyUsed)).Observe(time.Since(start).Seconds())
			}
			s.logger.Error("read-through cache write failed", appendLogFields(logFields, slog.Any("error", err))...)
			if result.BrowserCacheable {
				result.Metadata = mirror.BuildMetadata(resource, r.URL.Path, data, time.Now().UTC())
			}
		} else {
			if s.metrics != nil {
				s.metrics.CacheFillTotal.WithLabelValues(pathGroup, response.RouteName, observability.BoolString(response.ProxyUsed), "success").Inc()
				s.metrics.CacheFillDuration.WithLabelValues(pathGroup, response.RouteName, observability.BoolString(response.ProxyUsed)).Observe(time.Since(start).Seconds())
			}
			if metadata, describeErr := s.mirror.Describe(cacheCtx, resource); describeErr != nil {
				s.logger.Warn("read-through cache metadata load failed", appendLogFields(logFields, slog.Any("error", describeErr))...)
				if result.BrowserCacheable {
					result.Metadata = mirror.BuildMetadata(resource, r.URL.Path, data, time.Now().UTC())
				}
			} else {
				result.Metadata = metadata
			}
			s.logger.Info(
				"resource cached from upstream",
				appendLogFields(logFields,
					slog.String("route_name", response.RouteName),
					slog.Bool("proxy_used", response.ProxyUsed),
					slog.Int64("bytes", int64(len(data))),
					slog.Int64("duration_ms", time.Since(start).Milliseconds()),
				)...,
			)
		}
	} else {
		if s.metrics != nil {
			s.metrics.CacheFillTotal.WithLabelValues(pathGroup, response.RouteName, observability.BoolString(response.ProxyUsed), "upstream_non_success").Inc()
			s.metrics.CacheFillDuration.WithLabelValues(pathGroup, response.RouteName, observability.BoolString(response.ProxyUsed)).Observe(time.Since(start).Seconds())
		}
		s.logger.Warn(
			"read-through upstream returned non-success status",
			appendLogFields(logFields,
				slog.String("route_name", response.RouteName),
				slog.Bool("proxy_used", response.ProxyUsed),
				slog.Int("status", response.StatusCode),
				slog.Int64("bytes", int64(len(data))),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			)...,
		)
	}
	if s.metrics != nil && len(data) > 0 {
		s.metrics.CacheServedBytesTotal.WithLabelValues(pathGroup, "upstream").Add(float64(len(data)))
	}

	return result, http.StatusOK, nil
}

func (s *Server) writeCachedResponse(w http.ResponseWriter, result cachedResourceResult) {
	if result.BrowserCacheable && result.Metadata.ETag != "" {
		applyBrowserCacheHeaders(w.Header(), s.cfg, result.Metadata)
	}
	if result.ContentType != "" {
		w.Header().Set("Content-Type", result.ContentType)
	}
	w.WriteHeader(result.StatusCode)
	_, _ = w.Write(result.Data)
}

func (s *Server) writeNotModifiedIfPossible(w http.ResponseWriter, r *http.Request, resource mirror.Resource, pathGroup string) bool {
	if !isBrowserCacheableResource(resource) {
		return false
	}

	metadata, err := s.mirror.Describe(r.Context(), resource)
	if err != nil {
		if !os.IsNotExist(err) {
			s.logger.Warn("asset metadata lookup failed", slog.String("path", r.URL.Path), slog.Any("error", err))
		}
		return false
	}

	if !requestNotModified(r, metadata) {
		return false
	}

	if s.metrics != nil {
		s.metrics.CacheRequestsTotal.WithLabelValues(pathGroup, "not_modified").Inc()
	}
	applyBrowserCacheHeaders(w.Header(), s.cfg, metadata)
	w.WriteHeader(http.StatusNotModified)
	return true
}

func copyResponseHeaders(dst http.Header, src http.Header) {
	for key, values := range src {
		switch http.CanonicalHeaderKey(key) {
		case "Connection", "Keep-Alive", "Transfer-Encoding", "Upgrade",
			"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials",
			"Access-Control-Allow-Headers", "Access-Control-Allow-Methods",
			"Access-Control-Expose-Headers", "Access-Control-Max-Age":
			continue
		}
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func normalizeUpstreamPayload(resource mirror.Resource, headers http.Header, data []byte) ([]byte, error) {
	if !isJSONResource(resource) {
		return data, nil
	}

	contentEncoding := strings.ToLower(strings.TrimSpace(headers.Get("Content-Encoding")))
	if contentEncoding == "" && !hasGzipMagic(data) {
		return data, nil
	}
	if contentEncoding != "" && contentEncoding != "gzip" && !hasGzipMagic(data) {
		return data, nil
	}

	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	return io.ReadAll(reader)
}

func isLikelyCompressedJSON(resource mirror.Resource, data []byte) bool {
	return isJSONResource(resource) && hasGzipMagic(data)
}

func isJSONResource(resource mirror.Resource) bool {
	return strings.EqualFold(resource.FileName, "index.json") || strings.HasSuffix(strings.ToLower(resource.FileName), ".json")
}

func hasGzipMagic(data []byte) bool {
	return len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b
}

func isWebSocketUpgrade(r *http.Request) bool {
	if !strings.EqualFold(r.Method, http.MethodGet) {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return false
	}

	for _, token := range strings.Split(r.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
			return true
		}
	}
	return false
}
