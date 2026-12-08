package config

import (
	"context"
	"fmt"
	"sync"

	"github.com/spf13/viper"
)

// Source supplies complete YAML documents for one service. Load, Watch and Close
// are called serially on each instance.
type Source interface {
	Load(context.Context) ([]byte, error)
	// Watch synchronizes the current document, then delivers updates in order
	// until cancellation or disconnection. A missing or deleted document is
	// delivered as nil to restore local settings. The loader retries disconnections.
	Watch(context.Context, func([]byte)) error
	Close() error
}

// OpenSource builds a source from the config_center.<type> section and returns
// its location for diagnostics. Connection failures belong in Load or Watch
// so the service can fall back to its local YAML and recover later.
type OpenSource func(*viper.Viper) (Source, string, error)

var sources sync.Map

// Register associates a config_center.type with a factory, normally in the
// source package's init. Duplicate names and the reserved local mode are invalid.
func Register(name string, open OpenSource) {
	if name == "" || name == "static" || open == nil {
		panic(fmt.Sprintf("config: invalid source registration %q", name))
	}
	if _, loaded := sources.LoadOrStore(name, open); loaded {
		panic(fmt.Sprintf("config: source %q already registered", name))
	}
}

// Snapshot is a complete YAML document and its source identity. Revision refers
// to the key's last modification, or the delete event when observed directly.
// A missing key on a fresh read has no known modification revision.
type Snapshot struct {
	Data      []byte
	ClusterID string
	Revision  int64
	Missing   bool
}

// RevisionSource optionally supplies revision metadata for adoption reporting.
// LoadSnapshot returns Missing for a confirmed absence and an error for a failed read.
type RevisionSource interface {
	Source
	// AdoptionKey returns a public key identifier for the status file. Return an
	// empty string when the source cannot identify the key without exposing credentials.
	AdoptionKey() string
	LoadSnapshot(context.Context) (Snapshot, error)
	WatchSnapshots(context.Context, func(Snapshot)) error
}

func loadSnapshot(ctx context.Context, source Source) (Snapshot, error) {
	if s, ok := source.(RevisionSource); ok {
		return s.LoadSnapshot(ctx)
	}
	data, err := source.Load(ctx)
	return Snapshot{Data: data}, err
}

func watchSnapshots(ctx context.Context, source Source, apply func(Snapshot)) error {
	if s, ok := source.(RevisionSource); ok {
		return s.WatchSnapshots(ctx, apply)
	}
	return source.Watch(ctx, func(data []byte) {
		apply(Snapshot{Data: data, Missing: data == nil})
	})
}
