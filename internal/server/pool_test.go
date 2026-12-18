package server

import (
	"context"
	"errors"
	"testing"
	"time"
)

func testBackend(id string) Backend {
	return Backend{ID: id, Name: id, BaseURL: "http://unused", Model: "m"}
}

func TestPoolAcquireRespectsCapacity(t *testing.T) {
	pool := NewBackendPool([]Backend{testBackend("a")}, 1)
	ctx := context.Background()

	_, release1, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Second acquire must block: capacity 1 and the slot is held.
	blocked := make(chan struct{})
	go func() {
		_, release2, err := pool.Acquire(ctx)
		if err == nil {
			release2()
		}
		close(blocked)
	}()
	select {
	case <-blocked:
		t.Fatal("acquire should block while the only slot is held")
	case <-time.After(100 * time.Millisecond):
	}
	release1()
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("acquire should proceed after release")
	}
}

func TestPoolPrefersLeastLoadedHealthy(t *testing.T) {
	pool := NewBackendPool([]Backend{testBackend("a"), testBackend("b")}, 2)
	ctx := context.Background()

	backend1, release1, _ := pool.Acquire(ctx)
	defer release1()
	backend2, release2, _ := pool.Acquire(ctx)
	defer release2()
	if backend1.ID == backend2.ID {
		t.Errorf("expected spread across backends, got %s twice", backend1.ID)
	}
}

func TestPoolSkipsUnhealthyWhenHealthyAvailable(t *testing.T) {
	pool := NewBackendPool([]Backend{testBackend("a"), testBackend("b")}, 1)
	pool.slot("a").healthy.Store(false)
	pool.slot("a").probed.Store(true)

	backend, release, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if backend.ID != "b" {
		t.Errorf("expected healthy backend b, got %s", backend.ID)
	}
}

func TestPoolDegradesToUnhealthyRatherThanStarving(t *testing.T) {
	pool := NewBackendPool([]Backend{testBackend("a")}, 1)
	pool.slot("a").healthy.Store(false)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	backend, release, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("should degrade to unhealthy backend rather than starve: %v", err)
	}
	release()
	if backend.ID != "a" {
		t.Errorf("got %s", backend.ID)
	}
}

func TestPoolMetricsRecording(t *testing.T) {
	pool := NewBackendPool([]Backend{testBackend("a")}, 1)
	pool.RecordSuccess("a", 1200)
	pool.RecordSuccess("a", 600)
	pool.RecordFailure("a", errors.New("boom"))

	status := pool.Status()
	if len(status) != 1 {
		t.Fatalf("status len %d", len(status))
	}
	if status[0].Chunks != 2 {
		t.Errorf("chunks %d", status[0].Chunks)
	}
	if status[0].AudioHours != 0.5 {
		t.Errorf("audio hours %f", status[0].AudioHours)
	}
	if status[0].Failures != 1 || status[0].LastError != "boom" {
		t.Errorf("failure tracking: %+v", status[0])
	}
}

func TestPoolAcquireContextCancel(t *testing.T) {
	pool := NewBackendPool([]Backend{testBackend("a")}, 1)
	_, release, _ := pool.Acquire(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, _, err := pool.Acquire(ctx); err == nil {
		t.Fatal("expected context error while waiting for a full pool")
	}
	release()
}
