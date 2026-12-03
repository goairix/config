package etcd_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/goairix/config"
	_ "github.com/goairix/config/source/etcd"
	"github.com/spf13/viper"
	clientv3 "go.etcd.io/etcd/client/v3"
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

// Set CONFIG_TEST_ETCD_ENDPOINT to a disposable etcd endpoint to run this test.
func TestEtcdServiceIsolation(t *testing.T) {
	endpoint := os.Getenv("CONFIG_TEST_ETCD_ENDPOINT")
	if endpoint == "" {
		t.Skip("set CONFIG_TEST_ETCD_ENDPOINT to run etcd integration")
	}
	t.Setenv("CONFIG_CENTER_TYPE", "etcd")
	t.Setenv("CONFIG_CENTER_ETCD_ENDPOINTS", endpoint)
	t.Setenv("CONFIG_TEST_NAME", "env-name")
	c, err := clientv3.New(clientv3.Config{Endpoints: []string{endpoint}, DialTimeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	prefix := fmt.Sprintf("/goairix-config-test/%d/", time.Now().UnixNano())
	defer func() {
		_, err := c.Delete(ctx, prefix, clientv3.WithPrefix())
		if err != nil {
			t.Error(err)
		}
	}()
	put := func(service, value string) {
		t.Helper()
		if _, err := c.Put(ctx, prefix+service, value); err != nil {
			t.Fatal(err)
		}
	}
	loadService := func(service string) *config.Result[serviceSettings] {
		t.Helper()
		path := writeConfig(t, fmt.Sprintf("config_center:\n  etcd: {key: %q}\nport: 1000\n", prefix+service))
		result, err := config.Load(path, decodeService)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := result.Close(); err != nil {
				t.Error(err)
			}
		})
		return result
	}
	put("a", "port: 2000")
	a, b := loadService("a"), loadService("b")
	if a.Config.Port != 2000 || a.Source != "etcd" || a.SourcePath != prefix+"a" || b.Config.Port != 1000 || b.Source != "local" {
		t.Fatalf("initial %v %v", a.Config, b.Config)
	}
	updates := func(r *config.Result[serviceSettings]) <-chan serviceSettings {
		t.Helper()
		ch := make(chan serviceSettings, 16)
		if err := r.Watch(ctx, func(v *serviceSettings) { ch <- *v }); err != nil {
			t.Fatal(err)
		}
		return ch
	}
	expect := func(ch <-chan serviceSettings, port int) {
		t.Helper()
		select {
		case got := <-ch:
			if got.Port != port || got.Name != "env-name" {
				t.Fatalf("got %+v, want port %d and env-name", got, port)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %d", port)
		}
	}
	put("a", "port: 2001") // Between Load and Watch.
	ac, bc := updates(a), updates(b)
	expect(ac, 2001)
	put("a", "port: [")
	put("a", "name: from-remote")
	expect(ac, 1000)
	put("b", "port: 3000")
	expect(bc, 3000)
	put("a", "port: 2002")
	expect(ac, 2002)
	if _, err := c.Delete(ctx, prefix+"a"); err != nil {
		t.Fatal(err)
	}
	expect(ac, 1000)
	put("a", "port: 2003")
	expect(ac, 2003)

	// A deletion between the initial read and watch establishment has no live event.
	second := loadService("a")
	if _, err := c.Delete(ctx, prefix+"a"); err != nil {
		t.Fatal(err)
	}
	sc := updates(second)
	expect(sc, 1000)
	put("a", "port: 2004")
	expect(sc, 2004)
}
