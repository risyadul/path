// Package replaywire decodes and validates spec/replay/v1/replay.proto
// ReplayChunk messages without generated code. Field numbers mirror the
// .proto file; unknown fields are skipped so newer SDKs stay compatible.
package replaywire

import (
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protowire"
)

// Limits from the replay contract.
const (
	SchemaVersion  = 1
	MaxChunkBytes  = 1 << 20
	MaxRecords     = 10_000
	MaxImageBytes  = 512 << 10
	MaxChunkIndex  = 1_000_000
	MaxStringChars = 255
	MaxImageSide   = 8192
)

// ImageFormat mirrors the ImageFormat enum.
type ImageFormat int32

const (
	ImageFormatUnspecified ImageFormat = 0
	ImageFormatWebP        ImageFormat = 1
	ImageFormatJPEG        ImageFormat = 2
)

// Kind names the oneof member a record carries.
type Kind uint8

const (
	KindUnknown Kind = iota
	KindFrame
	KindTouch
	KindScreen
	KindEvent
	KindViewport
)

type Chunk struct {
	SchemaVersion uint32
	SessionID     string
	AnonymousID   string
	UserID        string
	ChunkIndex    uint64
	StartedAtMs   int64
	EndedAtMs     int64
	Context       Context
	Records       []Record
}

type Context struct {
	AppVersion  string
	AppBuild    string
	OSName      string
	OSVersion   string
	DeviceModel string
	SDKName     string
	SDKVersion  string
}

// Record holds one timeline entry. Exactly the member named by Kind is set;
// KindUnknown is a oneof member this decoder does not know.
type Record struct {
	TMs      int64
	Kind     Kind
	Frame    *Frame
	Touch    Touch
	Screen   *ScreenChange
	Event    *EventMarker
	Viewport *Viewport
}

// Frame is a masked screenshot. Image aliases the decoded input buffer.
type Frame struct {
	Image    []byte
	Format   ImageFormat
	WidthPx  uint32
	HeightPx uint32
	PxPerDp  float32
}

// Secure reports a placeholder for a window the SDK must not capture.
func (f *Frame) Secure() bool { return len(f.Image) == 0 && f.Format == ImageFormatUnspecified }

type Touch struct {
	Phase     int32
	XDp       float32
	YDp       float32
	PointerID uint32
}

type ScreenChange struct {
	Name string
	Seq  uint64
}

type EventMarker struct {
	EventID string
	Name    string
	Type    string
}

type Viewport struct {
	WidthDp     float32
	HeightDp    float32
	Orientation uint32
}

// DecodeError describes malformed or out-of-contract input.
type DecodeError struct{ msg string }

func (e *DecodeError) Error() string { return "replay chunk: " + e.msg }

func errorf(format string, args ...any) error {
	return &DecodeError{msg: fmt.Sprintf(format, args...)}
}

// IsDecodeError reports whether err came from malformed input.
func IsDecodeError(err error) bool {
	var target *DecodeError
	return errors.As(err, &target)
}

// Decode parses a ReplayChunk. It enforces the size limits while decoding so
// hostile input cannot make it allocate more than the input size suggests,
// but leaves semantic checks to Validate.
func Decode(data []byte) (*Chunk, error) {
	if len(data) > MaxChunkBytes {
		return nil, errorf("larger than %d bytes", MaxChunkBytes)
	}
	chunk := &Chunk{}
	err := fields(data, func(num protowire.Number, typ protowire.Type, value []byte, scalar uint64) error {
		var err error
		switch num {
		case 1:
			chunk.SchemaVersion, err = uint32Field(typ, scalar, "schema_version")
		case 2:
			chunk.SessionID, err = stringField(typ, value, "session_id")
		case 3:
			chunk.AnonymousID, err = stringField(typ, value, "anonymous_id")
		case 4:
			chunk.UserID, err = stringField(typ, value, "user_id")
		case 5:
			chunk.ChunkIndex, err = varintField(typ, scalar, "chunk_index")
		case 6:
			chunk.StartedAtMs, err = int64Field(typ, scalar, "started_at_ms")
		case 7:
			chunk.EndedAtMs, err = int64Field(typ, scalar, "ended_at_ms")
		case 8:
			if err = messageType(typ, "context"); err == nil {
				err = decodeContext(value, &chunk.Context)
			}
		case 9:
			if err = messageType(typ, "records"); err != nil {
				return err
			}
			if len(chunk.Records) == MaxRecords {
				return errorf("more than %d records", MaxRecords)
			}
			var record Record
			if err = decodeRecord(value, &record); err == nil {
				chunk.Records = append(chunk.Records, record)
			}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return chunk, nil
}

// fields walks the fields of one message. For varint and fixed fields scalar
// holds the value; for length-delimited fields value holds the bytes. Groups
// (deprecated) are rejected.
func fields(data []byte, visit func(protowire.Number, protowire.Type, []byte, uint64) error) error {
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return errorf("invalid tag: %v", protowire.ParseError(n))
		}
		data = data[n:]
		var value []byte
		var scalar uint64
		switch typ {
		case protowire.VarintType:
			scalar, n = protowire.ConsumeVarint(data)
		case protowire.Fixed32Type:
			var v uint32
			v, n = protowire.ConsumeFixed32(data)
			scalar = uint64(v)
		case protowire.Fixed64Type:
			scalar, n = protowire.ConsumeFixed64(data)
		case protowire.BytesType:
			value, n = protowire.ConsumeBytes(data)
		default:
			return errorf("field %d has unsupported wire type %d", num, typ)
		}
		if n < 0 {
			return errorf("field %d: %v", num, protowire.ParseError(n))
		}
		data = data[n:]
		if err := visit(num, typ, value, scalar); err != nil {
			return err
		}
	}
	return nil
}

func decodeContext(data []byte, c *Context) error {
	return fields(data, func(num protowire.Number, typ protowire.Type, value []byte, _ uint64) error {
		var target *string
		switch num {
		case 1:
			target = &c.AppVersion
		case 2:
			target = &c.AppBuild
		case 3:
			target = &c.OSName
		case 4:
			target = &c.OSVersion
		case 5:
			target = &c.DeviceModel
		case 6:
			target = &c.SDKName
		case 7:
			target = &c.SDKVersion
		default:
			return nil
		}
		var err error
		*target, err = stringField(typ, value, "context")
		return err
	})
}

func decodeRecord(data []byte, r *Record) error {
	return fields(data, func(num protowire.Number, typ protowire.Type, value []byte, scalar uint64) error {
		if num == 1 {
			var err error
			r.TMs, err = int64Field(typ, scalar, "record t_ms")
			return err
		}
		if num < 2 || num > 6 {
			return nil
		}
		if err := messageType(typ, "record kind"); err != nil {
			return err
		}
		// A later oneof member replaces an earlier one.
		*r = Record{TMs: r.TMs}
		switch num {
		case 2:
			r.Kind, r.Frame = KindFrame, &Frame{}
			return decodeFrame(value, r.Frame)
		case 3:
			r.Kind = KindTouch
			return decodeTouch(value, &r.Touch)
		case 4:
			r.Kind, r.Screen = KindScreen, &ScreenChange{}
			return decodeScreen(value, r.Screen)
		case 5:
			r.Kind, r.Event = KindEvent, &EventMarker{}
			return decodeEvent(value, r.Event)
		default:
			r.Kind, r.Viewport = KindViewport, &Viewport{}
			return decodeViewport(value, r.Viewport)
		}
	})
}

func decodeFrame(data []byte, f *Frame) error {
	return fields(data, func(num protowire.Number, typ protowire.Type, value []byte, scalar uint64) error {
		var err error
		switch num {
		case 1:
			if typ != protowire.BytesType {
				return errorf("frame image has wire type %d", typ)
			}
			if len(value) > MaxImageBytes {
				return errorf("frame image larger than %d bytes", MaxImageBytes)
			}
			f.Image = value
		case 2:
			var v int32
			v, err = enumField(typ, scalar, "frame format")
			f.Format = ImageFormat(v)
		case 3:
			f.WidthPx, err = uint32Field(typ, scalar, "frame width_px")
		case 4:
			f.HeightPx, err = uint32Field(typ, scalar, "frame height_px")
		case 5:
			f.PxPerDp, err = floatField(typ, scalar, "frame px_per_dp")
		}
		return err
	})
}

func decodeTouch(data []byte, t *Touch) error {
	return fields(data, func(num protowire.Number, typ protowire.Type, _ []byte, scalar uint64) error {
		var err error
		switch num {
		case 1:
			t.Phase, err = enumField(typ, scalar, "touch phase")
		case 2:
			t.XDp, err = floatField(typ, scalar, "touch x_dp")
		case 3:
			t.YDp, err = floatField(typ, scalar, "touch y_dp")
		case 4:
			t.PointerID, err = uint32Field(typ, scalar, "touch pointer_id")
		}
		return err
	})
}

func decodeScreen(data []byte, s *ScreenChange) error {
	return fields(data, func(num protowire.Number, typ protowire.Type, value []byte, scalar uint64) error {
		var err error
		switch num {
		case 1:
			s.Name, err = stringField(typ, value, "screen name")
		case 2:
			s.Seq, err = varintField(typ, scalar, "screen seq")
		}
		return err
	})
}

func decodeEvent(data []byte, e *EventMarker) error {
	return fields(data, func(num protowire.Number, typ protowire.Type, value []byte, _ uint64) error {
		var err error
		switch num {
		case 1:
			e.EventID, err = stringField(typ, value, "event event_id")
		case 2:
			e.Name, err = stringField(typ, value, "event name")
		case 3:
			e.Type, err = stringField(typ, value, "event type")
		}
		return err
	})
}

func decodeViewport(data []byte, v *Viewport) error {
	return fields(data, func(num protowire.Number, typ protowire.Type, _ []byte, scalar uint64) error {
		var err error
		switch num {
		case 1:
			v.WidthDp, err = floatField(typ, scalar, "viewport width_dp")
		case 2:
			v.HeightDp, err = floatField(typ, scalar, "viewport height_dp")
		case 3:
			v.Orientation, err = uint32Field(typ, scalar, "viewport orientation")
		}
		return err
	})
}

func messageType(typ protowire.Type, name string) error {
	if typ != protowire.BytesType {
		return errorf("%s has wire type %d, want a message", name, typ)
	}
	return nil
}

func stringField(typ protowire.Type, value []byte, name string) (string, error) {
	if typ != protowire.BytesType {
		return "", errorf("%s has wire type %d, want a string", name, typ)
	}
	if !utf8.Valid(value) {
		return "", errorf("%s is not valid UTF-8", name)
	}
	return string(value), nil
}

func varintField(typ protowire.Type, scalar uint64, name string) (uint64, error) {
	if typ != protowire.VarintType {
		return 0, errorf("%s has wire type %d, want a varint", name, typ)
	}
	return scalar, nil
}

func uint32Field(typ protowire.Type, scalar uint64, name string) (uint32, error) {
	value, err := varintField(typ, scalar, name)
	if err != nil {
		return 0, err
	}
	if value > math.MaxUint32 {
		return 0, errorf("%s overflows uint32", name)
	}
	return uint32(value), nil
}

func int64Field(typ protowire.Type, scalar uint64, name string) (int64, error) {
	value, err := varintField(typ, scalar, name)
	return int64(value), err
}

// enumField reads an int32 enum; negative values arrive as ten-byte varints.
func enumField(typ protowire.Type, scalar uint64, name string) (int32, error) {
	value, err := varintField(typ, scalar, name)
	if err != nil {
		return 0, err
	}
	signed := int64(value)
	if signed < math.MinInt32 || signed > math.MaxInt32 {
		return 0, errorf("%s overflows int32", name)
	}
	return int32(signed), nil
}

func floatField(typ protowire.Type, scalar uint64, name string) (float32, error) {
	if typ != protowire.Fixed32Type {
		return 0, errorf("%s has wire type %d, want fixed32", name, typ)
	}
	return math.Float32frombits(uint32(scalar)), nil
}
