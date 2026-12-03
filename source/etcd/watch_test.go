package etcd

import (
	"context"
	"testing"

	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc/metadata"
)

type leaderProbe struct {
	clientv3.KV
	clientv3.Watcher
	metadata metadata.MD
}

func (*leaderProbe) Get(context.Context, string, ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	return &clientv3.GetResponse{Header: &pb.ResponseHeader{Revision: 42}}, nil
}

func (p *leaderProbe) Watch(ctx context.Context, _ string, _ ...clientv3.OpOption) clientv3.WatchChan {
	p.metadata, _ = metadata.FromOutgoingContext(ctx)
	stream := make(chan clientv3.WatchResponse)
	close(stream)
	return stream
}

func TestWatchRequiresLeader(t *testing.T) {
	p := &leaderProbe{}
	s := &etcdSource{client: &clientv3.Client{KV: p, Watcher: p}}
	if err := s.Watch(t.Context(), func([]byte) {}); err != nil {
		t.Fatal(err)
	}
	values := p.metadata.Get(rpctypes.MetadataRequireLeaderKey)
	if len(values) != 1 || values[0] != rpctypes.MetadataHasLeader {
		t.Fatal("watch did not require a leader")
	}
}
