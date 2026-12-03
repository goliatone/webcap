//go:build unix

package llms

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCodexCLIProviderCancelsDescendants(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		want    error
	}{
		{"timeout", 1500 * time.Millisecond, context.DeadlineExceeded},
		{"cancellation", 0, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ready := filepath.Join(dir, "ready")
			marker := filepath.Join(dir, "survived")
			t.Setenv("WEBCAP_TEST_CODEX_READY", ready)
			t.Setenv("WEBCAP_TEST_CODEX_MARKER", marker)
			fake := writeFakeCodex(t, dir, `#!/bin/sh
(sleep 2; printf survived > "$WEBCAP_TEST_CODEX_MARKER") >/dev/null 2>&1 &
printf ready > "$WEBCAP_TEST_CODEX_READY"
wait
`)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() {
				provider := NewCodexCLIProvider(CodexCLIOptions{CommandPath: fake})
				_, err := provider.CompareImages(ctx, Request{Timeout: tc.timeout, Images: []Image{{Path: "current.png"}}})
				result <- err
			}()
			started := waitForCodexChild(t, ready)
			if tc.timeout == 0 {
				cancel()
			}
			select {
			case err := <-result:
				if !errors.Is(err, tc.want) {
					t.Fatalf("want %v, got %v", tc.want, err)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("Codex command did not return")
			}
			time.Sleep(time.Until(started.Add(2200 * time.Millisecond)))
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("descendant survived cancellation: %v", err)
			}
		})
	}
}

func waitForCodexChild(t *testing.T, path string) time.Time {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if info, err := os.Stat(path); err == nil {
			return info.ModTime()
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("fake Codex did not start the descendant")
	return time.Time{}
}
