package replaywire

import (
	"math"
	"unicode/utf8"
)

const (
	// Chunks from before 2020 come from a device with an unset clock.
	minTimestampMs = 1_577_836_800_000
	// The Android SDK closes a chunk after 30 s; allow generous slack.
	maxChunkSpanMs = 60 * 60 * 1000
	// Records may sit slightly outside the header's span after rounding.
	recordSlackMs = 1000
	maxCoordinate = 100_000
	maxPxPerDp    = 50
	// Screens and frame references kept per chunk in the replay index.
	MaxIndexedScreens = 50
)

// Validate checks the semantic rules of the replay contract.
func (c *Chunk) Validate() error {
	switch {
	case c.SchemaVersion != SchemaVersion:
		return errorf("schema_version must be %d", SchemaVersion)
	case !IsUUIDv7(c.SessionID):
		return errorf("session_id must be a UUIDv7")
	case !IsUUID(c.AnonymousID):
		return errorf("anonymous_id must be a UUID")
	case utf8.RuneCountInString(c.UserID) > MaxStringChars:
		return errorf("user_id is longer than %d characters", MaxStringChars)
	case c.ChunkIndex > MaxChunkIndex:
		return errorf("chunk_index is above %d", MaxChunkIndex)
	case c.StartedAtMs < minTimestampMs:
		return errorf("started_at_ms is before 2020")
	case c.EndedAtMs < c.StartedAtMs:
		return errorf("ended_at_ms is before started_at_ms")
	case c.EndedAtMs-c.StartedAtMs > maxChunkSpanMs:
		return errorf("chunk spans more than one hour")
	case len(c.Records) == 0:
		return errorf("chunk has no records")
	}
	for _, value := range []string{c.Context.AppVersion, c.Context.AppBuild, c.Context.OSName, c.Context.OSVersion,
		c.Context.DeviceModel, c.Context.SDKName, c.Context.SDKVersion} {
		if utf8.RuneCountInString(value) > MaxStringChars {
			return errorf("context value is longer than %d characters", MaxStringChars)
		}
	}
	for index := range c.Records {
		if err := c.validateRecord(index); err != nil {
			return err
		}
	}
	return nil
}

func (c *Chunk) validateRecord(index int) error {
	r := &c.Records[index]
	if r.TMs < c.StartedAtMs-recordSlackMs || r.TMs > c.EndedAtMs+recordSlackMs {
		return errorf("record %d t_ms is outside the chunk's time span", index)
	}
	switch r.Kind {
	case KindFrame:
		return validateFrame(index, r.Frame)
	case KindTouch:
		if !coordinate(r.Touch.XDp) || !coordinate(r.Touch.YDp) {
			return errorf("record %d touch position is not a finite dp value", index)
		}
	case KindScreen:
		if utf8.RuneCountInString(r.Screen.Name) > MaxStringChars {
			return errorf("record %d screen name is longer than %d characters", index, MaxStringChars)
		}
	case KindEvent:
		for _, value := range []string{r.Event.EventID, r.Event.Name, r.Event.Type} {
			if utf8.RuneCountInString(value) > MaxStringChars {
				return errorf("record %d event marker value is longer than %d characters", index, MaxStringChars)
			}
		}
	case KindViewport:
		v := r.Viewport
		if !size(v.WidthDp) || !size(v.HeightDp) {
			return errorf("record %d viewport size is not a finite dp value", index)
		}
	}
	return nil
}

// validateFrame enforces the secure-window rule: an empty image must have
// IMAGE_FORMAT_UNSPECIFIED, and an image must name its format.
func validateFrame(index int, f *Frame) error {
	if len(f.Image) == 0 {
		if f.Format != ImageFormatUnspecified {
			return errorf("record %d frame has a format but no image", index)
		}
		return nil
	}
	switch {
	case f.Format == ImageFormatUnspecified:
		return errorf("record %d frame image has no format", index)
	case f.WidthPx == 0 || f.HeightPx == 0 || f.WidthPx > MaxImageSide || f.HeightPx > MaxImageSide:
		return errorf("record %d frame size must be 1 to %d pixels per side", index, MaxImageSide)
	case !(f.PxPerDp > 0 && f.PxPerDp <= maxPxPerDp):
		return errorf("record %d frame px_per_dp must be above 0 and at most %d", index, maxPxPerDp)
	}
	return nil
}

func coordinate(v float32) bool {
	return !math.IsNaN(float64(v)) && v >= -maxCoordinate && v <= maxCoordinate
}

func size(v float32) bool {
	return !math.IsNaN(float64(v)) && v >= 0 && v <= maxCoordinate
}

// Summary is what the replay index stores about a chunk.
type Summary struct {
	Records      int
	Frames       int
	SecureFrames int
	Touches      int
	Events       int
	// Screens lists screen names in the order they first appear.
	Screens []string
	// FrameScreens[i] was showing in the frame at record FrameRecords[i]: the
	// last captured frame of that screen in this chunk. Frames before the
	// chunk's first screen change are not attributed.
	FrameScreens []string
	FrameRecords []uint32
}

// Summarize counts records and maps screens to representative frames.
func (c *Chunk) Summarize() Summary {
	s := Summary{Records: len(c.Records)}
	frameIndex := map[string]int{}
	current, known := "", false
	for index := range c.Records {
		r := &c.Records[index]
		switch r.Kind {
		case KindFrame:
			if r.Frame.Secure() {
				s.SecureFrames++
				continue
			}
			s.Frames++
			if !known || current == "" {
				continue
			}
			if at, ok := frameIndex[current]; ok {
				s.FrameRecords[at] = uint32(index)
			} else if len(s.FrameScreens) < MaxIndexedScreens {
				frameIndex[current] = len(s.FrameScreens)
				s.FrameScreens = append(s.FrameScreens, current)
				s.FrameRecords = append(s.FrameRecords, uint32(index))
			}
		case KindTouch:
			s.Touches++
		case KindEvent:
			s.Events++
		case KindScreen:
			current, known = r.Screen.Name, true
			if current != "" && len(s.Screens) < MaxIndexedScreens && !contains(s.Screens, current) {
				s.Screens = append(s.Screens, current)
			}
		}
	}
	return s
}

func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

// IsUUID accepts the canonical 8-4-4-4-12 hexadecimal form in either case.
func IsUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i := range len(value) {
		c := value[i]
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

// IsUUIDv7 additionally requires version 7 and the RFC 9562 variant.
func IsUUIDv7(value string) bool {
	if !IsUUID(value) || value[14] != '7' {
		return false
	}
	switch value[19] {
	case '8', '9', 'a', 'b', 'A', 'B':
		return true
	}
	return false
}
