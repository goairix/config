package etcd

import (
	"testing"

	"github.com/spf13/viper"
)

func TestExplicitEmptyEndpointsOverrideYAML(t *testing.T) {
	v := viper.New()
	v.SetDefault("endpoints", []string{"localhost:2379"})
	v.SetDefault("key", "/service/config")
	t.Setenv("CONFIG_CENTER_ETCD_ENDPOINTS", "")
	cfg, err := Decode(v)
	if err != nil {
		t.Fatal(err)
	}
	if cfg == nil || len(cfg.Endpoints) != 0 || cfg.Key != "/service/config" {
		t.Fatalf("unexpected etcd config: %+v", cfg)
	}
}
