package config

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

type testSource struct {
	reads  atomic.Int32
	closed bool
}

func (s *testSource) read(context.Context) ([]byte, int64, error) {
	switch s.reads.Add(1) {
	case 1, 2:
		return nil, 0, errors.New("unavailable")
	case 3:
		return []byte("port: 8081"), 10, nil
	default:
		return []byte("port: 8084"), 15, nil
	}
}

func (s *testSource) follow(ctx context.Context, revision int64, apply func([]byte)) {
	if revision == 10 {
		apply([]byte("port: ["))
		apply([]byte("port: invalid"))
		apply([]byte("port: 8082"))
		apply([]byte("port: 8082"))
		apply([]byte("name: new")) // The omitted port falls back to local.
		return                     // Disconnected before the next write.
	}
	<-ctx.Done()
}

func (s *testSource) close() error {
	s.closed = true
	return nil
}

func TestWatcherRecovery(t *testing.T) {
	t.Setenv("CONFIG_CENTER_TYPE", "etcd")
	s := new(testSource)
	path := writeConfig(t, "config_center: {type: etcd, etcd: {key: service}}\nport: 8080")
	r, err := load(path, decodeService, func(EtcdConfig) source { return s })
	if err != nil {
		t.Fatal(err)
	}
	if r.Config.Port != 8080 || r.Source != "local" {
		t.Fatal(r.Config)
	}
	ch := make(chan int, 8)
	if err := r.Watch(t.Context(), func(cfg *serviceSettings) { ch <- cfg.Port }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	for _, want := range []int{8081, 8082, 8080, 8084} {
		select {
		case got := <-ch:
			if got != want {
				t.Fatalf("got port %d, want %d", got, want)
			}
		case <-time.After(4 * time.Second):
			t.Fatalf("timed out waiting for port %d", want)
		}
	}
	if err := r.Close(); err != nil || !s.closed {
		t.Fatalf("Close = %v, closed = %t", err, s.closed)
	}
}

func TestDecodeFailureClosesSource(t *testing.T) {
	t.Setenv("CONFIG_CENTER_TYPE", "etcd")
	s := new(testSource)
	_, err := load(writeConfig(t, "config_center: {type: etcd, etcd: {key: service}}\nport: invalid"), decodeService, func(EtcdConfig) source { return s })
	if err == nil || !s.closed {
		t.Fatalf("Load = %v, closed = %t", err, s.closed)
	}
}
