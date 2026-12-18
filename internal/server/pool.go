package server

import (
	"context"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// backendSlot tracks live capacity and health for one transcription backend.
// Whisper-class inference servers are effectively single-threaded — a second
// concurrent request queues inside the backend and both requests run slow, and
// a wedged backend (the zombie-request incident) holds its queue hostage
// indefinitely. Capacity-aware assignment therefore matters more than
// round-robin fairness: work goes to the least-loaded healthy backend, and
// backends never receive more concurrent requests than configured.
type backendSlot struct {
	backend   Backend
	inflight  atomic.Int64
	healthy   atomic.Bool
	probed    atomic.Bool
	chunks    atomic.Int64
	audioMs   atomic.Int64
	failures  atomic.Int64
	mu        sync.Mutex
	lastError string
	lastProbe time.Time
}

// BackendStatus is the operator-facing snapshot exposed through the API.
type BackendStatus struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Model       string  `json:"model"`
	Healthy     bool    `json:"healthy"`
	Probed      bool    `json:"probed"`
	Inflight    int64   `json:"inflight"`
	MaxInflight int64   `json:"max_inflight"`
	Chunks      int64   `json:"chunks_completed"`
	AudioHours  float64 `json:"audio_hours_processed"`
	Failures    int64   `json:"failures"`
	LastError   string  `json:"last_error,omitempty"`
}

// BackendPool assigns transcription work to backends by capacity and health.
type BackendPool struct {
	reserveMu sync.Mutex
	slots     []*backendSlot
	maxPer    int64
	wake      chan struct{}
	stopped   atomic.Bool
}

func NewBackendPool(backends []Backend, maxPerBackend int) *BackendPool {
	if maxPerBackend < 1 {
		maxPerBackend = 1
	}
	pool := &BackendPool{
		maxPer: int64(maxPerBackend),
		wake:   make(chan struct{}, 1),
	}
	for _, backend := range backends {
		slot := &backendSlot{backend: backend}
		slot.healthy.Store(true) // optimistic until first probe
		pool.slots = append(pool.slots, slot)
	}
	return pool
}

func (p *BackendPool) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Acquire blocks until a backend slot is free, preferring healthy backends
// with the fewest in-flight requests. When every backend is unhealthy the
// pool degrades to least-loaded assignment rather than starving the queue —
// probe failures can reflect a missing health endpoint rather than a dead
// backend, and a real failure surfaces fast through the transcription error
// path anyway.
func (p *BackendPool) Acquire(ctx context.Context) (Backend, func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return Backend{}, nil, err
		}
		if backend, slot, ok := p.tryAcquire(); ok {
			released := atomic.Bool{}
			release := func() {
				if released.CompareAndSwap(false, true) {
					slot.inflight.Add(-1)
					p.signal()
				}
			}
			return backend, release, nil
		}
		select {
		case <-ctx.Done():
			return Backend{}, nil, ctx.Err()
		case <-p.wake:
		case <-time.After(2 * time.Second):
			// Periodic re-evaluation covers edge cases where a wake is
			// consumed by another waiter before all releases are visible.
		}
	}
}

func (p *BackendPool) tryAcquire() (Backend, *backendSlot, bool) {
	p.reserveMu.Lock()
	defer p.reserveMu.Unlock()
	var best *backendSlot
	var bestAny *backendSlot
	for _, slot := range p.slots {
		inflight := slot.inflight.Load()
		if inflight >= p.maxPer {
			continue
		}
		if bestAny == nil || inflight < bestAny.inflight.Load() {
			bestAny = slot
		}
		if slot.healthy.Load() && (best == nil || inflight < best.inflight.Load()) {
			best = slot
		}
	}
	chosen := best
	if chosen == nil {
		chosen = bestAny // all unhealthy or all full-but-unhealthy
	}
	if chosen == nil {
		return Backend{}, nil, false
	}
	chosen.inflight.Add(1)
	return chosen.backend, chosen, true
}

// RecordSuccess tracks completed work for the capacity/metrics surface.
func (p *BackendPool) RecordSuccess(backendID string, audioSeconds float64) {
	if slot := p.slot(backendID); slot != nil {
		slot.chunks.Add(1)
		slot.audioMs.Add(int64(audioSeconds * 1000))
	}
}

// RecordFailure tracks backend request failures. Failures do not mark the
// backend unhealthy by themselves — transcription errors are usually
// input-specific — but they feed the operator metrics surface.
func (p *BackendPool) RecordFailure(backendID string, err error) {
	if slot := p.slot(backendID); slot != nil {
		slot.failures.Add(1)
		slot.mu.Lock()
		slot.lastError = err.Error()
		slot.mu.Unlock()
	}
}

func (p *BackendPool) slot(id string) *backendSlot {
	for _, slot := range p.slots {
		if slot.backend.ID == id {
			return slot
		}
	}
	return nil
}

// Status snapshots every backend for the API/UI.
func (p *BackendPool) Status() []BackendStatus {
	out := make([]BackendStatus, 0, len(p.slots))
	for _, slot := range p.slots {
		slot.mu.Lock()
		lastError := slot.lastError
		slot.mu.Unlock()
		out = append(out, BackendStatus{
			ID:          slot.backend.ID,
			Name:        slot.backend.Name,
			Model:       slot.backend.Model,
			Healthy:     slot.healthy.Load(),
			Probed:      slot.probed.Load(),
			Inflight:    slot.inflight.Load(),
			MaxInflight: p.maxPer,
			Chunks:      slot.chunks.Load(),
			AudioHours:  float64(slot.audioMs.Load()) / 3_600_000,
			Failures:    slot.failures.Load(),
			LastError:   lastError,
		})
	}
	return out
}

// StartProbing launches the health probe loop. A probe failure only marks the
// backend unhealthy on connection errors/timeouts and 5xx responses; a 404
// means the server flavor has no health endpoint (plain whisper.cpp) and is
// treated as indeterminate-but-usable.
func (p *BackendPool) StartProbing(ctx context.Context, interval time.Duration) {
	if interval < 5*time.Second {
		interval = 30 * time.Second
	}
	go func() {
		p.probeAll(ctx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				p.probeAll(ctx)
			}
		}
	}()
}

func (p *BackendPool) probeAll(ctx context.Context) {
	var wg sync.WaitGroup
	for _, slot := range p.slots {
		wg.Add(1)
		go func(slot *backendSlot) {
			defer wg.Done()
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_, err := slot.backend.Client.Health(probeCtx)
			cancel()
			wasHealthy := slot.healthy.Load()
			switch {
			case err == nil:
				slot.healthy.Store(true)
			case strings.Contains(err.Error(), "404"):
				// No health endpoint on this server flavor; indeterminate.
				slot.healthy.Store(true)
			default:
				slot.healthy.Store(false)
				slot.mu.Lock()
				slot.lastError = "probe: " + err.Error()
				slot.mu.Unlock()
			}
			slot.probed.Store(true)
			slot.mu.Lock()
			slot.lastProbe = time.Now()
			slot.mu.Unlock()
			if wasHealthy != slot.healthy.Load() {
				log.Printf("backend %s health changed: healthy=%v", slot.backend.Name, slot.healthy.Load())
				p.signal() // reassignment opportunity
			}
		}(slot)
	}
	wg.Wait()
}
