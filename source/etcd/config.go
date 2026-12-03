package etcd

import (
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config holds connection settings for a single etcd key.
type Config struct {
	Endpoints         []string      `mapstructure:"endpoints"`
	Key               string        `mapstructure:"key"`
	Timeout           time.Duration `mapstructure:"timeout"`
	Username          string        `mapstructure:"username"`
	Password          string        `mapstructure:"password"`
	AllowInsecureAuth bool          `mapstructure:"allow_insecure_auth"`
}

// Decode reads the config_center.etcd subsection and its CONFIG_CENTER_ETCD_* overrides.
// Pass nil when the local YAML does not contain that subsection.
func Decode(v *viper.Viper) (*Config, error) {
	if v == nil {
		v = viper.New()
	}
	v.AllowEmptyEnv(true)
	for _, field := range []string{"key", "timeout", "username", "password", "allow_insecure_auth"} {
		if err := v.BindEnv(field, "CONFIG_CENTER_ETCD_"+strings.ToUpper(field)); err != nil {
			return nil, err
		}
	}
	if endpoints, ok := os.LookupEnv("CONFIG_CENTER_ETCD_ENDPOINTS"); ok {
		var hosts []string
		if endpoints != "" {
			hosts = strings.Split(endpoints, ",")
		}
		v.Set("endpoints", hosts)
	}
	if len(v.AllSettings()) == 0 {
		return nil, nil
	}
	var cfg Config
	err := v.Unmarshal(&cfg)
	return &cfg, err
}
