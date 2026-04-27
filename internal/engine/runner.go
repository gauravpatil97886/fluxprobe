package engine

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
)

// Mode selects the load profile.
type Mode string

const (
	ModeConstant Mode = "constant"
	ModeSweep    Mode = "sweep"
	ModeSpike    Mode = "spike"
	ModeSoak     Mode = "soak"
)

// ConnMode controls connection reuse.
type ConnMode string

const (
	ConnKeepAlive ConnMode = "keepalive"
	ConnFresh     ConnMode = "fresh"
	ConnHTTP2     ConnMode = "http2"
)

// SLO is the user-defined success criteria.
type SLO struct {
	MaxP99Ms      float64
	MaxErrorRate  float64 // percent
	MinThroughput float64 // requests per second
}

// Variance lets tests rotate auth tokens and randomize body fields.
type Variance struct {
	Enabled       bool
	AuthTokens    []string
	JSONFields    []string // top-level fields to randomize as integers
	UserIDMin     int
	UserIDMax     int
	UserIDHeader  string // optional header to inject user id into
	UserIDInBody  bool   // replace ${user_id} in body
}

// Config is the full test configuration.
type Config struct {
	Name           string
	Request        *Request
	Concurrency    int
	Duration       time.Duration
	RampUp         time.Duration
	Timeout        time.Duration
	Mode           Mode
	ConnMode       ConnMode
	SLO            SLO
	Variance       Variance
	DisableKeepAlive bool
}

// LiveSnapshot is sent to the TUI roughly every second.
type LiveSnapshot struct {
	ElapsedSec     int
	TotalReqs      int64
	OkReqs         int64
	FailReqs       int64
	RPS            float64
	P50, P95, P99  float64
	Mean           float64
	ErrorRate      float64
	ActiveWorkers  int
	BytesIn        int64
	SLOPassing     bool
	SLOReason      string
	RecentErrors   []string
}

// AnomalyEvent is forwarded to the TUI when something interesting happens.
type AnomalyEvent struct{ Anomaly Anomaly }

// Result is the final report data.
type Result struct {
	Config        Config
	StartedAt     time.Time
	EndedAt       time.Time
	Total         int64
	Ok            int64
	Failed        int64
	BytesIn       int64
	Histogram     *hdrhistogram.Histogram
	TimingHist    map[string]*hdrhistogram.Histogram // dns/tcp/tls/ttfb/transfer
	Errors        map[string]int                     // error label -> count
	StatusCounts  map[int]int
	RPSSeries     []float64
	P99Series     []float64
	ErrorSeries   []float64
	ConcurrencySeries []int
	Anomalies     []Anomaly
	PeakRPS       float64
	PeakConc      int
}

// Engine drives the load test.
type Engine struct {
	cfg Config

	hist     *hdrhistogram.Histogram
	timeHist map[string]*hdrhistogram.Histogram

	mu           sync.Mutex
	total        atomic.Int64
	ok           atomic.Int64
	failed       atomic.Int64
	bytesIn      atomic.Int64
	statusCounts map[int]int
	errCounts    map[string]int
	recentErrs   []string

	rpsSeries     []float64
	p99Series     []float64
	errorSeries   []float64
	concSeries    []int
	anomalies     []Anomaly

	tokenIdx atomic.Uint64

	startedAt time.Time
	endedAt   time.Time

	// dynamic concurrency control for ramp-up and sweep
	targetWorkers atomic.Int32
	activeWorkers atomic.Int32

	// channels
	live     chan LiveSnapshot
	anomCh   chan AnomalyEvent
	doneCh   chan struct{}
	stopOnce sync.Once
	stopFlag atomic.Bool

	transport *http.Transport
}

// NewEngine prepares an engine for the given config.
func NewEngine(cfg Config) *Engine {
	if cfg.Concurrency < 1 {
		cfg.Concurrency = 1
	}
	if cfg.Duration <= 0 {
		cfg.Duration = 30 * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.Mode == "" {
		cfg.Mode = ModeConstant
	}
	if cfg.ConnMode == "" {
		cfg.ConnMode = ConnKeepAlive
	}
	hist := hdrhistogram.New(1, 60_000_000, 3)
	timeHist := map[string]*hdrhistogram.Histogram{
		"dns":      hdrhistogram.New(1, 60_000_000, 3),
		"tcp":      hdrhistogram.New(1, 60_000_000, 3),
		"tls":      hdrhistogram.New(1, 60_000_000, 3),
		"ttfb":     hdrhistogram.New(1, 60_000_000, 3),
		"transfer": hdrhistogram.New(1, 60_000_000, 3),
	}
	return &Engine{
		cfg:          cfg,
		hist:         hist,
		timeHist:     timeHist,
		statusCounts: map[int]int{},
		errCounts:    map[string]int{},
		live:         make(chan LiveSnapshot, 8),
		anomCh:       make(chan AnomalyEvent, 32),
		doneCh:       make(chan struct{}),
	}
}

// Live returns the live snapshot channel.
func (e *Engine) Live() <-chan LiveSnapshot { return e.live }

// Anomalies returns the anomaly event channel.
func (e *Engine) Anomalies() <-chan AnomalyEvent { return e.anomCh }

// Done is closed when the engine has finished.
func (e *Engine) Done() <-chan struct{} { return e.doneCh }

// Stop signals an early stop.
func (e *Engine) Stop() {
	e.stopFlag.Store(true)
}

func (e *Engine) buildTransport() *http.Transport {
	tlsCfg := &tls.Config{}
	if e.cfg.Request.Insecure {
		tlsCfg.InsecureSkipVerify = true
	}
	tr := &http.Transport{
		TLSClientConfig:       tlsCfg,
		MaxIdleConns:          e.cfg.Concurrency * 2,
		MaxIdleConnsPerHost:   e.cfg.Concurrency * 2,
		IdleConnTimeout:       30 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     e.cfg.ConnMode == ConnHTTP2,
		DisableKeepAlives:     e.cfg.ConnMode == ConnFresh,
	}
	return tr
}

// Run executes the test. It blocks until completion.
func (e *Engine) Run(ctx context.Context) (*Result, error) {
	if e.cfg.Request == nil {
		return nil, errors.New("engine: request is nil")
	}
	if e.cfg.Request.URL == "" {
		return nil, errors.New("engine: request URL is empty")
	}
	log := logging.With(
		"component", "engine",
		"mode", string(e.cfg.Mode),
		"concurrency", e.cfg.Concurrency,
		"duration_s", int(e.cfg.Duration.Seconds()),
		"url", e.cfg.Request.URL,
	)
	log.Info("starting load test")
	e.transport = e.buildTransport()
	e.startedAt = time.Now()

	ctx, cancel := context.WithTimeout(ctx, e.cfg.Duration+5*time.Second)
	defer cancel()

	switch e.cfg.Mode {
	case ModeSweep:
		e.targetWorkers.Store(1)
	case ModeConstant, ModeSpike, ModeSoak:
		if e.cfg.RampUp > 0 {
			e.targetWorkers.Store(1)
		} else {
			e.targetWorkers.Store(int32(e.cfg.Concurrency))
		}
	}

	// Spawn up to a hard cap of workers; each waits for a token.
	cap := e.cfg.Concurrency * 5
	if cap < 200 {
		cap = 200
	}

	// jobsCh: when a worker reads, it sends one request.
	jobsCh := make(chan struct{}, cap)
	var wg sync.WaitGroup
	for i := 0; i < cap; i++ {
		wg.Add(1)
		go e.worker(ctx, jobsCh, &wg)
	}

	// Coordinator goroutine: ticks every interval to emit snapshots and to
	// adjust target workers based on mode.
	detector := NewDetector(e.startedAt)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()

	endAt := e.startedAt.Add(e.cfg.Duration)

	// Pacer goroutine: dispatches jobs at the rate of activeWorkers per
	// "round", driving constant-concurrency load.
	go e.pacer(ctx, jobsCh, endAt)

	var lastTotal int64
	for {
		select {
		case <-ctx.Done():
			goto done
		case <-tick.C:
			now := time.Now()
			elapsed := now.Sub(e.startedAt)

			// Adjust target workers per mode.
			e.adjustWorkers(elapsed)

			// Stop conditions.
			if now.After(endAt) || e.stopFlag.Load() {
				goto done
			}

			// Snapshot.
			snap := e.snapshot(elapsed, lastTotal)
			lastTotal = snap.TotalReqs
			if a := detector.Sample(now, snap.P99, snap.ErrorRate); a != nil {
				e.mu.Lock()
				e.anomalies = append(e.anomalies, *a)
				e.mu.Unlock()
				select {
				case e.anomCh <- AnomalyEvent{Anomaly: *a}:
				default:
				}
			}

			// Series.
			e.mu.Lock()
			e.rpsSeries = append(e.rpsSeries, snap.RPS)
			e.p99Series = append(e.p99Series, snap.P99)
			e.errorSeries = append(e.errorSeries, snap.ErrorRate)
			e.concSeries = append(e.concSeries, snap.ActiveWorkers)
			e.mu.Unlock()

			// Sweep stop condition.
			if e.cfg.Mode == ModeSweep {
				if (e.cfg.SLO.MaxP99Ms > 0 && snap.P99 > e.cfg.SLO.MaxP99Ms) ||
					snap.ErrorRate > 5.0 {
					e.stopFlag.Store(true)
				}
			}

			select {
			case e.live <- snap:
			default:
			}
		}
	}

done:
	e.endedAt = time.Now()
	e.stopFlag.Store(true)
	close(jobsCh) // workers exit when channel closes and ctx done
	cancel()
	wg.Wait()
	close(e.doneCh)
	res := e.buildResult()
	log.Info("load test finished",
		"total", res.Total,
		"ok", res.Ok,
		"failed", res.Failed,
		"anomalies", len(res.Anomalies),
		"elapsed_s", int(res.EndedAt.Sub(res.StartedAt).Seconds()),
	)
	return res, nil
}

// adjustWorkers updates targetWorkers per the configured mode.
func (e *Engine) adjustWorkers(elapsed time.Duration) {
	switch e.cfg.Mode {
	case ModeConstant:
		if e.cfg.RampUp > 0 && elapsed < e.cfg.RampUp {
			frac := float64(elapsed) / float64(e.cfg.RampUp)
			n := int32(1 + int(frac*float64(e.cfg.Concurrency-1)))
			if n < 1 {
				n = 1
			}
			e.targetWorkers.Store(n)
		} else {
			e.targetWorkers.Store(int32(e.cfg.Concurrency))
		}
	case ModeSweep:
		// Increase by 10 every 10s, bounded.
		step := int32(elapsed/(10*time.Second)) * 10
		t := int32(1) + step
		if int(t) > e.cfg.Concurrency*10 {
			t = int32(e.cfg.Concurrency * 10)
		}
		e.targetWorkers.Store(t)
	case ModeSpike:
		total := e.cfg.Duration
		base := int32(e.cfg.Concurrency)
		spike := base * 5
		// 30% base, 20% spike, 50% base
		if elapsed < total*30/100 {
			e.targetWorkers.Store(base)
		} else if elapsed < total*50/100 {
			e.targetWorkers.Store(spike)
		} else {
			e.targetWorkers.Store(base)
		}
	case ModeSoak:
		e.targetWorkers.Store(int32(e.cfg.Concurrency))
	}
}

// pacer continuously enqueues one job per active worker per dispatch round.
func (e *Engine) pacer(ctx context.Context, jobs chan<- struct{}, endAt time.Time) {
	for {
		if ctx.Err() != nil || time.Now().After(endAt) || e.stopFlag.Load() {
			return
		}
		target := int(e.targetWorkers.Load())
		if target < 1 {
			target = 1
		}
		// Inflight = number of jobs currently in queue + active.
		inflight := int(e.activeWorkers.Load()) + len(jobs)
		need := target - inflight
		for i := 0; i < need; i++ {
			select {
			case jobs <- struct{}{}:
			case <-ctx.Done():
				return
			default:
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *Engine) snapshot(elapsed time.Duration, lastTotal int64) LiveSnapshot {
	e.mu.Lock()
	hist := e.hist
	bytes := e.bytesIn.Load()
	total := e.total.Load()
	ok := e.ok.Load()
	failed := e.failed.Load()
	recent := append([]string{}, e.recentErrs...)
	e.mu.Unlock()

	p50 := float64(hist.ValueAtQuantile(50)) / 1000.0
	p95 := float64(hist.ValueAtQuantile(95)) / 1000.0
	p99 := float64(hist.ValueAtQuantile(99)) / 1000.0
	mean := hist.Mean() / 1000.0

	rps := float64(total - lastTotal)
	errRate := 0.0
	if total > 0 {
		errRate = float64(failed) / float64(total) * 100
	}
	pass, reason := evaluateSLO(e.cfg.SLO, p99, errRate, rps)

	return LiveSnapshot{
		ElapsedSec:    int(elapsed.Seconds()),
		TotalReqs:     total,
		OkReqs:        ok,
		FailReqs:      failed,
		RPS:           rps,
		P50:           p50,
		P95:           p95,
		P99:           p99,
		Mean:          mean,
		ErrorRate:     errRate,
		ActiveWorkers: int(e.activeWorkers.Load()),
		BytesIn:       bytes,
		SLOPassing:    pass,
		SLOReason:     reason,
		RecentErrors:  recent,
	}
}

func evaluateSLO(slo SLO, p99, errRate, rps float64) (bool, string) {
	if slo.MaxP99Ms > 0 && p99 > slo.MaxP99Ms {
		return false, fmt.Sprintf("p99 %.0fms > %.0fms", p99, slo.MaxP99Ms)
	}
	if slo.MaxErrorRate > 0 && errRate > slo.MaxErrorRate {
		return false, fmt.Sprintf("errors %.2f%% > %.2f%%", errRate, slo.MaxErrorRate)
	}
	if slo.MinThroughput > 0 && rps < slo.MinThroughput {
		return false, fmt.Sprintf("RPS %.0f < %.0f", rps, slo.MinThroughput)
	}
	return true, "all SLOs holding"
}

func (e *Engine) buildResult() *Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := &Result{
		Config:            e.cfg,
		StartedAt:         e.startedAt,
		EndedAt:           e.endedAt,
		Total:             e.total.Load(),
		Ok:                e.ok.Load(),
		Failed:            e.failed.Load(),
		BytesIn:           e.bytesIn.Load(),
		Histogram:         e.hist,
		TimingHist:        e.timeHist,
		Errors:            cloneStrInt(e.errCounts),
		StatusCounts:      cloneIntInt(e.statusCounts),
		RPSSeries:         append([]float64{}, e.rpsSeries...),
		P99Series:         append([]float64{}, e.p99Series...),
		ErrorSeries:       append([]float64{}, e.errorSeries...),
		ConcurrencySeries: append([]int{}, e.concSeries...),
		Anomalies:         append([]Anomaly{}, e.anomalies...),
	}
	for _, v := range r.RPSSeries {
		if v > r.PeakRPS {
			r.PeakRPS = v
		}
	}
	for _, v := range r.ConcurrencySeries {
		if v > r.PeakConc {
			r.PeakConc = v
		}
	}
	return r
}

func cloneStrInt(m map[string]int) map[string]int {
	o := map[string]int{}
	for k, v := range m {
		o[k] = v
	}
	return o
}
func cloneIntInt(m map[int]int) map[int]int {
	o := map[int]int{}
	for k, v := range m {
		o[k] = v
	}
	return o
}

// worker reads jobs and performs requests until ctx cancels or the channel is
// closed. Each worker honors the active/target gates so excess workers stay
// idle.
func (e *Engine) worker(ctx context.Context, jobs <-chan struct{}, wg *sync.WaitGroup) {
	defer wg.Done()
	client := &http.Client{
		Transport: e.transport,
		Timeout:   e.cfg.Timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-jobs:
			if !ok {
				return
			}
			e.activeWorkers.Add(1)
			intended := time.Now()
			e.doOne(ctx, client, intended)
			e.activeWorkers.Add(-1)
		}
	}
}

func (e *Engine) doOne(ctx context.Context, client *http.Client, intended time.Time) {
	tr := &TimingResult{IntendedStart: intended, ActualStart: time.Now()}
	body, headers := e.buildBodyAndHeaders()
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	httpReq, err := http.NewRequest(e.cfg.Request.Method, e.cfg.Request.URL, bodyReader)
	if err != nil {
		e.recordError("build:" + err.Error())
		return
	}
	for k, v := range headers {
		httpReq.Header.Set(k, v)
	}
	reqCtx, cancel := context.WithTimeout(ctx, e.cfg.Timeout)
	defer cancel()
	httpReq = NewTracedRequest(reqCtx, httpReq, tr)

	resp, err := client.Do(httpReq)
	tr.Done = time.Now()
	if err != nil {
		tr.Err = err
		e.recordError(classifyErr(err))
		e.recordTiming(tr, true)
		return
	}
	defer resp.Body.Close()
	n, _ := io.Copy(io.Discard, resp.Body)
	tr.Done = time.Now()
	tr.StatusCode = resp.StatusCode
	tr.BytesIn = n
	e.bytesIn.Add(n)

	failed := resp.StatusCode >= 500
	e.recordStatus(resp.StatusCode, failed)
	e.recordTiming(tr, failed)
}

func (e *Engine) buildBodyAndHeaders() (string, map[string]string) {
	body := e.cfg.Request.Body
	headers := map[string]string{}
	for k, v := range e.cfg.Request.Headers {
		headers[k] = v
	}
	if e.cfg.Variance.Enabled {
		// Auth rotation
		if len(e.cfg.Variance.AuthTokens) > 0 {
			idx := e.tokenIdx.Add(1) - 1
			tok := e.cfg.Variance.AuthTokens[int(idx)%len(e.cfg.Variance.AuthTokens)]
			if !strings.HasPrefix(strings.ToLower(tok), "bearer ") &&
				!strings.HasPrefix(strings.ToLower(tok), "basic ") {
				tok = "Bearer " + tok
			}
			headers["Authorization"] = tok
		}
		// User ID
		if e.cfg.Variance.UserIDMax > e.cfg.Variance.UserIDMin {
			id := rand.Intn(e.cfg.Variance.UserIDMax-e.cfg.Variance.UserIDMin) + e.cfg.Variance.UserIDMin
			if e.cfg.Variance.UserIDHeader != "" {
				headers[e.cfg.Variance.UserIDHeader] = fmt.Sprintf("%d", id)
			}
			if e.cfg.Variance.UserIDInBody {
				body = strings.ReplaceAll(body, "${user_id}", fmt.Sprintf("%d", id))
			}
		}
		// JSON field randomization (string substitution of "FIELD":<int>)
		for _, f := range e.cfg.Variance.JSONFields {
			rep := fmt.Sprintf(`"%s":%d`, f, rand.Intn(1_000_000))
			body = replaceJSONField(body, f, rep)
		}
	}
	return body, headers
}

// replaceJSONField is a coarse string-level substitution of a top-level
// "field": <number_or_string> entry. It is intentionally tolerant rather
// than a full JSON parse to keep the test cheap; users opt-in.
func replaceJSONField(body, field, replacement string) string {
	key := `"` + field + `"`
	idx := strings.Index(body, key)
	if idx < 0 {
		return body
	}
	rest := body[idx+len(key):]
	colon := strings.Index(rest, ":")
	if colon < 0 {
		return body
	}
	end := colon + 1
	for end < len(rest) && (rest[end] == ' ' || rest[end] == '\t') {
		end++
	}
	if end >= len(rest) {
		return body
	}
	stop := end
	if rest[end] == '"' {
		stop = end + 1
		for stop < len(rest) && rest[stop] != '"' {
			stop++
		}
		if stop < len(rest) {
			stop++
		}
	} else {
		for stop < len(rest) && rest[stop] != ',' && rest[stop] != '}' && rest[stop] != ' ' {
			stop++
		}
	}
	return body[:idx] + replacement + rest[stop:]
}

func (e *Engine) recordError(label string) {
	e.total.Add(1)
	e.failed.Add(1)
	e.mu.Lock()
	e.errCounts[label]++
	e.recentErrs = append(e.recentErrs, label)
	if len(e.recentErrs) > 5 {
		e.recentErrs = e.recentErrs[len(e.recentErrs)-5:]
	}
	e.mu.Unlock()
}

func (e *Engine) recordStatus(code int, failed bool) {
	e.total.Add(1)
	if failed {
		e.failed.Add(1)
		e.mu.Lock()
		label := fmt.Sprintf("HTTP %d", code)
		e.errCounts[label]++
		e.recentErrs = append(e.recentErrs, label)
		if len(e.recentErrs) > 5 {
			e.recentErrs = e.recentErrs[len(e.recentErrs)-5:]
		}
		e.statusCounts[code]++
		e.mu.Unlock()
	} else {
		e.ok.Add(1)
		e.mu.Lock()
		e.statusCounts[code]++
		e.mu.Unlock()
	}
}

func (e *Engine) recordTiming(tr *TimingResult, failed bool) {
	lat := tr.Latency()
	if lat <= 0 {
		return
	}
	_ = e.hist.RecordValue(lat.Microseconds())
	dns, tcp, tlsd, ttfb, transfer, _ := tr.Phases()
	if dns > 0 {
		_ = e.timeHist["dns"].RecordValue(dns.Microseconds())
	}
	if tcp > 0 {
		_ = e.timeHist["tcp"].RecordValue(tcp.Microseconds())
	}
	if tlsd > 0 {
		_ = e.timeHist["tls"].RecordValue(tlsd.Microseconds())
	}
	if ttfb > 0 {
		_ = e.timeHist["ttfb"].RecordValue(ttfb.Microseconds())
	}
	if transfer > 0 {
		_ = e.timeHist["transfer"].RecordValue(transfer.Microseconds())
	}
}

func classifyErr(err error) string {
	if err == nil {
		return "ok"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	s := err.Error()
	switch {
	case strings.Contains(s, "connection refused"):
		return "connection refused"
	case strings.Contains(s, "no such host"):
		return "dns lookup failed"
	case strings.Contains(s, "tls"):
		return "tls error"
	case strings.Contains(s, "EOF"):
		return "connection closed"
	}
	return "transport error"
}
