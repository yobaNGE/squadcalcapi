package api

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"squadcalcapi/internal/config"
	"squadcalcapi/internal/logging"
	"squadcalcapi/internal/observability"
)

type Middleware func(http.Handler) http.Handler

func Chain(handler http.Handler, middlewares ...Middleware) http.Handler {
	current := handler
	for idx := len(middlewares) - 1; idx >= 0; idx-- {
		current = middlewares[idx](current)
	}
	return current
}

func RequestIDMiddleware(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := r.Header.Get("X-Request-ID")
			if requestID == "" {
				requestID = newRequestID()
			}

			ctxLogger := logger.With(
				slog.String("request_id", requestID),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
			)

			w.Header().Set("X-Request-ID", requestID)
			next.ServeHTTP(w, r.WithContext(logging.With(r.Context(), ctxLogger)))
		})
	}
}

func RecoverMiddleware(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				recovered := recover()
				if recovered == nil {
					return
				}

				logging.FromContext(r.Context(), logger).Error(
					"http request panicked",
					slog.Any("panic", recovered),
				)
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}()

			next.ServeHTTP(w, r)
		})
	}
}

func CORSMiddleware(cfg config.HTTPConfig, logger *slog.Logger) Middleware {
	allowedOrigins := append([]string(nil), cfg.CORSAllowedOrigins...)
	allowedMethods := normalizeTokenSet(cfg.CORSAllowedMethods)
	allowedHeaders := normalizeTokenSet(cfg.CORSAllowedHeaders)
	exposedHeaders := strings.Join(cfg.CORSExposedHeaders, ", ")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			addVaryHeader(w.Header(), "Origin")
			addVaryHeader(w.Header(), "Access-Control-Request-Method")
			addVaryHeader(w.Header(), "Access-Control-Request-Headers")

			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin == "" {
				next.ServeHTTP(w, r)
				return
			}

			if !originAllowed(origin, allowedOrigins) {
				if isPreflightRequest(r) {
					logging.FromContext(r.Context(), logger).Warn("cors preflight rejected", slog.String("origin", origin), slog.String("path", r.URL.Path))
					http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			w.Header().Set("Access-Control-Allow-Origin", origin)
			if cfg.CORSAllowCredentials {
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			}
			if exposedHeaders != "" {
				w.Header().Set("Access-Control-Expose-Headers", exposedHeaders)
			}

			if !isPreflightRequest(r) {
				next.ServeHTTP(w, r)
				return
			}

			requestMethod := strings.ToUpper(strings.TrimSpace(r.Header.Get("Access-Control-Request-Method")))
			if requestMethod == "" || !allowedMethods[requestMethod] {
				logging.FromContext(r.Context(), logger).Warn("cors preflight rejected due to method", slog.String("origin", origin), slog.String("request_method", requestMethod), slog.String("path", r.URL.Path))
				http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}

			requestHeaders := requestedHeaders(r.Header.Get("Access-Control-Request-Headers"))
			for _, header := range requestHeaders {
				if !allowedHeaders[header] {
					logging.FromContext(r.Context(), logger).Warn("cors preflight rejected due to header", slog.String("origin", origin), slog.String("request_header", header), slog.String("path", r.URL.Path))
					http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
					return
				}
			}

			w.Header().Set("Access-Control-Allow-Methods", strings.Join(cfg.CORSAllowedMethods, ", "))
			w.Header().Set("Access-Control-Allow-Headers", strings.Join(cfg.CORSAllowedHeaders, ", "))
			if cfg.CORSMaxAge > 0 {
				w.Header().Set("Access-Control-Max-Age", strconv.FormatInt(int64(cfg.CORSMaxAge/time.Second), 10))
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
}

func AccessLogMiddleware(logger *slog.Logger, apiPrefix string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			pathGroup := observability.PathGroup(r.Method, r.URL.Path, apiPrefix)

			next.ServeHTTP(recorder, r)

			clientIP := clientIPFromRequest(r)
			logging.FromContext(r.Context(), logger).Info(
				"http request completed",
				slog.String("log_type", "access"),
				slog.String("client_ip", clientIP),
				slog.String("query", r.URL.RawQuery),
				slog.Int("status", recorder.status),
				slog.String("status_class", statusClass(recorder.status)),
				slog.Int64("bytes_in", r.ContentLength),
				slog.Int64("bytes_out", recorder.bytesOut),
				slog.String("user_agent", r.UserAgent()),
				slog.String("route_class", string(ClassifyPath(r.Method, r.URL.Path, apiPrefix))),
				slog.String("path_group", pathGroup),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			)
		})
	}
}

func MetricsMiddleware(metrics *observability.Metrics, apiPrefix string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			method := strings.ToUpper(r.Method)
			pathGroup := observability.PathGroup(method, r.URL.Path, apiPrefix)
			metrics.HTTPInFlight.WithLabelValues(method, pathGroup).Inc()
			defer metrics.HTTPInFlight.WithLabelValues(method, pathGroup).Dec()

			recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(recorder, r)

			statusCode := strconv.Itoa(recorder.status)
			metrics.HTTPRequestsTotal.WithLabelValues(method, pathGroup, statusCode).Inc()
			metrics.HTTPRequestDuration.WithLabelValues(method, pathGroup).Observe(time.Since(start).Seconds())

			if r.ContentLength > 0 {
				metrics.HTTPRequestBytesTotal.WithLabelValues(method, pathGroup).Add(float64(r.ContentLength))
			}
			if recorder.bytesOut > 0 {
				metrics.HTTPResponseBytesTotal.WithLabelValues(method, pathGroup).Add(float64(recorder.bytesOut))
			}
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status   int
	bytesOut int64
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(data []byte) (int, error) {
	written, err := s.ResponseWriter.Write(data)
	s.bytesOut += int64(written)
	return written, err
}

func (s *statusRecorder) Flush() {
	flusher, ok := s.ResponseWriter.(http.Flusher)
	if !ok {
		return
	}
	flusher.Flush()
}

func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := s.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, fmt.Errorf("response writer does not support hijacking")
	}
	return hijacker.Hijack()
}

func (s *statusRecorder) ReadFrom(reader io.Reader) (int64, error) {
	readerFrom, ok := s.ResponseWriter.(io.ReaderFrom)
	if !ok {
		type onlyWriter struct {
			io.Writer
		}
		return io.Copy(onlyWriter{Writer: s}, reader)
	}
	written, err := readerFrom.ReadFrom(reader)
	s.bytesOut += written
	return written, err
}

func (s *statusRecorder) Push(target string, opts *http.PushOptions) error {
	pusher, ok := s.ResponseWriter.(http.Pusher)
	if !ok {
		return http.ErrNotSupported
	}
	return pusher.Push(target, opts)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

func clientIPFromRequest(r *http.Request) string {
	for _, header := range []string{"CF-Connecting-IP", "X-Forwarded-For", "X-Real-IP"} {
		value := strings.TrimSpace(r.Header.Get(header))
		if value == "" {
			continue
		}
		if header == "X-Forwarded-For" {
			parts := strings.Split(value, ",")
			if len(parts) > 0 {
				return strings.TrimSpace(parts[0])
			}
		}
		return value
	}

	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func newRequestID() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(bytes[:])
}

func isPreflightRequest(r *http.Request) bool {
	return r.Method == http.MethodOptions && strings.TrimSpace(r.Header.Get("Access-Control-Request-Method")) != ""
}

func originAllowed(origin string, allowedOrigins []string) bool {
	if len(allowedOrigins) == 0 {
		return false
	}

	parsedOrigin, err := url.Parse(origin)
	if err != nil || parsedOrigin.Scheme == "" || parsedOrigin.Host == "" {
		return false
	}

	for _, allowedOrigin := range allowedOrigins {
		allowedOrigin = strings.TrimSpace(allowedOrigin)
		if allowedOrigin == "" {
			continue
		}
		if allowedOrigin == "*" {
			return true
		}
		if strings.EqualFold(origin, allowedOrigin) {
			return true
		}
		if matchesWildcardOrigin(parsedOrigin, allowedOrigin) {
			return true
		}
	}
	return false
}

func matchesWildcardOrigin(origin *url.URL, pattern string) bool {
	parsedPattern, err := url.Parse(pattern)
	if err != nil || parsedPattern.Scheme == "" || parsedPattern.Host == "" {
		return false
	}
	if !strings.Contains(parsedPattern.Host, "*.") {
		return false
	}
	if !strings.EqualFold(origin.Scheme, parsedPattern.Scheme) {
		return false
	}

	expectedSuffix := strings.TrimPrefix(strings.ToLower(parsedPattern.Host), "*")
	originHost := strings.ToLower(origin.Host)
	return strings.HasSuffix(originHost, expectedSuffix) && originHost != strings.TrimPrefix(expectedSuffix, ".")
}

func requestedHeaders(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = http.CanonicalHeaderKey(strings.TrimSpace(part))
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func normalizeTokenSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		out[value] = true
	}
	return out
}

func addVaryHeader(header http.Header, value string) {
	existing := header.Values("Vary")
	for _, current := range existing {
		for _, part := range strings.Split(current, ",") {
			if strings.EqualFold(strings.TrimSpace(part), value) {
				return
			}
		}
	}
	header.Add("Vary", value)
}

func statusClass(status int) string {
	switch {
	case status >= 100 && status < 200:
		return "1xx"
	case status >= 200 && status < 300:
		return "2xx"
	case status >= 300 && status < 400:
		return "3xx"
	case status >= 400 && status < 500:
		return "4xx"
	case status >= 500 && status < 600:
		return "5xx"
	default:
		return "unknown"
	}
}
