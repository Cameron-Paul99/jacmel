package story

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Prober reads a video duration.
type Prober interface {
	DurationMS(ctx context.Context, path string) (int64, error)
}

// FFprobe reads duration with the ffprobe command.
type FFprobe struct{}

// DurationMS returns the video duration in milliseconds.
func (FFprobe) DurationMS(ctx context.Context, path string) (int64, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("%w: video duration could not be read", ErrInvalid)
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || seconds <= 0 {
		return 0, fmt.Errorf("%w: video duration could not be read", ErrInvalid)
	}
	ms := int64(seconds*1000 + 0.5)
	if ms <= 0 {
		return 0, fmt.Errorf("%w: video duration could not be read", ErrInvalid)
	}
	return ms, nil
}

// ProbeTimeout is how long duration probing may run.
const ProbeTimeout = 15 * time.Second
