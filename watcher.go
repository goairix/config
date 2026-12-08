package config

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"reflect"
	"time"

	"github.com/joho/godotenv"
)

// Watch delivers changed snapshots serially. The callback must return before Close can finish.
// Use Config for the initial value. After cancellation, a new watch publishes
// the current snapshot on its first successful sync. Local mode has no watcher.
func (r *Result[T]) Watch(ctx context.Context, publish func(*T)) error {
	if publish == nil {
		return r.watch(ctx, nil, false)
	}
	return r.watch(ctx, func(cfg *T) ([]string, error) {
		publish(cfg)
		return nil, nil
	}, false)
}

// WatchApplied starts watching after the caller has activated Config. It reports
// that initial state immediately. For later snapshots, apply returns the fields
// requiring a restart and any application error. Only a complete success advances
// the applied revision. GOAIRIX_CONFIG_STATUS_FILE selects the optional report file.
func (r *Result[T]) WatchApplied(ctx context.Context, apply func(*T) ([]string, error)) error {
	return r.watch(ctx, apply, true)
}

func (r *Result[T]) watch(ctx context.Context, apply func(*T) ([]string, error), report bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("配置监听器已关闭")
	}
	if r.remote == nil {
		if report {
			r.adoption.report()
		}
		return nil
	}
	if r.watchCtx != nil && r.watchCtx.Err() == nil {
		return nil
	}
	if apply == nil {
		return errors.New("配置监听缺少更新回调")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx, r.cancel = context.WithCancel(ctx)
	previousDone, done := r.done, make(chan struct{})
	r.watchCtx, r.done = ctx, done
	if previousDone == nil && report {
		r.adoption.report()
	}
	go func() {
		defer close(done)
		previous := r.Config
		if previousDone != nil {
			<-previousDone
			previous = nil
		}
		r.run(ctx, apply, previous, report)
	}()
	return nil
}

func (r *Result[T]) run(ctx context.Context, apply func(*T) ([]string, error), previous *T, report bool) {
	const initialBackoff = time.Second
	backoff := initialBackoff
	observe := func(s Snapshot) {
		if ctx.Err() != nil {
			return
		}
		_ = godotenv.Load()
		v, err := readLocal(r.path)
		if err == nil && !s.Missing {
			err = mergeRemote(v, s.Data)
		}
		var cfg *T
		if err == nil {
			cfg, err = r.decode(v)
		}
		state := "rejected"
		if err != nil {
			slog.Warn("忽略无效配置更新", "error", err)
		} else {
			backoff = initialBackoff
			var pending []string
			if !reflect.DeepEqual(previous, cfg) {
				pending, err = apply(cfg)
			}
			switch {
			case err != nil:
				previous = nil // A callback may have changed part of the runtime before failing.
				slog.Warn("配置更新应用失败", "error", err)
			case len(pending) != 0:
				previous = nil
				state = "restart_required"
			default:
				previous = cfg
				if s.Missing {
					state = "local"
				} else {
					state = "applied"
				}
			}
		}
		r.adoption.observe(s, state)
		if report {
			r.adoption.report()
		}
	}
	for ctx.Err() == nil {
		err := watchSnapshots(ctx, r.remote, observe)
		if ctx.Err() != nil {
			return
		}
		delay := backoff/2 + rand.N(backoff/2)
		if err != nil {
			slog.Warn("配置监听断开，稍后重试", "error", err, "delay", delay)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		backoff = min(2*backoff, 30*time.Second)
	}
}

// Close stops the watcher and closes its source. Repeated calls are safe.
func (r *Result[T]) Close() error {
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		cancel, done := r.cancel, r.done
		r.mu.Unlock()

		if cancel != nil {
			cancel()
			<-done
		}
		if r.remote != nil {
			r.closeErr = r.remote.Close()
		}
	})
	return r.closeErr
}
