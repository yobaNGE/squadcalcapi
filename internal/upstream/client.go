package upstream

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"squadcalcapi/internal/config"
	"squadcalcapi/internal/observability"
)

type Client struct {
	baseURL       string
	apiPrefix     string
	apiKey        string
	timeout       time.Duration
	healthPath    string
	logger        *slog.Logger
	metrics       *observability.Metrics
	direct        *routeClient
	proxies       []*routeClient
	mu            sync.RWMutex
	directHealthy bool
}

type DoOptions struct {
	Method      string
	Path        string
	Query       string
	Headers     http.Header
	Body        io.Reader
	ContentType string
}

type ProxyTarget struct {
	URL       *url.URL
	RouteName string
	ProxyUsed bool
	Transport http.RoundTripper
	APIKey    string
}

type UpstreamResponse struct {
	StatusCode int
	Header     http.Header
	Body       io.ReadCloser
	RouteName  string
	ProxyUsed  bool
}

func NewClient(cfg config.UpstreamConfig, logger *slog.Logger, metrics *observability.Metrics) (*Client, error) {
	directTransport := http.DefaultTransport.(*http.Transport).Clone()
	directTransport.Proxy = nil
	direct := &routeClient{
		name:      "direct",
		transport: directTransport,
		httpClient: &http.Client{
			Timeout:   cfg.Timeout,
			Transport: directTransport,
		},
	}
	if metrics != nil {
		metrics.UpstreamDirectHealthy.Set(1)
		metrics.UpstreamRouteHealthy.WithLabelValues("direct").Set(1)
	}

	proxies := make([]*routeClient, 0, len(cfg.ProxyPool))
	for _, proxyCfg := range cfg.ProxyPool {
		client, err := newProxyRoute(proxyCfg, cfg.Timeout)
		if err != nil {
			logger.Warn("proxy route skipped", slog.String("proxy_name", proxyCfg.Name), slog.Any("error", err))
			continue
		}
		proxies = append(proxies, client)
		if metrics != nil {
			metrics.UpstreamRouteHealthy.WithLabelValues(client.name).Set(1)
		}
	}

	return &Client{
		baseURL:       strings.TrimRight(cfg.BaseURL, "/"),
		apiPrefix:     cfg.APIPrefix,
		apiKey:        cfg.APIKey,
		timeout:       cfg.Timeout,
		healthPath:    normalizePath(cfg.APIPrefix) + "/health",
		logger:        logger,
		metrics:       metrics,
		direct:        direct,
		proxies:       proxies,
		directHealthy: true,
	}, nil
}

func (c *Client) Do(ctx context.Context, opts DoOptions) (*UpstreamResponse, error) {
	routeCandidates := c.routeCandidates()
	var lastErr error
	pathGroup := observability.PathGroup(opts.Method, opts.Path, c.apiPrefix)
	failedRoute := ""

	for _, candidate := range routeCandidates {
		start := time.Now()
		response, err := c.doWithRoute(ctx, candidate, opts)
		duration := time.Since(start).Seconds()
		if err == nil {
			c.recordUpstreamRequest(opts.Method, pathGroup, candidate.name, candidate.proxyUsed, "response", response.StatusCode, duration)
			if response.StatusCode == http.StatusTooManyRequests && c.metrics != nil {
				c.metrics.UpstreamRateLimited.WithLabelValues(strings.ToUpper(opts.Method), pathGroup, candidate.name, observability.BoolString(candidate.proxyUsed)).Inc()
			}
			if candidate.name == "direct" {
				c.setDirectHealthy(true)
			}
			c.setRouteHealthy(candidate.name, true)
			if failedRoute != "" && failedRoute != candidate.name && c.metrics != nil {
				c.metrics.UpstreamFailoversTotal.WithLabelValues(pathGroup, failedRoute, candidate.name).Inc()
			}
			return response, nil
		}

		c.recordUpstreamRequest(opts.Method, pathGroup, candidate.name, candidate.proxyUsed, "transport_error", 0, duration)
		lastErr = err
		c.logger.Warn(
			"upstream request failed",
			slog.String("route_name", candidate.name),
			slog.Bool("proxy_used", candidate.proxyUsed),
			slog.String("method", opts.Method),
			slog.String("path", opts.Path),
			slog.Any("error", err),
		)

		if candidate.name == "direct" {
			c.setDirectHealthy(false)
		} else {
			candidate.MarkFailure()
		}
		c.setRouteHealthy(candidate.name, false)
		if failedRoute == "" {
			failedRoute = candidate.name
		}
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("no upstream routes available")
	}
	return nil, lastErr
}

func (c *Client) CheckDirectHealth(ctx context.Context) error {
	response, err := c.doWithRoute(ctx, c.direct, DoOptions{Method: http.MethodGet, Path: c.healthPath})
	if err != nil {
		c.setDirectHealthy(false)
		return err
	}
	defer response.Body.Close()
	c.setDirectHealthy(response.StatusCode >= 200 && response.StatusCode < 500)
	return nil
}

func (c *Client) DirectHealthy() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.directHealthy
}

func (c *Client) PrepareProxyTarget(method string, path string, query string) (ProxyTarget, error) {
	targets, err := c.PrepareProxyTargets(method, path, query)
	if err != nil {
		return ProxyTarget{}, err
	}
	return targets[0], nil
}

func (c *Client) PrepareProxyTargets(method string, path string, query string) ([]ProxyTarget, error) {
	routeCandidates := c.routeCandidates()
	if len(routeCandidates) == 0 {
		return nil, fmt.Errorf("no upstream routes available")
	}

	baseURL, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, fmt.Errorf("parse upstream base url: %w", err)
	}

	basePath := strings.TrimRight(baseURL.Path, "/")
	targetPath := normalizePath(path)
	targets := make([]ProxyTarget, 0, len(routeCandidates))
	for _, candidate := range routeCandidates {
		targetURL := *baseURL
		targetURL.Path = basePath + targetPath
		targetURL.RawPath = targetURL.Path
		targetURL.RawQuery = query

		targets = append(targets, ProxyTarget{
			URL:       &targetURL,
			RouteName: candidate.name,
			ProxyUsed: candidate.proxyUsed,
			Transport: candidate.transport,
			APIKey:    c.apiKey,
		})
	}

	return targets, nil
}

func (c *Client) setDirectHealthy(value bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.directHealthy = value
	if c.metrics != nil {
		if value {
			c.metrics.UpstreamDirectHealthy.Set(1)
			c.metrics.UpstreamRouteHealthy.WithLabelValues("direct").Set(1)
		} else {
			c.metrics.UpstreamDirectHealthy.Set(0)
			c.metrics.UpstreamRouteHealthy.WithLabelValues("direct").Set(0)
		}
	}
}

func (c *Client) ReportProxyResponse(method string, path string, routeName string, proxyUsed bool, statusCode int, duration time.Duration) {
	pathGroup := observability.PathGroup(method, path, c.apiPrefix)
	c.recordUpstreamRequest(method, pathGroup, routeName, proxyUsed, "response", statusCode, duration.Seconds())
	if statusCode == http.StatusTooManyRequests && c.metrics != nil {
		c.metrics.UpstreamRateLimited.WithLabelValues(strings.ToUpper(method), pathGroup, routeName, observability.BoolString(proxyUsed)).Inc()
	}
	if routeName == "direct" {
		c.setDirectHealthy(true)
	}
	c.setRouteHealthy(routeName, true)
}

func (c *Client) ReportProxyTransportError(method string, path string, routeName string, proxyUsed bool, duration time.Duration) {
	pathGroup := observability.PathGroup(method, path, c.apiPrefix)
	c.recordUpstreamRequest(method, pathGroup, routeName, proxyUsed, "transport_error", 0, duration.Seconds())
	if routeName == "direct" {
		c.setDirectHealthy(false)
		return
	}

	for _, candidate := range c.proxies {
		if candidate.name != routeName {
			continue
		}
		candidate.MarkFailure()
		break
	}
	c.setRouteHealthy(routeName, false)
}

func (c *Client) doWithRoute(ctx context.Context, route *routeClient, opts DoOptions) (*UpstreamResponse, error) {
	targetURL := c.baseURL + normalizePath(opts.Path)
	if opts.Query != "" {
		targetURL += "?" + opts.Query
	}

	req, err := http.NewRequestWithContext(ctx, opts.Method, targetURL, opts.Body)
	if err != nil {
		return nil, fmt.Errorf("create upstream request: %w", err)
	}

	copyHeaders(req.Header, opts.Headers)
	req.Header.Set("X-API-Key", c.apiKey)
	if opts.ContentType != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", opts.ContentType)
	}

	response, err := route.httpClient.Do(req)
	if err != nil {
		return nil, err
	}

	return &UpstreamResponse{
		StatusCode: response.StatusCode,
		Header:     response.Header.Clone(),
		Body:       response.Body,
		RouteName:  route.name,
		ProxyUsed:  route.proxyUsed,
	}, nil
}

func (c *Client) routeCandidates() []*routeClient {
	candidates := make([]*routeClient, 0, 1+len(c.proxies))
	if c.DirectHealthy() {
		candidates = append(candidates, c.direct)
	}

	now := time.Now()
	for _, candidate := range c.proxies {
		if candidate.Available(now) {
			candidates = append(candidates, candidate)
		}
	}

	if !c.DirectHealthy() {
		candidates = append(candidates, c.direct)
	}

	return candidates
}

func normalizePath(path string) string {
	if path == "" {
		return "/"
	}
	if strings.HasPrefix(path, "/") {
		return path
	}
	return "/" + path
}

func copyHeaders(dst http.Header, src http.Header) {
	if src == nil {
		return
	}
	for key, values := range src {
		if strings.EqualFold(key, "Host") {
			continue
		}
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

type routeClient struct {
	name       string
	transport  http.RoundTripper
	httpClient *http.Client
	proxyUsed  bool
	cooldown   time.Duration
	mu         sync.RWMutex
	retryAfter time.Time
}

func (r *routeClient) Available(now time.Time) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return now.After(r.retryAfter) || now.Equal(r.retryAfter)
}

func (r *routeClient) MarkFailure() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cooldown <= 0 {
		r.cooldown = 30 * time.Second
	}
	r.retryAfter = time.Now().Add(r.cooldown)
}

func newProxyRoute(cfg config.ProxyConfig, timeout time.Duration) (*routeClient, error) {
	parsed, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse proxy url: %w", err)
	}

	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = http.ProxyURL(parsed)
		return &routeClient{
			name:      cfg.Name,
			transport: transport,
			httpClient: &http.Client{
				Timeout:   timeout,
				Transport: transport,
			},
			proxyUsed: true,
			cooldown:  cfg.Cooldown,
		}, nil
	case "socks5", "socks5h":
		dialer, err := proxy.SOCKS5("tcp", parsed.Host, authFromURL(parsed), proxy.Direct)
		if err != nil {
			return nil, fmt.Errorf("create socks5 dialer: %w", err)
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil
		transport.DialContext = func(ctx context.Context, network string, addr string) (net.Conn, error) {
			type dialResult struct {
				conn net.Conn
				err  error
			}

			resultCh := make(chan dialResult, 1)
			go func() {
				conn, dialErr := dialer.Dial(network, addr)
				resultCh <- dialResult{conn: conn, err: dialErr}
			}()

			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case result := <-resultCh:
				return result.conn, result.err
			}
		}

		return &routeClient{
			name:      cfg.Name,
			transport: transport,
			httpClient: &http.Client{
				Timeout:   timeout,
				Transport: transport,
			},
			proxyUsed: true,
			cooldown:  cfg.Cooldown,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", parsed.Scheme)
	}
}

func authFromURL(parsed *url.URL) *proxy.Auth {
	if parsed.User == nil {
		return nil
	}

	password, _ := parsed.User.Password()
	return &proxy.Auth{
		User:     parsed.User.Username(),
		Password: password,
	}
}

func (c *Client) setRouteHealthy(routeName string, healthy bool) {
	if c.metrics == nil {
		return
	}
	if healthy {
		c.metrics.UpstreamRouteHealthy.WithLabelValues(routeName).Set(1)
		return
	}
	c.metrics.UpstreamRouteHealthy.WithLabelValues(routeName).Set(0)
}

func (c *Client) recordUpstreamRequest(method string, pathGroup string, routeName string, proxyUsed bool, result string, statusCode int, durationSeconds float64) {
	if c.metrics == nil {
		return
	}

	method = strings.ToUpper(method)
	status := "error"
	if statusCode > 0 {
		status = strconv.Itoa(statusCode)
	}
	proxyLabel := observability.BoolString(proxyUsed)

	c.metrics.UpstreamRequestsTotal.WithLabelValues(method, pathGroup, routeName, proxyLabel, result, status).Inc()
	c.metrics.UpstreamRequestDuration.WithLabelValues(method, pathGroup, routeName, proxyLabel).Observe(durationSeconds)
}
