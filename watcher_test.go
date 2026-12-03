package config

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/spf13/viper"
)

type testSource struct {
	attempts int
	closed   bool
}

func (s *testSource) Load(context.Context) ([]byte, error) {
	return nil, errors.New("unavailable")
}

func (s *testSource) Watch(ctx context.Context, apply func([]byte)) error {
	s.attempts++
	switch s.attempts {
	case 1:
		return errors.New("unavailable")
	case 2:
		apply([]byte("port: 8081"))
		apply([]byte("port: ["))
		apply([]byte("port: invalid"))
		apply([]byte("port: 9999\nserver: broken"))
		apply([]byte("port: 8082"))
		apply([]byte("port: 8082"))
		apply([]byte("name: new")) // The omitted port falls back to local.
		return errors.New("watch disconnected")
	}
	apply([]byte("port: 8084"))
	<-ctx.Done()
	return ctx.Err()
}

func (s *testSource) Close() error {
	s.closed = true
	return nil
}

func TestWatcherRecovery(t *testing.T) {
	t.Setenv("CONFIG_CENTER_TYPE", t.Name())
	s := new(testSource)
	registerTestSource(t, s)
	path := writeConfig(t, "port: 8080\nserver: {name: local}")
	r, err := Load(path, decodeService)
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
	t.Setenv("CONFIG_CENTER_TYPE", t.Name())
	s := new(testSource)
	registerTestSource(t, s)
	_, err := Load(writeConfig(t, "port: invalid"), decodeService)
	if err == nil || !s.closed {
		t.Fatalf("Load = %v, closed = %t", err, s.closed)
	}
}

func registerTestSource(t *testing.T, s Source) {
	t.Helper()
	Register(t.Name(), func(*viper.Viper) (Source, string, error) { return s, "test-key", nil })
	t.Cleanup(func() { sources.Delete(t.Name()) })
}

type restartSource struct {
	testSource
	synced chan struct{}
}

func (s *restartSource) Watch(ctx context.Context, apply func([]byte)) error {
	apply([]byte("port: 8080"))
	s.synced <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

func TestWatchAfterCancellation(t *testing.T) {
	s := &restartSource{synced: make(chan struct{}, 2)}
	t.Setenv("CONFIG_CENTER_TYPE", t.Name())
	registerTestSource(t, s)
	r, err := Load(writeConfig(t, "port: 8080"), decodeService)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := r.Watch(ctx, func(*serviceSettings) {}); err != nil {
		t.Fatal(err)
	}
	<-s.synced
	cancel()
	applied := make(chan int, 1)
	if err := r.Watch(t.Context(), func(cfg *serviceSettings) { applied <- cfg.Port }); err != nil {
		t.Fatal(err)
	}
	select {
	case port := <-applied:
		if port != 8080 {
			t.Fatal(port)
		}
	case <-time.After(time.Second):
		t.Fatal("restarted watch did not deliver current snapshot")
	}
}
