package replaywire

import (
	"math"

	"google.golang.org/protobuf/encoding/protowire"
)

// Encode writes a ReplayChunk the way the SDK writers do (path-replay
// ProtoWriter): proto3 defaults are skipped, records and the context are
// always written as embedded messages. Tests and tools use it to build chunks.
func Encode(c *Chunk) []byte {
	var out []byte
	out = appendVarint(out, 1, uint64(c.SchemaVersion))
	out = appendString(out, 2, c.SessionID)
	out = appendString(out, 3, c.AnonymousID)
	out = appendString(out, 4, c.UserID)
	out = appendVarint(out, 5, c.ChunkIndex)
	out = appendVarint(out, 6, uint64(c.StartedAtMs))
	out = appendVarint(out, 7, uint64(c.EndedAtMs))
	var ctx []byte
	for i, value := range []string{c.Context.AppVersion, c.Context.AppBuild, c.Context.OSName, c.Context.OSVersion,
		c.Context.DeviceModel, c.Context.SDKName, c.Context.SDKVersion} {
		ctx = appendString(ctx, protowire.Number(i+1), value)
	}
	out = appendMessage(out, 8, ctx)
	for i := range c.Records {
		out = appendMessage(out, 9, encodeRecord(&c.Records[i]))
	}
	return out
}

func encodeRecord(r *Record) []byte {
	var out, body []byte
	out = appendVarint(out, 1, uint64(r.TMs))
	var field protowire.Number
	switch r.Kind {
	case KindFrame:
		body = appendBytes(body, 1, r.Frame.Image)
		body = appendVarint(body, 2, uint64(int64(r.Frame.Format)))
		body = appendVarint(body, 3, uint64(r.Frame.WidthPx))
		body = appendVarint(body, 4, uint64(r.Frame.HeightPx))
		body = appendFloat(body, 5, r.Frame.PxPerDp)
		field = 2
	case KindTouch:
		body = appendVarint(body, 1, uint64(int64(r.Touch.Phase)))
		body = appendFloat(body, 2, r.Touch.XDp)
		body = appendFloat(body, 3, r.Touch.YDp)
		body = appendVarint(body, 4, uint64(r.Touch.PointerID))
		field = 3
	case KindScreen:
		body = appendString(body, 1, r.Screen.Name)
		body = appendVarint(body, 2, r.Screen.Seq)
		field = 4
	case KindEvent:
		body = appendString(body, 1, r.Event.EventID)
		body = appendString(body, 2, r.Event.Name)
		body = appendString(body, 3, r.Event.Type)
		field = 5
	case KindViewport:
		body = appendFloat(body, 1, r.Viewport.WidthDp)
		body = appendFloat(body, 2, r.Viewport.HeightDp)
		body = appendVarint(body, 3, uint64(r.Viewport.Orientation))
		field = 6
	default:
		return out
	}
	return appendMessage(out, field, body)
}

func appendVarint(out []byte, num protowire.Number, value uint64) []byte {
	if value == 0 {
		return out
	}
	out = protowire.AppendTag(out, num, protowire.VarintType)
	return protowire.AppendVarint(out, value)
}

func appendFloat(out []byte, num protowire.Number, value float32) []byte {
	if value == 0 && !math.Signbit(float64(value)) {
		return out
	}
	out = protowire.AppendTag(out, num, protowire.Fixed32Type)
	return protowire.AppendFixed32(out, math.Float32bits(value))
}

func appendString(out []byte, num protowire.Number, value string) []byte {
	return appendBytes(out, num, []byte(value))
}

func appendBytes(out []byte, num protowire.Number, value []byte) []byte {
	if len(value) == 0 {
		return out
	}
	out = protowire.AppendTag(out, num, protowire.BytesType)
	return protowire.AppendBytes(out, value)
}

func appendMessage(out []byte, num protowire.Number, body []byte) []byte {
	out = protowire.AppendTag(out, num, protowire.BytesType)
	return protowire.AppendBytes(out, body)
}
