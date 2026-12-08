package config

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/spf13/viper"
)

type testSource struct {
	attempts int
	closes   int
}

type scriptedSource struct {
	testSource
	watch func(context.Context, func([]byte)) error
}

func (s *scriptedSource) Watch(ctx context.Context, apply func([]byte)) error {
	return s.watch(ctx, apply)
}

func TestWatchBackoffAndReset(t *testing.T) {
	path := writeConfig(t, "port: 8080")
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var attempts []time.Time
		s := &scriptedSource{watch: func(ctx context.Context, apply func([]byte)) error {
			attempts = append(attempts, time.Now())
			switch len(attempts) {
			case 9:
				apply([]byte("port: 8080")) // An unchanged valid snapshot also counts as a sync.
			case 11:
				cancel()
			}
			return errors.New("disconnected")
		}}
		r := &Result[serviceSettings]{path: path, remote: s, decode: decodeService}
		r.run(ctx, func(*serviceSettings) ([]string, error) { return nil, nil }, &serviceSettings{Port: 8080}, false)
		for i, ceiling := range []time.Duration{1, 2, 4, 8, 16, 30, 30, 30, 1, 2} {
			delay := attempts[i+1].Sub(attempts[i])
			upper := ceiling * time.Second
			if delay < upper/2 || delay >= upper {
				t.Errorf("retry %d waited %v, want [%v, %v)", i+1, delay, upper/2, upper)
			}
		}
	})
}

func TestConcurrentCloseWhileCallbackCallsWatch(t *testing.T) {
	watching := make(chan context.Context, 1)
	callbackStarted := make(chan struct{})
	restart := make(chan struct{})
	s := &scriptedSource{watch: func(ctx context.Context, apply func([]byte)) error {
		watching <- ctx
		apply([]byte("port: 8081"))
		return ctx.Err()
	}}
	r := &Result[serviceSettings]{path: writeConfig(t, "port: 8080"), remote: s, decode: decodeService}
	restarted := make(chan error, 1)
	if err := r.Watch(t.Context(), func(*serviceSettings) {
		close(callbackStarted)
		<-restart
		restarted <- r.Watch(t.Context(), func(*serviceSettings) {})
	}); err != nil {
		t.Fatal(err)
	}
	ctx := <-watching
	<-callbackStarted
	finished := make(chan error, 2)
	go func() { finished <- r.Close() }()
	<-ctx.Done()
	go func() { finished <- r.Close() }()
	select {
	case <-finished:
		t.Fatal("Close returned before the callback finished")
	default:
	}
	close(restart)
	select {
	case err := <-restarted:
		if err == nil {
			t.Fatal("Watch accepted a closing result")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Watch in callback deadlocked with Close")
	}
	for range 2 {
		if err := <-finished; err != nil {
			t.Fatal(err)
		}
	}
	if s.closes != 1 {
		t.Fatal("source still open")
	}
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
	s.closes++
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
	if err := r.Close(); err != nil || s.closes != 1 {
		t.Fatalf("Close = %v, close count = %d", err, s.closes)
	}
}

func TestDecodeFailureClosesSource(t *testing.T) {
	t.Setenv("CONFIG_CENTER_TYPE", t.Name())
	s := new(testSource)
	registerTestSource(t, s)
	_, err := Load(writeConfig(t, "port: invalid"), decodeService)
	if err == nil || s.closes != 1 {
		t.Fatalf("Load = %v, close count = %d", err, s.closes)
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
