// interceptor/metrics.go — in-memory request metrics (no external system needed).
//
// In production you'd export to Prometheus (via prometheus/client_golang) or
// OpenTelemetry metrics. Here we use a simple in-memory store so the concept
// is clear without requiring any infrastructure.
//
// Metrics tracked per method:
//   calls_total  — total completed calls
//   errors_total — calls that returned a non-OK status
//   latency_sum  — sum of durations (divide by calls for mean)
//   latency_max  — maximum single-call duration
//
// Call Metrics.Print() to dump a snapshot at any time.
package interceptor

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// MethodMetrics holds counters for one gRPC method.
type MethodMetrics struct {
	calls      atomic.Int64
	errors     atomic.Int64
	latencySum atomic.Int64 // microseconds
	latencyMax atomic.Int64 // microseconds
}

// Registry maps full method names → their metrics.
type Registry struct {
	mu      sync.RWMutex
	methods map[string]*MethodMetrics
}

// Metrics is the global registry — accessible from main.go for periodic printing.
var Metrics = &Registry{methods: make(map[string]*MethodMetrics)}

func (r *Registry) get(method string) *MethodMetrics {
	r.mu.RLock()
	m, ok := r.methods[method]
	r.mu.RUnlock()
	if ok {
		return m
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if m, ok = r.methods[method]; ok {
		return m
	}
	m = &MethodMetrics{}
	r.methods[method] = m
	return m
}

func (r *Registry) record(method string, d time.Duration, code codes.Code) {
	m := r.get(method)
	m.calls.Add(1)
	if code != codes.OK {
		m.errors.Add(1)
	}
	us := d.Microseconds()
	m.latencySum.Add(us)
	// CAS loop to keep max without a separate mutex.
	for {
		cur := m.latencyMax.Load()
		if us <= cur || m.latencyMax.CompareAndSwap(cur, us) {
			break
		}
	}
}

// Print dumps a snapshot of all method metrics to stdout.
func (r *Registry) Print() {
	r.mu.RLock()
	defer r.mu.RUnlock()
	fmt.Println("\n── gRPC method metrics ──────────────────────────────────────")
	if len(r.methods) == 0 {
		fmt.Println("  (no calls recorded yet)")
		return
	}
	for method, m := range r.methods {
		calls := m.calls.Load()
		errs := m.errors.Load()
		sumUS := m.latencySum.Load()
		maxUS := m.latencyMax.Load()
		var meanMS float64
		if calls > 0 {
			meanMS = float64(sumUS) / float64(calls) / 1000
		}
		fmt.Printf("  %-52s calls=%-5d errors=%-4d mean=%6.2fms max=%6.2fms\n",
			method, calls, errs, meanMS, float64(maxUS)/1000)
	}
}

// MetricsUnary returns a UnaryServerInterceptor that records per-call metrics.
func MetricsUnary() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		code := codes.OK
		if err != nil {
			code = status.Code(err)
		}
		Metrics.record(info.FullMethod, time.Since(start), code)
		return resp, err
	}
}

// MetricsStream returns a StreamServerInterceptor that records per-stream metrics.
func MetricsStream() grpc.StreamServerInterceptor {
	return func(
		srv any,
		ss grpc.ServerStream,
		info *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		start := time.Now()
		err := handler(srv, ss)
		code := codes.OK
		if err != nil {
			code = status.Code(err)
		}
		Metrics.record(info.FullMethod, time.Since(start), code)
		return err
	}
}
