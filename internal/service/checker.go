package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"uptime-monitor/internal/models"
	"uptime-monitor/internal/repository"
)

const (
	defaultPollInterval    = 5 * time.Second
	defaultCleanupInterval = 1 * time.Hour
	defaultSaveTimeout     = 5 * time.Second
	maxRedirects           = 10
)

// ErrBlockedAddress is returned when a target URL resolves to a disallowed IP range.
var ErrBlockedAddress = errors.New("target address is blocked")

type ipResolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

type dialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// CheckerConfig configures the background uptime checker and retention worker.
type CheckerConfig struct {
	Timeout       time.Duration
	PoolSize      int
	RetentionDays int
	PollInterval  time.Duration
	CleanupEvery  time.Duration
}

// CheckerOption customizes optional Checker internals (primarily for tests).
type CheckerOption func(*Checker)

// WithResolver overrides the DNS resolver used during SSRF validation.
func WithResolver(r ipResolver) CheckerOption {
	return func(c *Checker) {
		if r != nil {
			c.resolver = r
		}
	}
}

func withDialFunc(fn dialFunc) CheckerOption {
	return func(c *Checker) {
		if fn != nil {
			c.rawDial = fn
		}
	}
}

func withAllowPrivateIPs(allow bool) CheckerOption {
	return func(c *Checker) {
		c.allowPrivateIPs = allow
	}
}

// Checker schedules HTTP probes against active monitors using a bounded worker pool
// and periodically deletes expired check records.
type Checker struct {
	monitors        repository.MonitorRepository
	checks          repository.CheckRepository
	logger          *slog.Logger
	timeout         time.Duration
	poolSize        int
	retentionDays   int
	pollInterval    time.Duration
	cleanupEvery    time.Duration
	resolver        ipResolver
	rawDial         dialFunc
	allowPrivateIPs bool
	now             func() time.Time
	client          *http.Client

	mu            sync.Mutex
	lastScheduled map[int64]time.Time
	inFlight      map[int64]bool
}

// NewChecker constructs a Checker with SSRF protection enabled by default.
func NewChecker(
	monitors repository.MonitorRepository,
	checks repository.CheckRepository,
	logger *slog.Logger,
	cfg CheckerConfig,
	opts ...CheckerOption,
) *Checker {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	poolSize := cfg.PoolSize
	if poolSize <= 0 {
		poolSize = 10
	}
	retentionDays := cfg.RetentionDays
	if retentionDays <= 0 {
		retentionDays = 30
	}
	pollInterval := cfg.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	cleanupEvery := cfg.CleanupEvery
	if cleanupEvery <= 0 {
		cleanupEvery = defaultCleanupInterval
	}

	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
	}

	c := &Checker{
		monitors:      monitors,
		checks:        checks,
		logger:        logger,
		timeout:       timeout,
		poolSize:      poolSize,
		retentionDays: retentionDays,
		pollInterval:  pollInterval,
		cleanupEvery:  cleanupEvery,
		resolver:      net.DefaultResolver,
		rawDial:       dialer.DialContext,
		now:           time.Now,
		lastScheduled: make(map[int64]time.Time),
		inFlight:      make(map[int64]bool),
	}
	for _, opt := range opts {
		opt(c)
	}

	// Enforce IP checks in both DialContext (pins resolved IP against DNS rebinding)
	// and Control (belt-and-suspenders check right before the OS connect syscall).
	if !c.allowPrivateIPs {
		dialer.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("%w: invalid IP %q", ErrBlockedAddress, host)
			}
			if isBlockedAddr(addr) {
				return fmt.Errorf("%w: %s", ErrBlockedAddress, addr.String())
			}
			return nil
		}
	}

	transport := &http.Transport{
		DialContext:           c.ssrfDialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          poolSize * 2,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       60 * time.Second,
	}

	c.client = &http.Client{
		Transport:     transport,
		Timeout:       timeout,
		CheckRedirect: c.checkRedirect,
	}
	return c
}

// Run starts the scheduler, bounded worker pool, and retention cleanup loop.
// It blocks until ctx is cancelled and all in-flight checks and cleanup finish.
func (c *Checker) Run(ctx context.Context) {
	c.logger.Info("checker worker started",
		"pool_size", c.poolSize,
		"timeout", c.timeout.String(),
		"poll_interval", c.pollInterval.String(),
		"retention_days", c.retentionDays,
		"cleanup_interval", c.cleanupEvery.String(),
	)

	jobs := make(chan models.Monitor, c.poolSize*2)

	var wg sync.WaitGroup
	for i := 0; i < c.poolSize; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for monitor := range jobs {
				c.executeCheck(ctx, monitor)
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		c.runCleanupLoop(ctx)
	}()

	c.runScheduler(ctx, jobs)

	// Closing jobs lets workers finish their current in-flight check and exit cleanly.
	close(jobs)
	wg.Wait()
	c.logger.Info("checker worker stopped")
}

func (c *Checker) runScheduler(ctx context.Context, jobs chan<- models.Monitor) {
	c.scheduleDue(ctx, jobs)

	ticker := time.NewTicker(c.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.scheduleDue(ctx, jobs)
		}
	}
}

func (c *Checker) scheduleDue(ctx context.Context, jobs chan<- models.Monitor) {
	defer c.recoverPanic("scheduler")

	monitors, err := c.monitors.ListActive(ctx)
	if err != nil {
		if ctx.Err() == nil {
			c.logger.Error("failed to list active monitors", "error", err)
		}
		return
	}

	now := c.now()
	activeIDs := make(map[int64]struct{}, len(monitors))
	for _, m := range monitors {
		activeIDs[m.ID] = struct{}{}
	}

	c.mu.Lock()
	// Drop state for deleted or deactivated monitors so the map stays bounded.
	for id := range c.lastScheduled {
		if _, ok := activeIDs[id]; !ok {
			delete(c.lastScheduled, id)
		}
	}
	c.mu.Unlock()

	for _, m := range monitors {
		if ctx.Err() != nil {
			return
		}
		if !c.tryClaim(m, now) {
			continue
		}

		select {
		case jobs <- m:
		case <-ctx.Done():
			c.releaseClaim(m.ID)
			return
		default:
			// Queue is full: revert claim so the monitor is retried on the next tick.
			c.revertClaim(m.ID)
			c.logger.Warn("check queue full, deferring monitor", "monitor_id", m.ID)
		}
	}
}

func (c *Checker) tryClaim(m models.Monitor, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.inFlight[m.ID] {
		return false
	}
	last, seen := c.lastScheduled[m.ID]
	if seen && now.Sub(last) < time.Duration(m.IntervalSeconds)*time.Second {
		return false
	}
	c.inFlight[m.ID] = true
	c.lastScheduled[m.ID] = now
	return true
}

func (c *Checker) releaseClaim(monitorID int64) {
	c.mu.Lock()
	delete(c.inFlight, monitorID)
	c.mu.Unlock()
}

func (c *Checker) revertClaim(monitorID int64) {
	c.mu.Lock()
	delete(c.inFlight, monitorID)
	delete(c.lastScheduled, monitorID)
	c.mu.Unlock()
}

func (c *Checker) executeCheck(parentCtx context.Context, m models.Monitor) {
	defer c.releaseClaim(m.ID)
	defer c.recoverPanic("check_worker")

	// Detach from parent cancellation so in-flight checks finish cleanly during shutdown.
	checkCtx, cancel := context.WithTimeout(context.WithoutCancel(parentCtx), c.timeout)
	defer cancel()

	result := c.CheckURL(checkCtx, m.URL)
	result.MonitorID = m.ID

	saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(parentCtx), defaultSaveTimeout)
	defer saveCancel()

	if _, err := c.checks.Create(saveCtx, result); err != nil {
		c.logger.Error("failed to save check result",
			"monitor_id", m.ID,
			"url", m.URL,
			"error", err,
		)
		return
	}

	c.logger.Debug("check completed",
		"monitor_id", m.ID,
		"url", m.URL,
		"is_up", result.IsUp,
		"status_code", result.StatusCode,
		"response_time_ms", result.ResponseTimeMs,
	)
}

// CheckURL performs a single HTTP GET probe against rawURL and returns the check outcome.
// It never returns an error for network/HTTP/SSRF failures; those are captured in Check.Error.
func (c *Checker) CheckURL(ctx context.Context, rawURL string) models.Check {
	checkedAt := c.now().UTC()
	start := time.Now()

	parsed, err := url.Parse(rawURL)
	if err != nil {
		return failedCheck(checkedAt, start, fmt.Sprintf("invalid url: %v", err))
	}
	if !isAllowedScheme(parsed.Scheme) {
		return failedCheck(checkedAt, start, fmt.Sprintf("unsupported url scheme %q", parsed.Scheme))
	}
	if parsed.Hostname() == "" {
		return failedCheck(checkedAt, start, "url must include a host")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return failedCheck(checkedAt, start, fmt.Sprintf("build request: %v", err))
	}

	resp, err := c.client.Do(req)
	elapsedMs := time.Since(start).Milliseconds()
	if err != nil {
		errMsg := err.Error()
		return models.Check{
			CheckedAt:      checkedAt,
			IsUp:           false,
			ResponseTimeMs: elapsedMs,
			Error:          &errMsg,
		}
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()

	statusCode := resp.StatusCode
	isUp := statusCode >= 200 && statusCode < 400
	result := models.Check{
		CheckedAt:      checkedAt,
		IsUp:           isUp,
		StatusCode:     &statusCode,
		ResponseTimeMs: elapsedMs,
	}
	if !isUp {
		errMsg := fmt.Sprintf("unexpected status code %d", statusCode)
		result.Error = &errMsg
	}
	return result
}

func (c *Checker) runCleanupLoop(ctx context.Context) {
	c.runCleanupOnce(ctx)

	ticker := time.NewTicker(c.cleanupEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.runCleanupOnce(ctx)
		}
	}
}

func (c *Checker) runCleanupOnce(ctx context.Context) {
	defer c.recoverPanic("retention_cleanup")

	cutoff := c.now().UTC().AddDate(0, 0, -c.retentionDays)
	deleted, err := c.checks.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		if ctx.Err() == nil {
			c.logger.Error("retention cleanup failed", "error", err)
		}
		return
	}
	c.logger.Info("retention cleanup completed",
		"deleted_checks", deleted,
		"retention_days", c.retentionDays,
		"cutoff", cutoff.Format(time.RFC3339),
	)
}

func (c *Checker) ssrfDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if c.allowPrivateIPs {
		return c.rawDial(ctx, network, address)
	}

	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("split host and port: %w", err)
	}

	addrs, err := c.resolveAndValidate(ctx, host)
	if err != nil {
		return nil, err
	}

	// Dial the already-validated IP directly so a second DNS lookup cannot rebind it.
	var lastErr error
	for _, addr := range addrs {
		conn, dialErr := c.rawDial(ctx, network, net.JoinHostPort(addr.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

func (c *Checker) resolveAndValidate(ctx context.Context, host string) ([]netip.Addr, error) {
	if literal, err := netip.ParseAddr(host); err == nil {
		if isBlockedAddr(literal) {
			return nil, fmt.Errorf("%w: %s", ErrBlockedAddress, literal.String())
		}
		return []netip.Addr{literal}, nil
	}

	resolved, err := c.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve host %q: %w", host, err)
	}
	if len(resolved) == 0 {
		return nil, fmt.Errorf("resolve host %q: no IP addresses returned", host)
	}

	addrs := make([]netip.Addr, 0, len(resolved))
	for _, ipAddr := range resolved {
		addr, ok := netip.AddrFromSlice(ipAddr.IP)
		if !ok {
			return nil, fmt.Errorf("%w: invalid IP for host %q", ErrBlockedAddress, host)
		}
		addr = addr.Unmap()
		if isBlockedAddr(addr) {
			return nil, fmt.Errorf("%w: %s resolves to %s", ErrBlockedAddress, host, addr.String())
		}
		addrs = append(addrs, addr)
	}
	return addrs, nil
}

func (c *Checker) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	if !isAllowedScheme(req.URL.Scheme) {
		return fmt.Errorf("redirect to unsupported scheme %q", req.URL.Scheme)
	}
	if c.allowPrivateIPs {
		return nil
	}
	// Pre-check redirect targets so blocked IP redirects fail even before dialing.
	// DNS-backed redirect targets are also validated at dial time by ssrfDialContext.
	host := req.URL.Hostname()
	if _, err := c.resolveAndValidate(req.Context(), host); err != nil {
		return err
	}
	return nil
}

// isBlockedAddr reports whether addr targets a loopback, private, link-local,
// unspecified, or multicast address (including IPv4-mapped IPv6 forms).
func isBlockedAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsUnspecified() ||
		addr.IsMulticast()
}

func isAllowedScheme(scheme string) bool {
	s := strings.ToLower(scheme)
	return s == "http" || s == "https"
}

func failedCheck(checkedAt, start time.Time, msg string) models.Check {
	return models.Check{
		CheckedAt:      checkedAt,
		IsUp:           false,
		ResponseTimeMs: time.Since(start).Milliseconds(),
		Error:          &msg,
	}
}

func (c *Checker) recoverPanic(component string) {
	if r := recover(); r != nil {
		c.logger.Error("recovered from panic in worker",
			"component", component,
			"panic", r,
		)
	}
}
