package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDockerStartupConcurrencyConfig(t *testing.T) {
	if got := Default().DockerMaxConcurrentStarts; got != 4 {
		t.Fatalf("default startup concurrency = %d, want 4", got)
	}
	for _, value := range []string{"0", "-1"} {
		t.Run("json_"+value, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(`{"docker_max_concurrent_starts":`+value+`}`), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "docker_max_concurrent_starts") {
				t.Fatalf("invalid startup concurrency accepted: %v", err)
			}
		})
	}
	for _, value := range []string{"0", "-1", "invalid"} {
		t.Run("env_"+value, func(t *testing.T) {
			t.Setenv("BOBOCLOUD_DOCKER_MAX_CONCURRENT_STARTS", value)
			if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "docker_max_concurrent_starts") {
				t.Fatalf("invalid startup concurrency environment accepted: %v", err)
			}
		})
	}
}

func TestDockerStartupConcurrencyIgnoresRetiredTotalCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"docker_max_containers":1,"docker_max_concurrent_starts":7}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOBOCLOUD_MAX_CONTAINERS", "1")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DockerMaxConcurrentStarts != 7 {
		t.Fatalf("startup concurrency = %d, want 7", cfg.DockerMaxConcurrentStarts)
	}
	t.Setenv("BOBOCLOUD_DOCKER_MAX_CONCURRENT_STARTS", "2")
	cfg, err = Load(path)
	if err != nil || cfg.DockerMaxConcurrentStarts != 2 {
		t.Fatalf("environment startup concurrency override failed: cfg=%+v err=%v", cfg, err)
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "docker_max_containers") || !strings.Contains(string(data), `"docker_max_concurrent_starts":2`) {
		t.Fatalf("configuration serializes an obsolete container cap: %s", data)
	}
}

func TestDockerPoolReplenishIntervalDefaultsToPositiveDuration(t *testing.T) {
	cfg := Default()
	if cfg.DockerPoolReplenishInterval <= 0 {
		t.Fatalf("replenish interval = %d, want a positive value", cfg.DockerPoolReplenishInterval)
	}
	if got := cfg.PoolReplenishDuration(); got != time.Duration(cfg.DockerPoolReplenishInterval)*time.Second {
		t.Fatalf("replenish duration = %v", got)
	}
}

func TestDockerPoolReplenishIntervalRejectsNonPositiveValues(t *testing.T) {
	for _, value := range []string{"0", "-1"} {
		t.Run(value, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			body := []byte(`{"docker_pool_replenish_interval_seconds":` + value + `}`)
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path)
			if err == nil || !strings.Contains(err.Error(), "docker_pool_replenish_interval_seconds") {
				t.Fatalf("invalid replenish interval %s was accepted: %v", value, err)
			}
		})
	}
}
