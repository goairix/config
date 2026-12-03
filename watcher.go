package config

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"time"

	"github.com/joho/godotenv"
)

// Watch delivers changed snapshots serially. The callback must return before Close can finish.
// Use Config for the initial value. After cancellation, a new watch publishes
// the current snapshot on its first successful sync. Local mode has no watcher.
func (r *Result[T]) Watch(ctx context.Context, publish func(*T)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("配置监听器已关闭")
	}
	if r.remote == nil || (r.watchCtx != nil && r.watchCtx.Err() == nil) {
		return nil
	}
	if publish == nil {
		return errors.New("配置监听缺少更新回调")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx, r.cancel = context.WithCancel(ctx)
	previousDone, done := r.done, make(chan struct{})
	r.watchCtx, r.done = ctx, done
	go func() {
		defer close(done)
		previous := r.Config
		if previousDone != nil {
			<-previousDone
			previous = nil
		}
		r.run(ctx, publish, previous)
	}()
	return nil
}

func (r *Result[T]) run(ctx context.Context, publish func(*T), previous *T) {
	apply := func(data []byte) {
		_ = godotenv.Load()
		v, err := readLocal(r.path)
		if err == nil {
			err = mergeRemote(v, data)
		}
		if err != nil {
			slog.Warn("忽略无效配置更新", "error", err)
			return
		}
		cfg, err := r.decode(v)
		if err != nil {
			slog.Warn("忽略无法解码的配置更新", "error", err)
			return
		}
		if !reflect.DeepEqual(previous, cfg) {
			previous = cfg
			publish(cfg)
		}
	}
	for ctx.Err() == nil {
		if err := r.remote.Watch(ctx, apply); err != nil && ctx.Err() == nil {
			slog.Warn("配置监听断开，稍后重试", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// Close stops the watcher and closes its source. Repeated calls are safe.
func (r *Result[T]) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	if r.cancel != nil {
		r.cancel()
		<-r.done
	}
	if r.remote != nil {
		return r.remote.Close()
	}
	return nil
}
