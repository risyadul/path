package replaywire

import (
	"bytes"
	"encoding/hex"
	"math"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

// goldenHex was assembled byte by byte from replay.proto (see
// testGoldenChunk); it matches what path-replay's ProtoWriter emits for the
// same records, including skipped proto3 defaults and an empty secure frame.
const goldenHex = "0801122430313962633436302d643030312d373030302d383030302d3030303030303030303030311a2430313962633436302d643030322d373030302d383030302d3030303030303030303030322803308098a3e7ac3338e89fa3e7ac3342150a05312e322e30320c706174682d616e64726f69644a13088098a3e7ac33320a0d0000b44315000048444a11088098a3e7ac3322080a04486f6d6510014a1908e498a3e7ac3312100a035249461001180220032d000000404a1008c899a3e7ac331a07080115000028414a0908ac9aa3e7ac3312004a1c08e89fa3e7ac332a131204247461701a0b6175746f63617074757265"

const t0 = int64(1764374400000)

func testGoldenChunk() *Chunk {
	return &Chunk{
		SchemaVersion: 1,
		SessionID:     "019bc460-d001-7000-8000-000000000001",
		AnonymousID:   "019bc460-d002-7000-8000-000000000002",
		ChunkIndex:    3,
		StartedAtMs:   t0,
		EndedAtMs:     t0 + 1000,
		Context:       Context{AppVersion: "1.2.0", SDKName: "path-android"},
		Records: []Record{
			{TMs: t0, Kind: KindViewport, Viewport: &Viewport{WidthDp: 360, HeightDp: 800}},
			{TMs: t0, Kind: KindScreen, Screen: &ScreenChange{Name: "Home", Seq: 1}},
			{TMs: t0 + 100, Kind: KindFrame, Frame: &Frame{Image: []byte("RIF"), Format: ImageFormatWebP, WidthPx: 2, HeightPx: 3, PxPerDp: 2}},
			{TMs: t0 + 200, Kind: KindTouch, Touch: Touch{Phase: 1, XDp: 10.5}},
			{TMs: t0 + 300, Kind: KindFrame, Frame: &Frame{}},
			{TMs: t0 + 1000, Kind: KindEvent, Event: &EventMarker{Name: "$tap", Type: "autocapture"}},
		},
	}
}

func golden(t testing.TB) []byte {
	data, err := hex.DecodeString(goldenHex)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEncodeMatchesGolden(t *testing.T) {
	if got := Encode(testGoldenChunk()); !bytes.Equal(got, golden(t)) {
		t.Fatalf("encoded\n%x\nwant\n%s", got, goldenHex)
	}
}

func TestDecodeGolden(t *testing.T) {
	chunk, err := Decode(golden(t))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(chunk, testGoldenChunk()) {
		t.Fatalf("decoded %+v", chunk)
	}
	if err := chunk.Validate(); err != nil {
		t.Fatal(err)
	}
	if !chunk.Records[4].Frame.Secure() || chunk.Records[2].Frame.Secure() {
		t.Fatal("secure frame detection")
	}
	summary := chunk.Summarize()
	want := Summary{Records: 6, Frames: 1, SecureFrames: 1, Touches: 1, Events: 1,
		Screens: []string{"Home"}, FrameScreens: []string{"Home"}, FrameRecords: []uint32{2}}
	if !reflect.DeepEqual(summary, want) {
		t.Fatalf("summary %+v", summary)
	}
}

func TestDecodeSkipsUnknownFields(t *testing.T) {
	data := golden(t)
	// A future top-level varint, fixed64 and message, and a future oneof member.
	data = protowire.AppendTag(data, 50, protowire.VarintType)
	data = protowire.AppendVarint(data, 7)
	data = protowire.AppendTag(data, 51, protowire.Fixed64Type)
	data = protowire.AppendFixed64(data, 1)
	data = protowire.AppendTag(data, 52, protowire.BytesType)
	data = protowire.AppendBytes(data, []byte{1, 2, 3})
	var record []byte
	record = protowire.AppendTag(record, 1, protowire.VarintType)
	record = protowire.AppendVarint(record, uint64(t0+500))
	record = protowire.AppendTag(record, 9, protowire.BytesType)
	record = protowire.AppendBytes(record, []byte{0x08, 0x01})
	data = protowire.AppendTag(data, 9, protowire.BytesType)
	data = protowire.AppendBytes(data, record)

	chunk, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunk.Records) != 7 || chunk.Records[6].Kind != KindUnknown {
		t.Fatalf("records %+v", chunk.Records)
	}
	if err := chunk.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestDecodeRejects(t *testing.T) {
	tooManyRecords := []byte{}
	for range MaxRecords + 1 {
		tooManyRecords = append(tooManyRecords, 0x4a, 0x00)
	}
	bigImage := appendMessage(nil, 9, appendMessage(nil, 2, appendBytes(nil, 1, make([]byte, MaxImageBytes+1))))
	tests := map[string][]byte{
		"truncated varint":      {0x08, 0x80},
		"truncated bytes":       {0x12, 0x05, 'a'},
		"group wire type":       {0x0b},
		"field zero":            {0x00, 0x01},
		"string as varint":      {0x10, 0x01},
		"invalid UTF-8":         {0x12, 0x01, 0xff},
		"uint32 overflow":       append([]byte{0x08}, protowire.AppendVarint(nil, 1<<33)...),
		"record not a message":  {0x48, 0x01},
		"float as varint":       appendMessage(nil, 9, appendMessage(nil, 3, []byte{0x10, 0x01})),
		"too many records":      tooManyRecords,
		"image too large":       bigImage,
		"oversized input":       make([]byte, MaxChunkBytes+1),
		"nested truncated":      appendMessage(nil, 9, []byte{0x12, 0x09, 0x0a}),
		"enum overflows int32":  appendMessage(nil, 9, appendMessage(nil, 3, append([]byte{0x08}, protowire.AppendVarint(nil, 1<<40)...))),
		"negative length field": {0x12, 0xff, 0xff, 0xff, 0xff, 0x0f},
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode(data); err == nil || !IsDecodeError(err) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestValidateRejects(t *testing.T) {
	tests := map[string]func(*Chunk){
		"schema version":         func(c *Chunk) { c.SchemaVersion = 2 },
		"session not v7":         func(c *Chunk) { c.SessionID = "019bc460-d001-4000-8000-000000000001" },
		"session not a UUID":     func(c *Chunk) { c.SessionID = "not-a-uuid" },
		"anonymous not a UUID":   func(c *Chunk) { c.AnonymousID = "x" },
		"long user id":           func(c *Chunk) { c.UserID = strings.Repeat("é", 256) },
		"chunk index":            func(c *Chunk) { c.ChunkIndex = MaxChunkIndex + 1 },
		"unset clock":            func(c *Chunk) { c.StartedAtMs = 1000 },
		"ended before started":   func(c *Chunk) { c.EndedAtMs = c.StartedAtMs - 1 },
		"span over an hour":      func(c *Chunk) { c.EndedAtMs = c.StartedAtMs + maxChunkSpanMs + 1 },
		"no records":             func(c *Chunk) { c.Records = nil },
		"record outside span":    func(c *Chunk) { c.Records[3].TMs = c.EndedAtMs + 5000 },
		"secure frame with type": func(c *Chunk) { c.Records[4].Frame.Format = ImageFormatJPEG },
		"image without format":   func(c *Chunk) { c.Records[2].Frame.Format = ImageFormatUnspecified },
		"zero width":             func(c *Chunk) { c.Records[2].Frame.WidthPx = 0 },
		"huge height":            func(c *Chunk) { c.Records[2].Frame.HeightPx = MaxImageSide + 1 },
		"nan density":            func(c *Chunk) { c.Records[2].Frame.PxPerDp = float32(math.NaN()) },
		"touch NaN":              func(c *Chunk) { c.Records[3].Touch.XDp = float32(math.NaN()) },
		"touch infinite":         func(c *Chunk) { c.Records[3].Touch.YDp = float32(math.Inf(1)) },
		"negative viewport":      func(c *Chunk) { c.Records[0].Viewport.WidthDp = -1 },
		"long screen name":       func(c *Chunk) { c.Records[1].Screen.Name = strings.Repeat("s", 256) },
		"long event name":        func(c *Chunk) { c.Records[5].Event.Name = strings.Repeat("e", 256) },
		"long context":           func(c *Chunk) { c.Context.DeviceModel = strings.Repeat("d", 256) },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			chunk := testGoldenChunk()
			mutate(chunk)
			if err := chunk.Validate(); err == nil || !IsDecodeError(err) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestSummarizeAttributesFramesAfterScreenChanges(t *testing.T) {
	frame := func(at int64) Record {
		return Record{TMs: at, Kind: KindFrame, Frame: &Frame{Image: []byte{1}, Format: ImageFormatJPEG, WidthPx: 1, HeightPx: 1, PxPerDp: 1}}
	}
	screen := func(at int64, name string) Record {
		return Record{TMs: at, Kind: KindScreen, Screen: &ScreenChange{Name: name}}
	}
	chunk := &Chunk{Records: []Record{
		frame(t0), // Before any screen change: not attributed.
		screen(t0, "Home"), frame(t0), frame(t0),
		screen(t0, "Cart"), frame(t0),
		screen(t0, "Home"), frame(t0),
	}}
	s := chunk.Summarize()
	if !reflect.DeepEqual(s.Screens, []string{"Home", "Cart"}) ||
		!reflect.DeepEqual(s.FrameScreens, []string{"Home", "Cart"}) ||
		!reflect.DeepEqual(s.FrameRecords, []uint32{7, 5}) || s.Frames != 5 {
		t.Fatalf("summary %+v", s)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(golden(f))
	f.Add([]byte{})
	f.Add([]byte{0x4a, 0x02, 0x12, 0x00})
	f.Add(Encode(&Chunk{SchemaVersion: 1, Records: []Record{{Kind: KindTouch, Touch: Touch{Phase: -1}}}}))
	f.Fuzz(func(t *testing.T, data []byte) {
		chunk, err := Decode(data)
		if err != nil {
			if !IsDecodeError(err) {
				t.Fatalf("non-decode error %v", err)
			}
			return
		}
		_ = chunk.Validate()
		_ = chunk.Summarize()
		if len(chunk.Records) > MaxRecords {
			t.Fatal("record limit not enforced")
		}
		// Whatever decodes must survive a round trip through the encoder.
		again, err := Decode(Encode(chunk))
		if err != nil {
			t.Fatalf("re-decode: %v", err)
		}
		if len(again.Records) != len(chunk.Records) {
			t.Fatalf("round trip changed record count %d → %d", len(chunk.Records), len(again.Records))
		}
	})
}
