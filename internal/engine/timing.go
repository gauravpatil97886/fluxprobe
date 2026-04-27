package engine

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptrace"
	"time"
)

// TimingResult holds detailed phase timings for a single request.
type TimingResult struct {
	DNSStart        time.Time
	DNSDone         time.Time
	ConnectStart    time.Time
	ConnectDone     time.Time
	TLSStart        time.Time
	TLSDone         time.Time
	GotConn         time.Time
	WroteRequest    time.Time
	GotFirstByte    time.Time
	Done            time.Time
	StatusCode      int
	BytesIn         int64
	BytesOut        int64
	Err             error
	Reused          bool
	IntendedStart   time.Time // for coordinated-omission correction
	ActualStart     time.Time
}

// Phases returns derived durations.
func (t TimingResult) Phases() (dns, tcp, tlsd, ttfb, transfer, total time.Duration) {
	if !t.DNSDone.IsZero() && !t.DNSStart.IsZero() {
		dns = t.DNSDone.Sub(t.DNSStart)
	}
	if !t.ConnectDone.IsZero() && !t.ConnectStart.IsZero() {
		tcp = t.ConnectDone.Sub(t.ConnectStart)
	}
	if !t.TLSDone.IsZero() && !t.TLSStart.IsZero() {
		tlsd = t.TLSDone.Sub(t.TLSStart)
	}
	if !t.GotFirstByte.IsZero() && !t.WroteRequest.IsZero() {
		ttfb = t.GotFirstByte.Sub(t.WroteRequest)
	} else if !t.GotFirstByte.IsZero() && !t.GotConn.IsZero() {
		ttfb = t.GotFirstByte.Sub(t.GotConn)
	}
	if !t.Done.IsZero() && !t.GotFirstByte.IsZero() {
		transfer = t.Done.Sub(t.GotFirstByte)
	}
	if !t.Done.IsZero() && !t.ActualStart.IsZero() {
		total = t.Done.Sub(t.ActualStart)
	}
	return
}

// Latency returns total wall-clock latency from intended start (coordinated
// omission corrected) to done. If the worker fell behind, this captures the
// queuing delay.
func (t TimingResult) Latency() time.Duration {
	if t.Done.IsZero() {
		return 0
	}
	start := t.IntendedStart
	if start.IsZero() {
		start = t.ActualStart
	}
	return t.Done.Sub(start)
}

// NewTracedRequest wraps an *http.Request with an httptrace.ClientTrace that
// fills in tr's timing fields.
func NewTracedRequest(ctx context.Context, req *http.Request, tr *TimingResult) *http.Request {
	trace := &httptrace.ClientTrace{
		DNSStart:             func(_ httptrace.DNSStartInfo) { tr.DNSStart = time.Now() },
		DNSDone:              func(_ httptrace.DNSDoneInfo) { tr.DNSDone = time.Now() },
		ConnectStart:         func(_, _ string) { tr.ConnectStart = time.Now() },
		ConnectDone:          func(_, _ string, _ error) { tr.ConnectDone = time.Now() },
		TLSHandshakeStart:    func() { tr.TLSStart = time.Now() },
		TLSHandshakeDone:     func(_ tls.ConnectionState, _ error) { tr.TLSDone = time.Now() },
		GotConn:              func(info httptrace.GotConnInfo) { tr.GotConn = time.Now(); tr.Reused = info.Reused },
		WroteRequest:         func(_ httptrace.WroteRequestInfo) { tr.WroteRequest = time.Now() },
		GotFirstResponseByte: func() { tr.GotFirstByte = time.Now() },
	}
	return req.WithContext(httptrace.WithClientTrace(ctx, trace))
}
