// Package config loads service-defined configuration from local YAML and an optional registered source.
package config

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/joho/godotenv"
	"github.com/spf13/cast"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v3"
)

// Result owns the optional remote connection. Config is the immutable initial snapshot.
// Call Close when the service stops, including when Watch is never used.
type Result[T any] struct {
	Config     *T
	Source     string
	SourcePath string

	path      string
	decode    func(*viper.Viper) (*T, error)
	remote    Source
	adoption  Adoption
	mu        sync.Mutex
	watchCtx  context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	closed    bool
	closeOnce sync.Once
	closeErr  error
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
	r := &Result[T]{
		path: path, decode: decode, Source: "local", SourcePath: path,
		adoption: Adoption{Schema: 1, Source: "local", State: "local"},
	}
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
		r.adoption.Source, r.adoption.Key = center.Type, location
		snapshot, err := loadSnapshot(context.Background(), remote)
		switch {
		case err != nil:
			slog.Warn("从配置中心加载失败，回退使用本地配置", "error", err)
		case snapshot.Missing:
			r.adoption.observe(snapshot, "local")
		default:
			if err = mergeRemote(v, snapshot.Data); err == nil {
				r.Config, err = decode(v)
			}
			if err == nil {
				r.Source, r.SourcePath = center.Type, location
				r.adoption.observe(snapshot, "applied")
				return r, nil
			}
			slog.Warn("远端配置无效，回退使用本地配置", "error", err)
			r.adoption.observe(snapshot, "rejected")
			// Decode a fresh local document after the attempted remote merge.
			v, err = readLocal(path)
			if err != nil {
				return nil, errors.Join(err, r.Close())
			}
		}
	}
	r.Config, err = decode(v)
	if err != nil {
		return nil, errors.Join(err, r.Close())
	}
	return r, nil
}

func mergeRemote(v *viper.Viper, data []byte) error {
	var remote map[string]any
	if err := yaml.Unmarshal(data, &remote); err != nil {
		return err
	}
	// Viper silently skips conflicting branches, so check the whole document first.
	for key, value := range remote {
		if err := checkShape(key, v.Get(key), value); err != nil {
			return err
		}
	}
	return v.MergeConfigMap(remote)
}

func checkShape(path string, local, remote any) error {
	if local == nil {
		return nil
	}
	if m, ok := remote.(map[any]any); ok {
		remote = cast.ToStringMap(m)
	}
	base, baseMap := local.(map[string]any)
	overrides, overrideMap := remote.(map[string]any)
	if baseMap != overrideMap {
		return fmt.Errorf("配置项 %q 的映射结构与本地配置冲突", path)
	}
	for key, value := range overrides {
		if err := checkShape(path+"."+key, base[strings.ToLower(key)], value); err != nil {
			return err
		}
	}
	return nil
}

func readLocal(path string) (*viper.Viper, error) {
	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}
	return v, nil
}
