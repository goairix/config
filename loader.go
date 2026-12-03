// Package config loads service-defined configuration from local YAML and an optional registered source.
package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

// Result owns the optional remote connection. Config is the immutable initial snapshot.
// Call Close when the service stops, including when Watch is never used.
type Result[T any] struct {
	Config     *T
	Source     string
	SourcePath string

	path   string
	decode func(*viper.Viper) (*T, error)
	remote Source
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
	closed bool
}

// Load reads the local file, merges remote YAML if configured, then invokes decode.
// The service applies its own field defaults and environment bindings inside decode.
func Load[T any](path string, decode func(*viper.Viper) (*T, error)) (*Result[T], error) {
	if decode == nil {
		return nil, errors.New("config: nil decoder")
	}
	_ = godotenv.Load()
	v, err := readLocal(path)
	if err != nil {
		return nil, err
	}
	center, err := DecodeCenter(v)
	if err != nil {
		return nil, fmt.Errorf("解析引导配置失败: %w", err)
	}
	r := &Result[T]{path: path, decode: decode, Source: "local", SourcePath: path}
	if center != nil && center.Type != "" && center.Type != "static" {
		factory, ok := sources.Load(center.Type)
		if !ok {
			return nil, fmt.Errorf("config: source %q is not registered; import its source package", center.Type)
		}
		remote, location, err := factory.(OpenSource)(section(v, "config_center."+center.Type))
		if err != nil {
			return nil, fmt.Errorf("config: open source %q: %w", center.Type, err)
		}
		if remote == nil {
			return nil, fmt.Errorf("config: source %q returned nil", center.Type)
		}
		r.remote = remote
		data, err := remote.Load(context.Background())
		if err == nil {
			err = v.MergeConfig(bytes.NewReader(data))
		}
		if err != nil {
			slog.Warn("从配置中心加载失败，回退使用本地配置", "error", err)
		} else {
			r.Source, r.SourcePath = center.Type, location
		}
	}
	r.Config, err = decode(v)
	if err != nil {
		return nil, errors.Join(err, r.Close())
	}
	return r, nil
}

func readLocal(path string) (*viper.Viper, error) {
	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}
	return v, nil
}
