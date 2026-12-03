package config

import (
	"context"
	"fmt"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

type source interface {
	read(context.Context) ([]byte, int64, error)
	follow(context.Context, int64, func([]byte))
	close() error
}

type etcdSource struct {
	cfg    EtcdConfig
	client *clientv3.Client
}

// read returns the revision of the snapshot, including when the key is absent.
func (s *etcdSource) read(ctx context.Context) ([]byte, int64, error) {
	timeout := s.cfg.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	if s.client == nil {
		c, err := clientv3.New(clientv3.Config{Endpoints: s.cfg.Endpoints, DialTimeout: timeout, Username: s.cfg.Username, Password: s.cfg.Password})
		if err != nil {
			return nil, 0, err
		}
		s.client = c
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	resp, err := s.client.Get(ctx, s.cfg.Key)
	if err != nil {
		return nil, 0, err
	}
	if len(resp.Kvs) == 0 {
		return nil, resp.Header.Revision, fmt.Errorf("etcd 中未找到配置 key: %s", s.cfg.Key)
	}
	return resp.Kvs[0].Value, resp.Header.Revision, nil
}

// follow starts at the revision after the read so writes during startup cannot be missed.
func (s *etcdSource) follow(ctx context.Context, rev int64, apply func([]byte)) {
	stream := s.client.Watch(ctx, s.cfg.Key, clientv3.WithRev(rev+1), clientv3.WithFilterDelete())
	for resp := range stream {
		if err := resp.Err(); err != nil {
			return
		}
		for _, e := range resp.Events {
			apply(e.Kv.Value)
		}
	}
}

func (s *etcdSource) close() error {
	if s.client == nil {
		return nil
	}
	return s.client.Close()
}
