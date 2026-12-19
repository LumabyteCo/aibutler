package instance

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CheckHealth verifies that baseURL answers /healthz with 200 and, when
// instanceID is non-empty, that the response identifies this exact instance
// via X-Aibutler-Instance.
func CheckHealth(ctx context.Context, baseURL, instanceID string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("instance: health request: %w", err)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("instance: health: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("instance: health status %d", resp.StatusCode)
	}
	if instanceID != "" {
		got := resp.Header.Get(InstanceHeader)
		if got != instanceID {
			return fmt.Errorf("instance: health identity mismatch")
		}
	}
	return nil
}

// WaitForHealth polls CheckHealth until it succeeds, the context is done, or
// timeout elapses.
func WaitForHealth(ctx context.Context, baseURL, instanceID string, timeout, interval time.Duration) error {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			if lastErr != nil {
				return fmt.Errorf("instance: health wait timed out: %w", lastErr)
			}
			return fmt.Errorf("instance: health wait timed out")
		}
		perTry := 1500 * time.Millisecond
		if remaining < perTry {
			perTry = remaining
		}
		if err := CheckHealth(ctx, baseURL, instanceID, perTry); err == nil {
			return nil
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}
