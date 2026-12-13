package desktop

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// TestCaptureToTempPNGPassesDeadlineToCommand is the regression test for the
// screenshot timeout never reaching the capture process: captureToTempPNG
// built execCtx with the configured timeout but the per-OS builders closed
// over the parent ctx, so a hung screencapture/grim/powershell was never
// killed by c.timeout. The builder now receives the deadline context.
func TestCaptureToTempPNGPassesDeadlineToCommand(t *testing.T) {
	c := NewController()
	c.SetTimeout(1500 * time.Millisecond)

	var (
		deadline    time.Time
		hadDeadline bool
	)
	data, err := c.captureToTempPNG(context.Background(), "test.capture",
		func(ctx context.Context, path string) *exec.Cmd {
			deadline, hadDeadline = ctx.Deadline()
			// Write a byte so the read-back succeeds without needing a
			// real screenshot tool or screen-recording permission.
			return exec.Command("/bin/sh", "-c", `printf x > "$1"`, "sh", path)
		}, "")
	if err != nil {
		t.Fatalf("captureToTempPNG: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("expected the capture bytes written by the fake command")
	}
	if !hadDeadline {
		t.Fatal("the capture command got a context with NO deadline — the configured timeout could never kill it")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 || remaining > 2*time.Second {
		t.Errorf("deadline is %v away, want roughly the configured 1.5s timeout", remaining)
	}
}
