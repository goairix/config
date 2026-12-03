package config

import (
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Center 配置中心配置
type Center struct {
	Type string      `mapstructure:"type"` // "etcd"
	Etcd *EtcdConfig `mapstructure:"etcd,omitempty"`
}

// EtcdConfig etcd 配置中心连接配置
type EtcdConfig struct {
	Endpoints []string      `mapstructure:"endpoints"`
	Key       string        `mapstructure:"key"`
	Timeout   time.Duration `mapstructure:"timeout"`
	Username  string        `mapstructure:"username"`
	Password  string        `mapstructure:"password"`
}

func section(v *viper.Viper, name string) *viper.Viper {
	sub := v.Sub(name)
	if sub == nil {
		sub = viper.New()
	}
	sub.AllowEmptyEnv(true)
	return sub
}

// DecodeCenter reads config_center and its CONFIG_CENTER_* environment overrides.
func DecodeCenter(v *viper.Viper) (*Center, error) {
	center := section(v, "config_center")
	_ = center.BindEnv("type", "CONFIG_CENTER_TYPE")
	_ = center.BindEnv("etcd.endpoints", "CONFIG_CENTER_ETCD_ENDPOINTS")
	_ = center.BindEnv("etcd.key", "CONFIG_CENTER_ETCD_KEY")
	_ = center.BindEnv("etcd.timeout", "CONFIG_CENTER_ETCD_TIMEOUT")
	_ = center.BindEnv("etcd.username", "CONFIG_CENTER_ETCD_USERNAME")
	_ = center.BindEnv("etcd.password", "CONFIG_CENTER_ETCD_PASSWORD")
	if value, ok := os.LookupEnv("CONFIG_CENTER_ETCD_ENDPOINTS"); ok {
		if value == "" {
			center.Set("etcd.endpoints", []string{})
		} else {
			center.Set("etcd.endpoints", strings.Split(value, ","))
		}
	}
	var cfg Center
	if err := center.Unmarshal(&cfg); err != nil {
		return nil, err
	}
	if cfg.Type == "" && cfg.Etcd == nil {
		return nil, nil
	}
	return &cfg, nil
}
