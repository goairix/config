package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

type serviceSettings struct {
	Name string
	Port int
}

func decodeService(v *viper.Viper) (*serviceSettings, error) {
	v.AllowEmptyEnv(true)
	if err := v.BindEnv("name", "CONFIG_TEST_NAME"); err != nil {
		return nil, err
	}
	var cfg serviceSettings
	return &cfg, v.Unmarshal(&cfg)
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLocalLoad(t *testing.T) {
	t.Setenv("CONFIG_CENTER_TYPE", "static")
	t.Setenv("CONFIG_TEST_NAME", "")
	path := writeConfig(t, "name: local\nport: 8080\n")
	r, err := Load(path, decodeService)
	if err != nil {
		t.Fatal(err)
	}
	if r.Config.Name != "" || r.Config.Port != 8080 || r.Source != "local" || r.SourcePath != path {
		t.Fatal(r.Config)
	}
	if err := r.Watch(context.Background(), func(*serviceSettings) { t.Error("unexpected update") }); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path+".missing", decodeService); err == nil {
		t.Fatal("missing local file accepted")
	}
}

type yamlSource struct {
	testSource
	data string
}

func (s *yamlSource) read(context.Context) ([]byte, int64, error) { return []byte(s.data), 1, nil }

func TestRemoteMerge(t *testing.T) {
	t.Setenv("CONFIG_CENTER_TYPE", "etcd")
	t.Setenv("CONFIG_TEST_NAME", "")
	path := writeConfig(t, "config_center: {etcd: {key: /service/config}}\nname: local\nport: 8080")
	for _, tc := range []struct {
		data   string
		source string
		port   int
	}{
		{"name: remote\nport: 8081", "etcd", 8081},
		{"name: remote", "etcd", 8080},
		{"port: [", "local", 8080},
	} {
		r, err := load(path, decodeService, func(EtcdConfig) source { return &yamlSource{data: tc.data} })
		if err != nil {
			t.Fatal(err)
		}
		if r.Config.Name != "" || r.Config.Port != tc.port || r.Source != tc.source {
			t.Errorf("remote %q: config=%+v source=%s", tc.data, r.Config, r.Source)
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
