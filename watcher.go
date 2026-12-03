package config

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"time"

	"github.com/joho/godotenv"
)

// Watch delivers changed snapshots serially. The callback must return before Close can finish.
// Watch is a no-op in local mode. Use Config for the initial value.
func (r *Result[T]) Watch(ctx context.Context, publish func(*T)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errors.New("配置监听器已关闭")
	}
	if r.remote == nil || r.done != nil {
		return nil
	}
	if publish == nil {
		return errors.New("配置监听缺少更新回调")
	}
	ctx, r.cancel = context.WithCancel(ctx)
	r.done = make(chan struct{})
	go r.run(ctx, publish)
	return nil
}

func (r *Result[T]) run(ctx context.Context, publish func(*T)) {
	defer close(r.done)
	previous := r.Config
	apply := func(data []byte) {
		_ = godotenv.Load()
		v, err := readLocal(r.path)
		if err == nil {
			err = v.MergeConfig(bytes.NewReader(data))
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
		data, rev, err := r.remote.read(ctx)
		if err == nil {
			apply(data)
		} else if ctx.Err() == nil {
			slog.Warn("同步配置中心失败", "error", err)
		}
		if rev > 0 {
			r.remote.follow(ctx, rev, apply)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// Close stops the watcher and closes its etcd connection. Repeated calls are safe.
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
		return r.remote.close()
	}
	return nil
}
