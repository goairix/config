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

func TestOpenCredentialTransport(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		endpoints                []string
		allowInsecure, wantError bool
	}{
		{"bare", []string{"node:2379"}, false, true},
		{"http", []string{"http://node:2379"}, false, true},
		{"mixed", []string{"https://node1:2379", "node2:2379"}, false, true},
		{"empty", nil, false, true},
		{"missing host", []string{"https://:2379"}, false, true},
		{"https", []string{"https://node:2379"}, false, false},
		{"development opt-in", []string{"http://localhost:2379"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := viper.New()
			v.Set("endpoints", tc.endpoints)
			v.Set("username", "service")
			v.Set("password", "test")
			v.Set("allow_insecure_auth", tc.allowInsecure)
			_, _, err := open(v)
			if (err != nil) != tc.wantError {
				t.Fatalf("open error = %v, wantError = %t", err, tc.wantError)
			}
		})
	}
}

func TestInsecureAuthEnvOverride(t *testing.T) {
	v := viper.New()
	v.SetDefault("endpoints", []string{"localhost:2379"})
	v.SetDefault("username", "service")
	v.SetDefault("password", "test")
	t.Setenv("CONFIG_CENTER_ETCD_ALLOW_INSECURE_AUTH", "true")
	if _, _, err := open(v); err != nil {
		t.Fatal(err)
	}
	v.SetDefault("allow_insecure_auth", true)
	t.Setenv("CONFIG_CENTER_ETCD_ALLOW_INSECURE_AUTH", "false")
	if _, _, err := open(v); err == nil {
		t.Fatal("allow_insecure_auth YAML overrode the environment")
	}
}
