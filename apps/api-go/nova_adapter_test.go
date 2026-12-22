package main

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestDashboardInventoryCachesWithinTTL(t *testing.T) {
	dashboardInventoryCache.Invalidate("inventory")
	now := time.Unix(1_700_000_000, 0)
	loads := 0
	load := func() (map[string]any, error) {
		loads++
		return map[string]any{"images": int64(loads)}, nil
	}
	first, err := dashboardInventory(now, load)
	if err != nil || first["images"] != int64(1) {
		t.Fatalf("first load: %v %v", first, err)
	}
	// Mutating the returned map must not poison the cached entry.
	first["queued_deployments"] = int64(99)
	second, err := dashboardInventory(now.Add(time.Second), load)
	if err != nil || loads != 1 || second["images"] != int64(1) {
		t.Fatalf("cache hit expected: loads=%d %v %v", loads, second, err)
	}
	if _, leaked := second["queued_deployments"]; leaked {
		t.Fatal("per-request field leaked into cached inventory")
	}
	third, err := dashboardInventory(now.Add(dashboardInventoryTTL+time.Second), load)
	if err != nil || loads != 2 || third["images"] != int64(2) {
		t.Fatalf("expiry reload expected: loads=%d %v %v", loads, third, err)
	}
}

func TestDashboardInventoryDoesNotCacheErrors(t *testing.T) {
	dashboardInventoryCache.Invalidate("inventory")
	now := time.Unix(1_700_100_000, 0)
	if _, err := dashboardInventory(now, func() (map[string]any, error) {
		return nil, errors.New("db down")
	}); err == nil {
		t.Fatal("expected load error")
	}
	got, err := dashboardInventory(now, func() (map[string]any, error) {
		return map[string]any{"hosts": int64(3)}, nil
	})
	if err != nil || got["hosts"] != int64(3) {
		t.Fatalf("error must not be cached: %v %v", got, err)
	}
}

func TestNovaEngineStatsReal(t *testing.T) {
	stats := novaEngineStats()
	if stats["version"] != "0.2.2" || stats["native"] != "go" {
		t.Fatalf("unexpected engine stats: %v", stats)
	}
}

func BenchmarkDashboardInventoryCacheHit(b *testing.B) {
	now := time.Unix(1_700_200_000, 0)
	load := func() (map[string]any, error) {
		return map[string]any{"images": int64(1), "hosts": int64(2)}, nil
	}
	if _, err := dashboardInventory(now, load); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := dashboardInventory(now, load); err != nil {
			b.Fatal(err)
		}
	}
}

func TestNovaLogRedactionScrubsSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, novaLogHandlerOptions()))
	logger.Error("enroll failed", "error", "POST https://host/api/agents/enroll token=supersecrettoken123 Authorization: Bearer abcdefghijklmnop", "host", "PC-01")
	out := buf.String()
	if strings.Contains(out, "supersecrettoken123") || strings.Contains(out, "abcdefghijklmnop") {
		t.Fatalf("secret leaked into log line: %s", out)
	}
	if !strings.Contains(out, "PC-01") || !strings.Contains(out, "enroll failed") {
		t.Fatalf("non-secret fields must survive redaction: %s", out)
	}
}
