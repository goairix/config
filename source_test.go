package config

import (
	"strings"
	"testing"
)

func TestMissingSource(t *testing.T) {
	t.Setenv("CONFIG_CENTER_TYPE", "unregistered")
	_, err := Load(writeConfig(t, "name: local"), decodeService)
	if err == nil || !strings.Contains(err.Error(), "unregistered") {
		t.Fatalf("expected an error naming the missing source, got %v", err)
	}
}
