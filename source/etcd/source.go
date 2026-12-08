// Package etcd registers the etcd configuration source.
package etcd

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/goairix/config"
	"github.com/spf13/viper"
	clientv3 "go.etcd.io/etcd/client/v3"
)

func init() { config.Register("etcd", open) }

func open(v *viper.Viper) (config.Source, string, error) {
	cfg, err := Decode(v)
	if err != nil {
		return nil, "", err
	}
	if cfg == nil {
		cfg = &Config{}
	}
	if (cfg.Username == "") != (cfg.Password == "") {
		return nil, "", errors.New("etcd 认证需要同时配置 username 和 password")
	}
	requireTLS := cfg.Username != "" && !cfg.AllowInsecureAuth
	if requireTLS && len(cfg.Endpoints) == 0 {
		return nil, "", errors.New("etcd 认证需要配置 HTTPS endpoint")
	}
	for _, endpoint := range cfg.Endpoints {
		address := endpoint
		if !strings.Contains(address, "://") && !strings.HasPrefix(address, "//") &&
			!strings.HasPrefix(address, "unix:") && !strings.HasPrefix(address, "unixs:") {
			address = "//" + address // Parse a bare host:port as a URL authority.
		}
		u, err := url.Parse(address)
		if err != nil {
			return nil, "", errors.New("etcd endpoint 格式无效")
		}
		if u.User != nil {
			return nil, "", errors.New("etcd endpoint 不能包含认证信息，请使用 username 和 password")
		}
		if requireTLS && (u.Scheme != "https" || u.Hostname() == "") {
			return nil, "", errors.New("etcd 认证要求所有 endpoint 使用 HTTPS")
		}
	}
	return &etcdSource{cfg: *cfg}, cfg.Key, nil
}

type etcdSource struct {
	cfg    Config
	client *clientv3.Client
}

func (s *etcdSource) AdoptionKey() string { return s.cfg.Key }

// read keeps the key modification revision separate from the watch resume cursor.
func (s *etcdSource) read(ctx context.Context) (config.Snapshot, int64, error) {
	timeout := s.cfg.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	if s.client == nil {
		c, err := clientv3.New(clientv3.Config{Endpoints: s.cfg.Endpoints, DialTimeout: timeout, Username: s.cfg.Username, Password: s.cfg.Password})
		if err != nil {
			return config.Snapshot{}, 0, err
		}
		s.client = c
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := s.client.Get(ctx, s.cfg.Key)
	if err != nil {
		return config.Snapshot{}, 0, err
	}
	snapshot := config.Snapshot{ClusterID: strconv.FormatUint(resp.Header.ClusterId, 16), Missing: len(resp.Kvs) == 0}
	if !snapshot.Missing {
		snapshot.Data = resp.Kvs[0].Value
		snapshot.Revision = resp.Kvs[0].ModRevision
	}
	return snapshot, resp.Header.Revision, nil
}

func (s *etcdSource) LoadSnapshot(ctx context.Context) (config.Snapshot, error) {
	snapshot, _, err := s.read(ctx)
	return snapshot, err
}

func (s *etcdSource) Load(ctx context.Context) ([]byte, error) {
	snapshot, err := s.LoadSnapshot(ctx)
	if snapshot.Missing {
		return nil, fmt.Errorf("etcd 中未找到配置 key: %s", s.cfg.Key)
	}
	return snapshot.Data, err
}

func (s *etcdSource) Watch(ctx context.Context, apply func([]byte)) error {
	return s.WatchSnapshots(ctx, func(snapshot config.Snapshot) { apply(snapshot.Data) })
}

// WatchSnapshots resumes from the GET header to cover writes during setup.
func (s *etcdSource) WatchSnapshots(ctx context.Context, apply func(config.Snapshot)) error {
	snapshot, rev, err := s.read(ctx)
	if err != nil {
		return err
	}
	apply(snapshot)
	stream := s.client.Watch(clientv3.WithRequireLeader(ctx), s.cfg.Key, clientv3.WithRev(rev+1))
	for resp := range stream {
		if err := resp.Err(); err != nil {
			return err
		}
		for _, e := range resp.Events {
			event := config.Snapshot{
				ClusterID: strconv.FormatUint(resp.Header.ClusterId, 16),
				Revision:  e.Kv.ModRevision,
				Missing:   e.Type == clientv3.EventTypeDelete,
			}
			if !event.Missing {
				event.Data = e.Kv.Value
			}
			apply(event)
		}
	}
	return ctx.Err()
}

func (s *etcdSource) Close() error {
	if s.client == nil {
		return nil
	}
	return s.client.Close()
}
