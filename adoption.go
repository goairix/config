package config

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
)

// Adoption describes the active process's response to its most recent configuration.
// Revisions belong to one source, key and cluster. Zero denotes no known revision.
type Adoption struct {
	Schema           int    `json:"schema"`
	PID              int    `json:"pid"`
	Source           string `json:"source"`
	Key              string `json:"key"`
	ClusterID        string `json:"cluster_id"`
	ObservedRevision int64  `json:"observed_revision"`
	AppliedRevision  int64  `json:"applied_revision"`
	State            string `json:"state"`
}

func (a *Adoption) observe(s Snapshot, state string) {
	if a.ClusterID != s.ClusterID {
		a.AppliedRevision = 0
	}
	a.ClusterID = s.ClusterID
	a.ObservedRevision = s.Revision
	a.State = state
	switch state {
	case "applied":
		a.AppliedRevision = s.Revision
	case "local":
		a.AppliedRevision = 0
	}
}

func (a Adoption) report() {
	if path := os.Getenv("GOAIRIX_CONFIG_STATUS_FILE"); path != "" {
		if err := a.write(path); err != nil {
			slog.Warn("写入配置采纳状态失败", "error", err)
		}
	}
}

func (a Adoption) write(path string) error {
	a.PID = os.Getpid()
	f, err := os.CreateTemp(filepath.Dir(path), ".config-status-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(a); err != nil {
		_ = f.Close()
		return err
	}
	// The host CLI may read this metadata under a different UID.
	if err := f.Chmod(0644); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
