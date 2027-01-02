package story

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"time"
)

// Prober reads a video duration.
type Prober interface {
	DurationMS(ctx context.Context, path string) (int64, error)
}

// FFprobe reads duration with the ffprobe command.
type FFprobe struct{}

type probeOutput struct {
	Streams []struct {
		CodecType   string `json:"codec_type"`
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

// DurationMS returns the video duration in milliseconds.
func (FFprobe) DurationMS(ctx context.Context, path string) (int64, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-show_entries", "stream=codec_type:stream_disposition=attached_pic",
		"-of", "json",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, exec.ErrNotFound) {
			return 0, ErrProbeUnavailable
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return 0, fmt.Errorf("%w: video duration could not be read", ErrInvalid)
		}
		return 0, ErrProbeUnavailable
	}

	var probed probeOutput
	if err := json.Unmarshal(out, &probed); err != nil {
		return 0, fmt.Errorf("%w: video duration could not be read", ErrInvalid)
	}
	hasVideo := false
	for _, stream := range probed.Streams {
		if stream.CodecType == "video" && stream.Disposition.AttachedPic == 0 {
			hasVideo = true
			break
		}
	}
	if !hasVideo {
		return 0, fmt.Errorf("%w: file does not contain a video stream", ErrInvalid)
	}

	seconds, err := strconv.ParseFloat(probed.Format.Duration, 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return 0, fmt.Errorf("%w: video duration could not be read", ErrInvalid)
	}
	millis := seconds * 1000
	if millis > float64(math.MaxInt64) {
		return 0, fmt.Errorf("%w: video duration could not be read", ErrInvalid)
	}
	ms := int64(millis + 0.5)
	if ms <= 0 {
		return 0, fmt.Errorf("%w: video duration could not be read", ErrInvalid)
	}
	return ms, nil
}

// ProbeTimeout is how long duration probing may run.
const ProbeTimeout = 15 * time.Second
