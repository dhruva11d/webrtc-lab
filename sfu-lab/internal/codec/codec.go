package codec

import (
	"strings"

	"sfu-lab/internal/h264"
	"sfu-lab/internal/vp8"
)

func Keyframe(mime string) func([]byte) bool {
	switch strings.ToLower(mime) {
	case "video/vp8":
		return vp8.IsKeyframe
	case "video/h264":
		return h264.IsKeyframeStart
	}
	return nil
}

func Same(a, b string) bool { return strings.EqualFold(a, b) }
