package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gauravpatil97886/fluxprobe/internal/engine"
	"github.com/gauravpatil97886/fluxprobe/internal/logging"
	"github.com/google/uuid"
	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"
)

// RunSummary is the lightweight projection used in list/history views.
type RunSummary struct {
	ID         string
	Name       string
	URL        string
	Method     string
	Mode       string
	StartedAt  time.Time
	DurationS  float64
	Total      int64
	RPS        float64
	P99Ms      float64
	ErrorRate  float64
	SLOPassed  bool
}

// SavedRun is the full hydrated record retrieved from storage.
type SavedRun struct {
	Summary RunSummary
	Result  *engine.Result
}

// SaveRun stores a completed run and returns its assigned id.
func (s *DB) SaveRun(ctx context.Context, name string, r *engine.Result) (string, error) {
	if r == nil {
		return "", errors.New("save run: nil result")
	}
	id := uuid.New().String()

	dur := r.EndedAt.Sub(r.StartedAt).Seconds()
	rps := 0.0
	if dur > 0 {
		rps = float64(r.Total) / dur
	}
	errRate := 0.0
	if r.Total > 0 {
		errRate = float64(r.Failed) / float64(r.Total) * 100
	}
	p50 := float64(r.Histogram.ValueAtQuantile(50)) / 1000.0
	p95 := float64(r.Histogram.ValueAtQuantile(95)) / 1000.0
	p99 := float64(r.Histogram.ValueAtQuantile(99)) / 1000.0

	sloPassed := true
	if r.Config.SLO.MaxP99Ms > 0 && p99 > r.Config.SLO.MaxP99Ms {
		sloPassed = false
	}
	if r.Config.SLO.MaxErrorRate > 0 && errRate > r.Config.SLO.MaxErrorRate {
		sloPassed = false
	}
	if r.Config.SLO.MinThroughput > 0 && rps < r.Config.SLO.MinThroughput {
		sloPassed = false
	}

	enc, err := encodeResult(r)
	if err != nil {
		return "", fmt.Errorf("encode result: %w", err)
	}

	const q = `INSERT INTO runs(
		id, name, url, method, mode, started_at, ended_at, duration_sec,
		concurrency, total, ok, failed, error_rate, rps, p50_ms, p95_ms,
		p99_ms, slo_passed, result_json
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`

	_, err = s.db.ExecContext(ctx, q,
		id, name, r.Config.Request.URL, r.Config.Request.Method, string(r.Config.Mode),
		r.StartedAt.Unix(), r.EndedAt.Unix(), dur,
		r.Config.Concurrency, r.Total, r.Ok, r.Failed, errRate, rps, p50, p95, p99,
		boolToInt(sloPassed), enc,
	)
	if err != nil {
		return "", fmt.Errorf("insert run: %w", err)
	}
	logging.L().Info("run saved", "id", id, "name", name, "total", r.Total, "p99_ms", p99, "slo_passed", sloPassed)
	return id, nil
}

// ListRuns returns the most-recent runs (lightweight summaries).
func (s *DB) ListRuns(ctx context.Context, limit int) ([]RunSummary, error) {
	if limit <= 0 {
		limit = 100
	}
	const q = `SELECT id, name, url, method, mode, started_at, duration_sec,
		total, rps, p99_ms, error_rate, slo_passed
		FROM runs ORDER BY started_at DESC LIMIT ?`
	rows, err := s.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("query runs: %w", err)
	}
	defer rows.Close()

	var out []RunSummary
	for rows.Next() {
		var r RunSummary
		var startedUnix int64
		var sloI int
		if err := rows.Scan(&r.ID, &r.Name, &r.URL, &r.Method, &r.Mode,
			&startedUnix, &r.DurationS, &r.Total, &r.RPS, &r.P99Ms,
			&r.ErrorRate, &sloI); err != nil {
			return nil, fmt.Errorf("scan run row: %w", err)
		}
		r.StartedAt = time.Unix(startedUnix, 0)
		r.SLOPassed = sloI == 1
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate run rows: %w", err)
	}
	return out, nil
}

// GetRun loads a complete run by id.
func (s *DB) GetRun(ctx context.Context, id string) (*SavedRun, error) {
	const q = `SELECT id, name, url, method, mode, started_at, duration_sec,
		total, rps, p99_ms, error_rate, slo_passed, result_json
		FROM runs WHERE id = ?`
	row := s.db.QueryRowContext(ctx, q, id)
	var rs RunSummary
	var startedUnix int64
	var sloI int
	var enc string
	if err := row.Scan(&rs.ID, &rs.Name, &rs.URL, &rs.Method, &rs.Mode,
		&startedUnix, &rs.DurationS, &rs.Total, &rs.RPS, &rs.P99Ms,
		&rs.ErrorRate, &sloI, &enc); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("run %q: %w", id, err)
		}
		return nil, fmt.Errorf("scan run %q: %w", id, err)
	}
	rs.StartedAt = time.Unix(startedUnix, 0)
	rs.SLOPassed = sloI == 1

	res, err := decodeResult(enc)
	if err != nil {
		return nil, fmt.Errorf("decode run %q: %w", id, err)
	}
	return &SavedRun{Summary: rs, Result: res}, nil
}

// DeleteRun removes a run by id.
func (s *DB) DeleteRun(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM runs WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete run %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("run %q: %w", id, sql.ErrNoRows)
	}
	logging.L().Info("run deleted", "id", id)
	return nil
}

// SaveProfile upserts a named config.
func (s *DB) SaveProfile(ctx context.Context, name string, cfg engine.Config) error {
	if name == "" {
		return errors.New("save profile: empty name")
	}
	enc, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal profile %q: %w", name, err)
	}
	const q = `INSERT INTO profiles(name, config_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET config_json=excluded.config_json, updated_at=excluded.updated_at`
	if _, err := s.db.ExecContext(ctx, q, name, string(enc), time.Now().Unix()); err != nil {
		return fmt.Errorf("upsert profile %q: %w", name, err)
	}
	logging.L().Info("profile saved", "name", name)
	return nil
}

// LoadProfile loads a named config.
func (s *DB) LoadProfile(ctx context.Context, name string) (*engine.Config, error) {
	row := s.db.QueryRowContext(ctx, `SELECT config_json FROM profiles WHERE name = ?`, name)
	var enc string
	if err := row.Scan(&enc); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("profile %q: %w", name, err)
		}
		return nil, fmt.Errorf("scan profile %q: %w", name, err)
	}
	var cfg engine.Config
	if err := json.Unmarshal([]byte(enc), &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal profile %q: %w", name, err)
	}
	return &cfg, nil
}

// ListProfiles returns all profile names sorted by most recently updated.
func (s *DB) ListProfiles(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM profiles ORDER BY updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("query profiles: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("scan profile: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate profiles: %w", err)
	}
	return out, nil
}

// DeleteProfile removes a profile by name.
func (s *DB) DeleteProfile(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM profiles WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("delete profile %q: %w", name, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("profile %q: %w", name, sql.ErrNoRows)
	}
	logging.L().Info("profile deleted", "name", name)
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// --- result encoding ---

// resultDTO is the JSON-serializable form. Histograms are stored as their
// snapshot (hdrhistogram exposes Export/Import via json).
type resultDTO struct {
	Config            engine.Config
	StartedAt         time.Time
	EndedAt           time.Time
	Total             int64
	Ok                int64
	Failed            int64
	BytesIn           int64
	HistSnapshot      *hdrhistogram.Snapshot
	TimingSnapshots   map[string]*hdrhistogram.Snapshot
	Errors            map[string]int
	StatusCounts      map[int]int
	RPSSeries         []float64
	P99Series         []float64
	ErrorSeries       []float64
	ConcurrencySeries []int
	Anomalies         []engine.Anomaly
	PeakRPS           float64
	PeakConc          int
}

func encodeResult(r *engine.Result) (string, error) {
	dto := resultDTO{
		Config:            r.Config,
		StartedAt:         r.StartedAt,
		EndedAt:           r.EndedAt,
		Total:             r.Total,
		Ok:                r.Ok,
		Failed:            r.Failed,
		BytesIn:           r.BytesIn,
		HistSnapshot:      r.Histogram.Export(),
		TimingSnapshots:   map[string]*hdrhistogram.Snapshot{},
		Errors:            r.Errors,
		StatusCounts:      r.StatusCounts,
		RPSSeries:         r.RPSSeries,
		P99Series:         r.P99Series,
		ErrorSeries:       r.ErrorSeries,
		ConcurrencySeries: r.ConcurrencySeries,
		Anomalies:         r.Anomalies,
		PeakRPS:           r.PeakRPS,
		PeakConc:          r.PeakConc,
	}
	for k, h := range r.TimingHist {
		dto.TimingSnapshots[k] = h.Export()
	}
	b, err := json.Marshal(dto)
	if err != nil {
		return "", fmt.Errorf("marshal result: %w", err)
	}
	return string(b), nil
}

func decodeResult(enc string) (*engine.Result, error) {
	var dto resultDTO
	if err := json.Unmarshal([]byte(enc), &dto); err != nil {
		return nil, fmt.Errorf("unmarshal result: %w", err)
	}
	r := &engine.Result{
		Config:            dto.Config,
		StartedAt:         dto.StartedAt,
		EndedAt:           dto.EndedAt,
		Total:             dto.Total,
		Ok:                dto.Ok,
		Failed:            dto.Failed,
		BytesIn:           dto.BytesIn,
		Errors:            dto.Errors,
		StatusCounts:      dto.StatusCounts,
		RPSSeries:         dto.RPSSeries,
		P99Series:         dto.P99Series,
		ErrorSeries:       dto.ErrorSeries,
		ConcurrencySeries: dto.ConcurrencySeries,
		Anomalies:         dto.Anomalies,
		PeakRPS:           dto.PeakRPS,
		PeakConc:          dto.PeakConc,
		TimingHist:        map[string]*hdrhistogram.Histogram{},
	}
	if dto.HistSnapshot != nil {
		r.Histogram = hdrhistogram.Import(dto.HistSnapshot)
	} else {
		r.Histogram = hdrhistogram.New(1, 60_000_000, 3)
	}
	for k, snap := range dto.TimingSnapshots {
		if snap != nil {
			r.TimingHist[k] = hdrhistogram.Import(snap)
		}
	}
	return r, nil
}
