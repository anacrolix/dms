package transcode

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestStreamArgs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stream map[string]any
		want   []string
	}{
		{
			// ffprobe.Run decodes numbers as json.Number.
			name:   "video",
			stream: map[string]any{"index": json.Number("0"), "codec_type": "video"},
			want:   []string{"-target", "pal-dvd", "-map", "0:0"},
		},
		{
			name:   "audio is copied",
			stream: map[string]any{"index": json.Number("1"), "codec_type": "audio", "codec_name": "aac"},
			want:   []string{"-acodec", "copy", "-map", "0:1"},
		},
		{
			name:   "dca audio becomes ac3",
			stream: map[string]any{"index": json.Number("2"), "codec_type": "audio", "codec_name": "dca"},
			want:   []string{"-acodec", "ac3", "-ab", "224k", "-ac", "2", "-map", "0:2"},
		},
		{
			name:   "subtitle",
			stream: map[string]any{"index": json.Number("3"), "codec_type": "subtitle"},
			want:   []string{"-scodec", "copy", "-map", "0:3"},
		},
		{
			// JSON decoded without UseNumber gives float64.
			name:   "float64 index",
			stream: map[string]any{"index": float64(1), "codec_type": "audio", "codec_name": "aac"},
			want:   []string{"-acodec", "copy", "-map", "0:1"},
		},
		{
			name:   "other stream types are left out",
			stream: map[string]any{"index": json.Number("4"), "codec_type": "data"},
			want:   nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := streamArgs(tc.stream)
			if err != nil {
				t.Fatalf("streamArgs() error: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("streamArgs() = %q, want %q", got, tc.want)
			}
		})
	}
}

// An ffmpeg command without the stream's -map would drop the stream or pick
// streams on its own, so an index that cannot be read is an error.
func TestStreamArgsUnreadableIndex(t *testing.T) {
	for name, stream := range map[string]map[string]any{
		"missing": {"codec_type": "video"},
		"string":  {"index": "0", "codec_type": "video"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := streamArgs(stream)
			if err == nil {
				t.Fatalf("streamArgs() = %q, want an error", got)
			}
		})
	}
}
