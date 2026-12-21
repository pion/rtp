// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"bytes"
	"io"
	"math/rand"
	"testing"

	"github.com/pion/rtp/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVP9Packet_Unmarshal(t *testing.T) {
	cases := map[string]struct {
		b   []byte
		pkt VP9Packet
		err error
	}{
		"Nil": {
			b:   nil,
			err: errNilPacket,
		},
		"Empty": {
			b:   []byte{},
			err: errShortPacket,
		},
		"NonFlexible": {
			b: []byte{0x00, 0xAA},
			pkt: VP9Packet{
				Payload: []byte{0xAA},
			},
		},
		"NonFlexiblePictureID": {
			b: []byte{0x80, 0x02, 0xAA},
			pkt: VP9Packet{
				I:         true,
				PictureID: 0x02,
				Payload:   []byte{0xAA},
			},
		},
		"NonFlexiblePictureIDExt": {
			b: []byte{0x80, 0x81, 0xFF, 0xAA},
			pkt: VP9Packet{
				I:         true,
				PictureID: 0x01FF,
				Payload:   []byte{0xAA},
			},
		},
		"NonFlexiblePictureIDExt_ShortPacket0": {
			b:   []byte{0x80, 0x81},
			err: errShortPacket,
		},
		"NonFlexiblePictureIDExt_ShortPacket1": {
			b:   []byte{0x80},
			err: errShortPacket,
		},
		"NonFlexibleLayerIndicePictureID": {
			b: []byte{0xA0, 0x02, 0x23, 0x01, 0xAA},
			pkt: VP9Packet{
				I:         true,
				L:         true,
				PictureID: 0x02,
				TID:       0x01,
				SID:       0x01,
				D:         true,
				TL0PICIDX: 0x01,
				Payload:   []byte{0xAA},
			},
		},
		"FlexibleLayerIndicePictureID": {
			b: []byte{0xB0, 0x02, 0x23, 0x01, 0xAA},
			pkt: VP9Packet{
				F:         true,
				I:         true,
				L:         true,
				PictureID: 0x02,
				TID:       0x01,
				SID:       0x01,
				D:         true,
				Payload:   []byte{0x01, 0xAA},
			},
		},
		"NonFlexibleLayerIndicePictureID_ShortPacket0": {
			b:   []byte{0xA0, 0x02, 0x23},
			err: errShortPacket,
		},
		"NonFlexibleLayerIndicePictureID_ShortPacket1": {
			b:   []byte{0xA0, 0x02},
			err: errShortPacket,
		},
		"FlexiblePictureIDRefIndex": {
			b: []byte{0xD0, 0x02, 0x03, 0x04, 0xAA},
			pkt: VP9Packet{
				I:         true,
				P:         true,
				F:         true,
				PictureID: 0x02,
				PDiff:     []uint8{0x01, 0x02},
				Payload:   []byte{0xAA},
			},
		},
		"FlexiblePictureIDRefIndex_TooManyPDiff": {
			b:   []byte{0xD0, 0x02, 0x03, 0x05, 0x07, 0x09, 0x10, 0xAA},
			err: errTooManyPDiff,
		},
		"FlexiblePictureIDRefIndexNoPayload": {
			b: []byte{0xD0, 0x02, 0x03, 0x04},
			pkt: VP9Packet{
				I:         true,
				P:         true,
				F:         true,
				PictureID: 0x02,
				PDiff:     []uint8{0x01, 0x02},
				Payload:   []byte{},
			},
		},
		"FlexiblePictureIDRefIndex_ShortPacket0": {
			b:   []byte{0xD0, 0x02, 0x03},
			err: errShortPacket,
		},
		"FlexiblePictureIDRefIndex_ShortPacket1": {
			b:   []byte{0xD0, 0x02},
			err: errShortPacket,
		},
		"FlexiblePictureIDRefIndex_ShortPacket2": {
			b:   []byte{0xD0},
			err: errShortPacket,
		},
		"ScalabilityStructureResolutionsNoPayload": {
			b: []byte{
				0x0A,
				(1 << 5) | (1 << 4), // NS:1 Y:1 G:0
				640 >> 8, 640 & 0xff,
				360 >> 8, 360 & 0xff,
				1280 >> 8, 1280 & 0xff,
				720 >> 8, 720 & 0xff,
			},
			pkt: VP9Packet{
				B:       true,
				V:       true,
				NS:      1,
				Y:       true,
				G:       false,
				NG:      0,
				Width:   []uint16{640, 1280},
				Height:  []uint16{360, 720},
				Payload: []byte{},
			},
		},
		"ScalabilityStructureNoPayload": {
			b: []byte{
				0x0A,
				(1 << 5) | (0 << 4) | (1 << 3), // NS:1 Y:0 G:1
				2,
				(0 << 5) | (1 << 4) | (0 << 2), // T:0 U:1 R:0 -
				(2 << 5) | (0 << 4) | (1 << 2), // T:2 U:0 R:1 -
				33,
			},
			pkt: VP9Packet{
				B:       true,
				V:       true,
				NS:      1,
				Y:       false,
				G:       true,
				NG:      2,
				PGTID:   []uint8{0, 2},
				PGU:     []bool{true, false},
				PGPDiff: [][]uint8{{}, {33}},
				Payload: []byte{},
			},
		},
		"ScalabilityStructureReserved": {
			b: []byte{
				0x0A,
				(1 << 5) | (0 << 4) | (0 << 3) | (1 << 2) | (1 << 1) | 1, // NS:1 Y:0 G:0, reserved fields set to 1
			},
			pkt: VP9Packet{
				B:       true,
				V:       true,
				NS:      1,
				Y:       false,
				G:       false,
				NG:      0,
				Payload: []byte{},
			},
		},
		"ScalabilityStructure_ShortPacket0": {
			b:   []byte{0x0A, 0x10},
			err: errShortPacket,
		},
		"ScalabilityMissingWidth": {
			b:   []byte("200"),
			err: errShortPacket,
		},
		"ScalabilityMissingNG": {
			b:   []byte("b00800000000"),
			err: errShortPacket,
		},
		"ScalabilityMissingTemporalLayerIDs": {
			b:   []byte("20H0"),
			err: errShortPacket,
		},
		"ScalabilityMissingReferenceIndices": {
			b:   []byte("20H007"),
			err: errShortPacket,
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			p := VP9Packet{}
			raw, err := p.Unmarshal(testCase.b)
			if testCase.err == nil {
				assert.NoError(t, err)
				assert.NotNil(t, raw)
				assert.Equal(t, testCase.pkt, p)
			} else {
				assert.Nil(t, raw, "Result should be nil in case of error")
				assert.ErrorIs(t, err, testCase.err)
			}
		})
	}
}

// Two descriptors that populate every slice field.
// The first also carries layer info and uses 3 spatial layers; the
// second omits layer info and shrinks to 2 layers, so a reused packet must
// shed the first packet's extra layer and layer-info values.
//
//nolint:gochecknoglobals
var (
	vp9SS3Layers = []byte{0xFE, 0x11, 0x51, 0x02, 0x58, 0, 1, 0, 2, 0, 3, 0, 4, 0, 5, 0, 6, 0x01, 0x14, 0x03, 0xAA}
	vp9SS2Layers = []byte{0xDE, 0x12, 0x04, 0x38, 0, 7, 0, 8, 0, 9, 0, 10, 0x01, 0x14, 0x05, 0xBB}
)

// vp9TrimForReuse zeroes a VP9Packet while keeping its slices' capacity, the
// reset a reuse-oriented caller performs between Unmarshal calls.
func vp9TrimForReuse(p *VP9Packet) {
	*p = VP9Packet{
		PDiff:   p.PDiff[:0],
		Width:   p.Width[:0],
		Height:  p.Height[:0],
		PGTID:   p.PGTID[:0],
		PGU:     p.PGU[:0],
		PGPDiff: p.PGPDiff[:0],
	}
}

// Unmarshalling into a reused VP9Packet must produce exactly the same packet
// as a fresh parse.
func TestVP9Packet_Unmarshal_ReusedPacket(t *testing.T) {
	fresh := VP9Packet{}
	_, err := fresh.Unmarshal(vp9SS2Layers)
	assert.NoError(t, err)

	// After a trim, every field must match a fresh parse.
	reused := VP9Packet{}
	_, err = reused.Unmarshal(vp9SS3Layers)
	assert.NoError(t, err)
	vp9TrimForReuse(&reused)
	_, err = reused.Unmarshal(vp9SS2Layers)
	assert.NoError(t, err)
	assert.Equal(t, fresh, reused)
}

func TestVP9Packet_Unmarshal_ReusedPacketWithoutTrim(t *testing.T) {
	t.Run("reference indices", func(t *testing.T) {
		p := VP9Packet{}
		for range 4 {
			payload, err := p.Unmarshal([]byte{0xD0, 0x01, 0x03, 0x04, 0xAA})
			assert.NoError(t, err)
			assert.Equal(t, []byte{0xAA}, payload)
			assert.Equal(t, []uint8{1, 2}, p.PDiff)
		}
	})

	t.Run("picture group", func(t *testing.T) {
		p := VP9Packet{}
		for range 4 {
			_, err := p.Unmarshal([]byte{0x0A, 0x08, 0x01, 0x14, 0x01, 0xAA})
			assert.NoError(t, err)
			assert.Equal(t, []uint8{0}, p.PGTID)
			assert.Equal(t, []bool{true}, p.PGU)
			assert.Equal(t, [][]uint8{{1}}, p.PGPDiff)
		}
	})
}

func TestVP9Packet_Unmarshal_ReusedPacketDoesNotAllocate(t *testing.T) {
	p := VP9Packet{}
	allocs := testing.AllocsPerRun(100, func() {
		vp9TrimForReuse(&p)
		_, err := p.Unmarshal(vp9SS3Layers)
		assert.NoError(t, err)
	})
	assert.Zero(t, allocs)
}

func TestVP9Payloader_PacketizeTo(t *testing.T) {
	r0 := int(rand.New(rand.NewSource(0)).Int31n(0x7FFF)) //nolint:gosec
	var rands [][2]byte
	for range 10 {
		rands = append(rands, [2]byte{byte(r0>>8) | 0x80, byte(r0 & 0xFF)}) //nolint:gosec // r0 is bounded to 0x7FFF
		r0++
	}

	cases := map[string]struct {
		b        [][]byte
		flexible bool
		mtu      int
		res      [][]byte
		wantErr  error
	}{
		"flexible NilPayload": {
			b:        [][]byte{nil},
			flexible: true,
			mtu:      100,
			res:      [][]byte{},
		},
		"flexible SmallMTU": {
			wantErr:  io.ErrShortBuffer,
			b:        [][]byte{{0x00, 0x00}},
			flexible: true,
			mtu:      1,
			res:      [][]byte{},
		},
		"flexible OnePacket": {
			b:        [][]byte{{0x01, 0x02}},
			flexible: true,
			mtu:      10,
			res: [][]byte{
				{0x9C, rands[0][0], rands[0][1], 0x01, 0x02},
			},
		},
		"flexible TwoPackets": {
			b:        [][]byte{{0x01, 0x02}},
			flexible: true,
			mtu:      4,
			res: [][]byte{
				{0x98, rands[0][0], rands[0][1], 0x01},
				{0x94, rands[0][0], rands[0][1], 0x02},
			},
		},
		"flexible ThreePackets": {
			b:        [][]byte{{0x01, 0x02, 0x03}},
			flexible: true,
			mtu:      4,
			res: [][]byte{
				{0x98, rands[0][0], rands[0][1], 0x01},
				{0x90, rands[0][0], rands[0][1], 0x02},
				{0x94, rands[0][0], rands[0][1], 0x03},
			},
		},
		"flexible TwoFramesFourPackets": {
			b:        [][]byte{{0x01, 0x02, 0x03}, {0x04}},
			flexible: true,
			mtu:      5,
			res: [][]byte{
				{0x98, rands[0][0], rands[0][1], 0x01, 0x02},
				{0x94, rands[0][0], rands[0][1], 0x03},
				{0x9C, rands[1][0], rands[1][1], 0x04},
			},
		},
		"non-flexible NilPayload": {
			b:   [][]byte{nil},
			mtu: 100,
			res: [][]byte{},
		},
		"non-flexible SmallMTU": {
			wantErr: io.ErrShortBuffer,
			b:       [][]byte{{0x82, 0x49, 0x83, 0x42, 0x0, 0x77, 0xf0, 0x32, 0x34}},
			mtu:     1,
			res:     [][]byte{},
		},
		"non-flexible OnePacket key frame": {
			b:   [][]byte{{0x82, 0x49, 0x83, 0x42, 0x0, 0x77, 0xf0, 0x32, 0x34}},
			mtu: 20,
			res: [][]byte{{
				0x8f, 0xa1, 0xf4, 0x18, 0x07, 0x80, 0x03, 0x24,
				0x01, 0x14, 0x01, 0x82, 0x49, 0x83, 0x42, 0x00,
				0x77, 0xf0, 0x32, 0x34,
			}},
		},
		"non-flexible TwoPackets key frame": {
			b:   [][]byte{{0x82, 0x49, 0x83, 0x42, 0x0, 0x77, 0xf0, 0x32, 0x34}},
			mtu: 12,
			res: [][]byte{
				{
					0x8b, 0xa1, 0xf4, 0x18, 0x07, 0x80, 0x03, 0x24,
					0x01, 0x14, 0x01, 0x82,
				},
				{
					0x85, 0xa1, 0xf4, 0x49, 0x83, 0x42, 0x00, 0x77,
					0xf0, 0x32, 0x34,
				},
			},
		},
		"non-flexible ThreePackets key frame": {
			b: [][]byte{{
				0x82, 0x49, 0x83, 0x42, 0x00, 0x77, 0xf0, 0x32,
				0x34, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07,
				0x08,
			}},
			mtu: 12,
			res: [][]byte{
				{
					0x8b, 0xa1, 0xf4, 0x18, 0x07, 0x80, 0x03, 0x24,
					0x01, 0x14, 0x01, 0x82,
				},
				{
					0x81, 0xa1, 0xf4, 0x49, 0x83, 0x42, 0x00, 0x77,
					0xf0, 0x32, 0x34, 0x01,
				},
				{
					0x85, 0xa1, 0xf4, 0x02, 0x03, 0x04, 0x05, 0x06,
					0x07, 0x08,
				},
			},
		},
		"non-flexible OnePacket non key frame": {
			b:   [][]byte{{0x86, 0x0, 0x40, 0x92, 0xe1, 0x31, 0x42, 0x8c, 0xc0, 0x40}},
			mtu: 20,
			res: [][]byte{{
				0xcd, 0xa1, 0xf4, 0x86, 0x00, 0x40, 0x92, 0xe1,
				0x31, 0x42, 0x8c, 0xc0, 0x40,
			}},
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			pck := VP9Payloader{
				FlexibleMode: testCase.flexible,
				InitialPictureIDFn: func() uint16 {
					return uint16(rand.New(rand.NewSource(0)).Int31n(0x7FFF)) //nolint:gosec
				},
			}

			dst := make([]byte, testCase.mtu)
			res := [][]byte{}
			for _, payload := range testCase.b {
				err := pck.PacketizeTo(dst, rtp.MediaSample{Payload: payload}, func(f rtp.PayloadFragment) error {
					res = append(res, bytes.Clone(f.Payload))

					return nil
				})
				require.ErrorIs(t, err, testCase.wantErr)
			}
			assert.Equal(t, testCase.res, res)
		})
	}

	t.Run("PictureIDOverflow", func(t *testing.T) {
		pck := VP9Payloader{FlexibleMode: true, InitialPictureIDFn: func() uint16 { return 0x7fff }}
		dst := make([]byte, 4)
		sample := rtp.MediaSample{Payload: []byte{0x01}}
		var count int
		emit := func(fragment rtp.PayloadFragment) error {
			var packet VP9Packet
			_, err := packet.Unmarshal(fragment.Payload)
			require.NoError(t, err)
			assert.Equal(t, (0x7fff+count)&0x7fff, int(packet.PictureID))
			count++

			return nil
		}
		for range 0x8000 {
			require.NoError(t, pck.PacketizeTo(dst, sample, emit))
		}
		require.Equal(t, 0x8000, count)
	})
}

func TestVP9IsPartitionHead(t *testing.T) {
	vp9 := &VP9Packet{}
	t.Run("SmallPacket", func(t *testing.T) {
		assert.False(t, vp9.IsPartitionHead(nil), "Small packet should not be the head of a new partition")
	})
	t.Run("NormalPacket", func(t *testing.T) {
		assert.True(
			t, vp9.IsPartitionHead([]byte{0x18, 0x00, 0x00}),
			"VP9 RTP packet with B flag should be head of a new partition",
		)
		assert.False(
			t, vp9.IsPartitionHead([]byte{0x10, 0x00, 0x00}),
			"VP9 RTP packet without B flag should not be head of a new partition",
		)
	})
}

func TestVP9PacketizeToRetry(t *testing.T) {
	payloader := VP9Payloader{FlexibleMode: true, InitialPictureIDFn: func() uint16 { return 42 }}
	sample := rtp.MediaSample{Payload: []byte{1}}
	var collector fragmentCollector
	require.Error(t, payloader.PacketizeTo(make([]byte, 3), sample, collector.emit))
	require.Empty(t, collector.fragments)

	require.NoError(t, payloader.PacketizeTo(make([]byte, 4), sample, collector.emit))
	require.Len(t, collector.fragments, 1)
	var packet VP9Packet
	_, err := packet.Unmarshal(collector.fragments[0].Payload)
	require.NoError(t, err)
	assert.Equal(t, uint16(42), packet.PictureID)
}

func TestVP9DepacketizeFrameBoundaries(t *testing.T) {
	var decoder VP9Depacketizer
	var units []rtp.MediaUnit
	emit := collectUnits(&units)
	start := mediaPacket(123, false, 0x08, 1)
	require.NoError(t, decoder.Depacketize(start, emit))
	start.Payload[1] = 99 // callers can immediately reuse the input buffer
	require.NoError(t, decoder.Depacketize(mediaPacket(123, false, 0x04, 2), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(123, true, 0x0c, 3), emit))
	require.Equal(t, []rtp.MediaUnit{
		{Timestamp: 123, Payload: []byte{1, 2}},
		{Timestamp: 123, Payload: []byte{3}},
	}, units)
}
