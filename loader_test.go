package config

import (
	"context"
	"errors"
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

func (s *yamlSource) Load(context.Context) ([]byte, error) { return []byte(s.data), nil }

func TestRemoteMerge(t *testing.T) {
	t.Setenv("CONFIG_CENTER_TYPE", t.Name())
	s := &yamlSource{}
	registerTestSource(t, s)
	t.Setenv("CONFIG_TEST_NAME", "")
	path := writeConfig(t, "name: local\nport: 8080\nserver: {http: {timeout: 5}}")
	for _, tc := range []struct {
		data   string
		source string
		port   int
	}{
		{"name: remote\nport: 8081", t.Name(), 8081},
		{"name: remote", t.Name(), 8080},
		{"port: [", "local", 8080},
		{"port: 9001\nSERVER: {HTTP: broken}", "local", 8080},
		{"port: 9001\nserver: {http: null}", "local", 8080},
		{"port: 9001\nname: {}", "local", 8080},
	} {
		s.data = tc.data
		r, err := Load(path, decodeService)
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

func TestMergedConfigRejectedAtStartup(t *testing.T) {
	const data = "port: 0"
	legacy := &yamlSource{data: data}
	revisioned := &revisionFixture{initial: Snapshot{ClusterID: "ff", Revision: 42, Data: []byte(data)}}
	for _, tc := range []struct {
		name   string
		source Source
		base   *testSource
	}{
		{"legacy", legacy, &legacy.testSource},
		{"revisioned", revisioned, &revisioned.testSource},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CONFIG_CENTER_TYPE", t.Name())
			registerTestSource(t, tc.source)
			invalidPort := errors.New("port must be positive")
			r, err := Load(writeConfig(t, "port: 80"), func(v *viper.Viper) (*serviceSettings, error) {
				if v.GetInt("port") < 1 {
					return nil, invalidPort
				}
				return decodeService(v)
			})
			if !errors.Is(err, invalidPort) || r != nil || tc.base.closes != 1 {
				t.Fatalf("Load returned result=%t, error=%v, close calls=%d", r != nil, err, tc.base.closes)
			}
		})
	}
}
