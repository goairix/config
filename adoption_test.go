package config

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

type revisionFixture struct {
	testSource
	initial Snapshot
	loadErr error
	updates chan Snapshot
	synced  chan struct{}
}

func (s *revisionFixture) AdoptionKey() string { return "/public/key" }

func (s *revisionFixture) LoadSnapshot(context.Context) (Snapshot, error) {
	return s.initial, s.loadErr
}

func (s *revisionFixture) WatchSnapshots(ctx context.Context, apply func(Snapshot)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case update := <-s.updates:
			apply(update)
			s.synced <- struct{}{}
		}
	}
}

func checkReport(t *testing.T, path string, want Adoption) {
	t.Helper()
	want.PID = os.Getpid()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got Adoption
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil || len(fields) != 8 || fields["pid"] != float64(os.Getpid()) || json.Unmarshal(data, &got) != nil || got != want {
		t.Fatalf("report %s, want %+v", data, want)
	}
}

func TestAdoptionFollowsRunningService(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	t.Setenv("GOAIRIX_CONFIG_STATUS_FILE", path)
	t.Setenv("CONFIG_CENTER_TYPE", t.Name())
	doc := func(cluster string, rev int64, yaml string) Snapshot {
		return Snapshot{Data: []byte(yaml), ClusterID: cluster, Revision: rev}
	}
	s := &revisionFixture{initial: doc("af", 10, "port: 2"), updates: make(chan Snapshot), synced: make(chan struct{})}
	registerTestSource(t, s)
	r, err := Load(writeConfig(t, "port: 1"), decodeService)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Config.Port != 2 {
		t.Fatal(r.Config.Port)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reported before service activation")
	}
	calls := 0
	var pending []string
	var applyErr error
	if err := r.WatchApplied(t.Context(), func(*serviceSettings) ([]string, error) {
		calls++
		return pending, applyErr
	}); err != nil {
		t.Fatal(err)
	}
	verify := func(cluster string, observed, applied int64, state string, wantCalls int) {
		t.Helper()
		checkReport(t, path, Adoption{Schema: 1, Source: t.Name(), Key: "/public/key", ClusterID: cluster, ObservedRevision: observed, AppliedRevision: applied, State: state})
		if calls != wantCalls {
			t.Fatalf("revision %d: %d callbacks, want %d", observed, calls, wantCalls)
		}
	}
	update := func(update Snapshot) {
		s.updates <- update
		<-s.synced
	}

	verify("af", 10, 10, "applied", 0)
	update(doc("af", 13, "port: 2 # same effective configuration"))
	verify("af", 13, 13, "applied", 0)
	update(doc("af", 14, "port: ["))
	verify("af", 14, 13, "rejected", 0)
	update(doc("af", 15, "port: invalid"))
	verify("af", 15, 13, "rejected", 0)
	applyErr = errors.New("sensitive details")
	update(doc("af", 16, "port: 3"))
	verify("af", 16, 13, "rejected", 1)
	applyErr, pending = nil, []string{"private-field"}
	update(doc("af", 16, "port: 3"))
	verify("af", 16, 13, "restart_required", 2)
	update(doc("af", 17, "port: 3"))
	verify("af", 17, 13, "restart_required", 3)
	update(doc("be", 2, "port: invalid"))
	verify("be", 2, 0, "rejected", 3)
	pending = nil
	update(doc("be", 3, "port: 2"))
	verify("be", 3, 3, "applied", 4)
	update(Snapshot{ClusterID: "be", Revision: 4, Missing: true})
	verify("be", 4, 0, "local", 5)
	update(Snapshot{ClusterID: "be", Missing: true})
	verify("be", 0, 0, "local", 5)
	update(doc("be", 6, "port: 1"))
	verify("be", 6, 6, "applied", 5)
}

func TestInitialAdoptionFallback(t *testing.T) {
	for _, tc := range []struct {
		name  string
		snap  Snapshot
		err   error
		state string
	}{
		{"unavailable", Snapshot{}, errors.New("disconnected"), "local"},
		{"missing", Snapshot{ClusterID: "a", Missing: true}, nil, "local"},
		{"invalid-yaml", Snapshot{ClusterID: "a", Revision: 3, Data: []byte("port: [")}, nil, "rejected"},
		{"invalid-shape", Snapshot{ClusterID: "a", Revision: 4, Data: []byte("port: {value: 123}")}, nil, "rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "status.json")
			t.Setenv("GOAIRIX_CONFIG_STATUS_FILE", path)
			t.Setenv("CONFIG_CENTER_TYPE", t.Name())
			registerTestSource(t, &revisionFixture{initial: tc.snap, loadErr: tc.err})
			r, err := Load(writeConfig(t, "port: 123"), decodeService)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if r.Config.Port != 123 || r.Source != "local" {
				t.Fatalf("fallback: %+v from %s", r.Config, r.Source)
			}
			if err := r.WatchApplied(t.Context(), func(*serviceSettings) ([]string, error) { return nil, nil }); err != nil {
				t.Fatal(err)
			}
			checkReport(t, path, Adoption{Schema: 1, Source: t.Name(), Key: "/public/key", ClusterID: tc.snap.ClusterID, ObservedRevision: tc.snap.Revision, State: tc.state})
		})
	}
}

func TestLegacySourceDiagnosticLocationStaysOutsideReceipt(t *testing.T) {
	const signedURL = "https://host.example/config?signature=test-credential"
	Register(t.Name(), func(*viper.Viper) (Source, string, error) {
		return &testSource{}, signedURL, nil
	})
	t.Cleanup(func() { sources.Delete(t.Name()) })
	path := filepath.Join(t.TempDir(), "status.json")
	t.Setenv("GOAIRIX_CONFIG_STATUS_FILE", path)
	t.Setenv("CONFIG_CENTER_TYPE", t.Name())
	r, err := Load(writeConfig(t, "port: 123"), decodeService)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.WatchApplied(t.Context(), func(*serviceSettings) ([]string, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "test-credential") {
		t.Fatal("receipt exposed the source's signed diagnostic URL")
	}
}

func TestLocalAdoptionAndReportFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	t.Setenv("CONFIG_CENTER_TYPE", "static")
	r, err := Load(writeConfig(t, "port: 1"), decodeService)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, file := range []string{filepath.Join(path, "missing", "status"), path} {
		t.Setenv("GOAIRIX_CONFIG_STATUS_FILE", file)
		if err := r.WatchApplied(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
	}
	checkReport(t, path, Adoption{Schema: 1, Source: "local", State: "local"})
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0644 {
		t.Fatalf("host reader permissions: %v, %v", info, err)
	}
}
