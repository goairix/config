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
