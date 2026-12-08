package etcd

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestAdoptionPublishesOnlyTheConfiguredKey(t *testing.T) {
	v := viper.New()
	v.Set("key", "/config/checkout")
	v.Set("endpoints", []string{"https://host:2379"})
	v.Set("username", "service")
	v.Set("password", "fixture-password")
	s, _, err := open(v)
	if err != nil {
		t.Fatal(err)
	}
	source, ok := s.(interface{ AdoptionKey() string })
	if !ok || source.AdoptionKey() != "/config/checkout" {
		t.Fatal("etcd must explicitly expose the configured key for adoption reports")
	}
}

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

func TestRejectInvalidCredentials(t *testing.T) {
	const marker = "sensitive-marker"
	for _, tc := range []struct {
		name, endpoint, username, password string
		insecure                           bool
	}{
		{"userinfo without auth fields", "https://user:" + marker + "@host:2379", "", "", false},
		{"userinfo with opt-in", "http://user:" + marker + "@host:2379", "user", marker, true},
		{"bare userinfo", "user:" + marker + "@host:2379", "", "", false},
		{"malformed userinfo", "https://user:%zz" + marker + "@host:2379", "", "", false},
		{"username only", "https://host:2379", marker, "", false},
		{"password only with opt-in", "localhost:2379", "", marker, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := viper.New()
			v.Set("endpoints", []string{"https://first:2379", tc.endpoint})
			v.Set("username", tc.username)
			v.Set("password", tc.password)
			v.Set("allow_insecure_auth", tc.insecure)
			_, _, err := open(v)
			if err == nil {
				t.Fatal("invalid credentials accepted")
			}
			if strings.Contains(err.Error(), marker) {
				t.Fatal("credential included in error")
			}
		})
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

func TestCredentialValidationUsesEffectiveSettings(t *testing.T) {
	v := viper.New()
	v.SetDefault("endpoints", []string{"https://host:2379"})
	v.SetDefault("username", "service")
	v.SetDefault("password", "configured")
	t.Setenv("CONFIG_CENTER_ETCD_PASSWORD", "")
	if _, _, err := open(v); err == nil {
		t.Fatal("empty password override left authentication incomplete")
	}
	t.Setenv("CONFIG_CENTER_ETCD_USERNAME", "")
	v.Set("endpoints", []string{"127.0.0.1:2379", "[::1]:2379", "unix:///tmp/etcd@local.sock"})
	if _, _, err := open(v); err != nil {
		t.Fatal(err)
	}
}
