package config

import "github.com/spf13/viper"

// Center selects the backend registered for a service.
type Center struct {
	Type string `mapstructure:"type"`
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
	var cfg Center
	if err := center.Unmarshal(&cfg); err != nil {
		return nil, err
	}
	if cfg.Type == "" && v.Sub("config_center") == nil {
		return nil, nil
	}
	return &cfg, nil
}
