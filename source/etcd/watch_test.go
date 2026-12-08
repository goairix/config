package etcd

import (
	"context"
	"reflect"
	"testing"

	"github.com/goairix/config"
	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
	"google.golang.org/grpc/metadata"
)

type leaderProbe struct {
	clientv3.KV
	clientv3.Watcher
	metadata metadata.MD
	kv       *mvccpb.KeyValue
	rev      int64
	events   []*clientv3.Event
}

func (p *leaderProbe) Get(context.Context, string, ...clientv3.OpOption) (*clientv3.GetResponse, error) {
	resp := &clientv3.GetResponse{Header: &pb.ResponseHeader{Revision: 42, ClusterId: 255}}
	if p.kv != nil {
		resp.Kvs = []*mvccpb.KeyValue{p.kv}
	}
	return resp, nil
}

func (p *leaderProbe) Watch(ctx context.Context, key string, opts ...clientv3.OpOption) clientv3.WatchChan {
	p.metadata, _ = metadata.FromOutgoingContext(ctx)
	p.rev = clientv3.OpGet(key, opts...).Rev()
	stream := make(chan clientv3.WatchResponse, 1)
	stream <- clientv3.WatchResponse{Header: pb.ResponseHeader{Revision: 50, ClusterId: 255}, Events: p.events}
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

func TestKeyRevisionDistinctFromResumeCursor(t *testing.T) {
	p := &leaderProbe{
		kv: &mvccpb.KeyValue{Value: []byte("port: 1"), ModRevision: 37},
		events: []*clientv3.Event{
			{Type: clientv3.EventTypeDelete, Kv: &mvccpb.KeyValue{ModRevision: 45}},
			{Type: clientv3.EventTypePut, Kv: &mvccpb.KeyValue{ModRevision: 48}},
		},
	}
	s := &etcdSource{client: &clientv3.Client{KV: p, Watcher: p}}
	initial := config.Snapshot{ClusterID: "ff", Data: []byte("port: 1"), Revision: 37}
	got, err := s.LoadSnapshot(t.Context())
	if err != nil || !reflect.DeepEqual(got, initial) {
		t.Fatalf("initial = %+v, %v", got, err)
	}
	var updates []config.Snapshot
	if err := s.WatchSnapshots(t.Context(), func(s config.Snapshot) { updates = append(updates, s) }); err != nil {
		t.Fatal(err)
	}
	want := []config.Snapshot{initial,
		{ClusterID: "ff", Revision: 45, Missing: true}, {ClusterID: "ff", Revision: 48},
	}
	if !reflect.DeepEqual(updates, want) || p.rev != 43 {
		t.Fatalf("updates = %+v, watch cursor = %d", updates, p.rev)
	}
	p.kv = nil
	got, err = s.LoadSnapshot(t.Context())
	if err != nil || !got.Missing || got.Revision != 0 || got.ClusterID != "ff" {
		t.Fatalf("missing key = %+v, %v", got, err)
	}
	if _, err = s.Load(t.Context()); err == nil {
		t.Fatal("legacy missing-key load succeeded")
	}
}
