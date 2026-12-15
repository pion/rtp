// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package rtp_test

import (
	"bytes"
	"io"
	"math"
	"testing"

	"github.com/pion/rtp/v3"
	"github.com/pion/rtp/v3/codecs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingStream represents the application that owns the RTP header.
type recordingStream struct {
	header  rtp.Header
	packets [][]byte
}

func (stream *recordingStream) writePayload(fragment rtp.PayloadFragment) error {
	packet := rtp.Packet{Header: stream.header, Payload: fragment.Payload}
	packet.Marker = fragment.Marker
	packet.Timestamp += fragment.TimestampOffset

	return stream.write(packet)
}

func (stream *recordingStream) write(packet rtp.Packet) error {
	wire, err := packet.Marshal()
	if err != nil {
		return err
	}
	stream.packets = append(stream.packets, wire)
	stream.header.SequenceNumber = packet.SequenceNumber + 1

	return nil
}

func TestPacketizeToSenderOwnsStream(t *testing.T) {
	first := &recordingStream{header: rtp.Header{Version: 2, SSRC: 1, SequenceNumber: math.MaxUint16, Timestamp: 9000}}
	second := &recordingStream{header: rtp.Header{Version: 2, SSRC: 2, SequenceNumber: 100, Timestamp: 3000}}
	emit := func(fragment rtp.PayloadFragment) error {
		if err := first.writePayload(fragment); err != nil {
			return err
		}

		return second.writePayload(fragment)
	}

	dst := make([]byte, 2)
	var payloader rtp.Payloader = &codecs.G711Payloader{}
	sample := rtp.MediaSample{Payload: []byte{1, 2, 3}, Metadata: codecs.AudioMetadata{TalkspurtStart: true}}
	require.NoError(t, payloader.PacketizeTo(dst, sample, emit))

	// Replace the source. Each sender chooses its next timestamp independently.
	payloader = &codecs.G711Payloader{}
	first.header.Timestamp = 0
	second.header.Timestamp += 3
	require.NoError(t, payloader.PacketizeTo(dst, rtp.MediaSample{Payload: []byte{4}}, emit))

	wantPayloads := [][]byte{{1, 2}, {3}, {4}}
	for _, tc := range []struct {
		stream     *recordingStream
		sequences  []uint16
		timestamps []uint32
	}{
		{first, []uint16{65535, 0, 1}, []uint32{9000, 9002, 0}},
		{second, []uint16{100, 101, 102}, []uint32{3000, 3002, 3003}},
	} {
		require.Len(t, tc.stream.packets, len(wantPayloads))
		for i, wire := range tc.stream.packets {
			var packet rtp.Packet
			require.NoError(t, packet.Unmarshal(wire))
			assert.Equal(t, tc.stream.header.SSRC, packet.SSRC)
			assert.Equal(t, tc.sequences[i], packet.SequenceNumber)
			assert.Equal(t, tc.timestamps[i], packet.Timestamp)
			assert.Equal(t, i == 0, packet.Marker)
			assert.Equal(t, wantPayloads[i], packet.Payload)
		}
	}
}

func TestPacketizeToStopsOnEmitError(t *testing.T) {
	sample := rtp.MediaSample{Payload: []byte{1, 2, 3}}
	// A short buffer in the sender can occur after a successful write.
	// Propagate it like any other callback error.
	for _, emitErr := range []error{io.ErrClosedPipe, io.ErrShortBuffer} {
		var calls int
		err := (&codecs.G711Payloader{}).PacketizeTo(make([]byte, 1), sample, func(rtp.PayloadFragment) error {
			calls++
			if calls == 2 {
				return emitErr
			}

			return nil
		})
		require.Same(t, emitErr, err)
		require.Equal(t, 2, calls)
	}
}

func TestPacketizeToRoundTrip(t *testing.T) {
	// The budget fits each audio packet but forces the video samples to fragment.
	const budget = 5
	for _, tc := range []struct {
		name         string
		payloader    rtp.Payloader
		depacketizer rtp.Depacketizer
		payload      []byte
	}{
		{"G711", &codecs.G711Payloader{}, &codecs.G711Depacketizer{}, []byte{1, 2, 3}},
		{"G722", &codecs.G722Payloader{}, &codecs.G722Depacketizer{}, []byte{1, 2, 3}},
		{"Opus", &codecs.OpusPayloader{}, &codecs.OpusDepacketizer{}, []byte{0xf8, 0xff, 0xfe}},
		{"VP8", &codecs.VP8Payloader{}, &codecs.VP8Depacketizer{}, []byte{1, 2, 3, 4, 5, 6}},
		{"VP9", &codecs.VP9Payloader{FlexibleMode: true}, &codecs.VP9Depacketizer{}, []byte{1, 2, 3, 4, 5, 6}},
		{"AV1", &codecs.AV1Payloader{}, &codecs.AV1Depacketizer{}, []byte{0x32, 5, 1, 2, 3, 4, 5}},
		{"H264", &codecs.H264Payloader{}, &codecs.H264Depacketizer{}, []byte{0, 0, 0, 1, 0x65, 1, 2, 3, 4, 5}},
		{"H265", &codecs.H265Payloader{}, &codecs.H265Depacketizer{}, []byte{0, 0, 0, 1, 0x26, 1, 2, 3, 4, 5}},
		{"H266", &codecs.H266Packetizer{}, &codecs.H266Depacketizer{}, []byte{0, 0, 0, 1, 0, 0x39, 2, 3, 4, 5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := &recordingStream{header: rtp.Header{Version: 2, SSRC: 42, Timestamp: 1234}}
			sample := rtp.MediaSample{Payload: bytes.Clone(tc.payload)}
			// Leave a sentinel on each side and spare capacity beyond len(dst).
			buf := bytes.Repeat([]byte{0xff}, budget+2)
			dst := buf[1 : 1+budget]
			err := tc.payloader.PacketizeTo(dst, sample, func(fragment rtp.PayloadFragment) error {
				require.NotEmpty(t, fragment.Payload)
				require.Same(t, &dst[0], &fragment.Payload[0])
				require.Equal(t, len(fragment.Payload), cap(fragment.Payload))

				return stream.writePayload(fragment)
			})
			require.NoError(t, err)
			require.Equal(t, byte(0xff), buf[0])
			require.Equal(t, byte(0xff), buf[len(buf)-1])
			require.Equal(t, tc.payload, sample.Payload)
			var units int
			for _, wire := range stream.packets {
				var packet rtp.Packet
				require.NoError(t, packet.Unmarshal(wire))
				require.LessOrEqual(t, len(packet.Payload), budget)
				require.NoError(t, tc.depacketizer.Depacketize(&packet, func(unit rtp.MediaUnit) error {
					units++
					assert.Equal(t, stream.header.Timestamp, unit.Timestamp)
					assert.Equal(t, tc.payload, unit.Payload)

					return nil
				}))
			}
			require.Equal(t, 1, units)

			calls := 0
			err = tc.payloader.PacketizeTo(dst, sample, func(rtp.PayloadFragment) error {
				calls++

				return io.ErrClosedPipe
			})
			require.ErrorIs(t, err, io.ErrClosedPipe)
			require.Equal(t, 1, calls)

			testPacketizeToInputs(t, tc.payloader, sample)
		})
	}
}

func testPacketizeToInputs(t *testing.T, payloader rtp.Payloader, sample rtp.MediaSample) {
	t.Helper()

	var calls int
	emit := func(rtp.PayloadFragment) error {
		calls++

		return nil
	}
	dst := make([]byte, math.MaxUint16+1)
	require.NoError(t, payloader.PacketizeTo(nil, rtp.MediaSample{}, emit))
	require.ErrorIs(t, payloader.PacketizeTo(nil, sample, emit), io.ErrShortBuffer)
	require.ErrorIs(t, payloader.PacketizeTo(dst[:0], sample, emit), io.ErrShortBuffer)
	sample.Metadata = struct{}{}
	require.ErrorContains(t, payloader.PacketizeTo(dst, sample, emit), "metadata")
	require.Zero(t, calls)

	sample.Metadata = nil
	require.NoError(t, payloader.PacketizeTo(dst, sample, emit))
	require.Equal(t, 1, calls)
}

func TestReplacingPayloaderPreservesCallerStream(t *testing.T) {
	stream := &recordingStream{header: rtp.Header{
		Version: 2, SSRC: 42, PayloadType: 96, SequenceNumber: math.MaxUint16 - 1,
		Timestamp: 90000, CSRC: []uint32{12},
	}}
	require.NoError(t, stream.header.SetExtension(1, []byte{1, 2, 3}))
	const mtu = 29
	var buf [mtu]byte
	dst := buf[stream.header.MarshalSize():]
	require.Len(t, dst, 5)

	sample := rtp.MediaSample{Payload: []byte{0x65, 1, 2, 3, 4, 5, 6}}
	var payloader rtp.Payloader = &codecs.H264Payloader{}
	require.NoError(t, payloader.PacketizeTo(dst, sample, stream.writePayload))
	require.Len(t, stream.packets, 2)

	padding := rtp.Packet{Header: stream.header}
	padding.Header.Padding, padding.Header.PaddingSize = true, 1
	require.NoError(t, stream.write(padding))

	payloader = &codecs.H264Payloader{}
	stream.header.Timestamp += 3000
	require.NoError(t, payloader.PacketizeTo(dst, rtp.MediaSample{Payload: []byte{0x61, 7}}, stream.writePayload))

	stream.header.Timestamp = 0
	require.NoError(t, payloader.PacketizeTo(dst, rtp.MediaSample{Payload: []byte{0x61, 8}}, stream.writePayload))

	wantTimes := []uint32{90000, 90000, 90000, 93000, 0}
	wantSeqs := []uint16{65534, 65535, 0, 1, 2}
	wantMarkers := []bool{false, true, false, true, true}
	require.Len(t, stream.packets, len(wantTimes))
	for i, wire := range stream.packets {
		require.LessOrEqual(t, len(wire), mtu)
		var packet rtp.Packet
		require.NoError(t, packet.Unmarshal(wire))
		assert.Equal(t, wantTimes[i], packet.Timestamp)
		assert.Equal(t, wantSeqs[i], packet.SequenceNumber)
		assert.Equal(t, wantMarkers[i], packet.Marker)
		assert.Equal(t, i == 2, packet.Padding)
		assert.Equal(t, stream.header.SSRC, packet.SSRC)
		assert.Equal(t, stream.header.PayloadType, packet.PayloadType)
		assert.Equal(t, stream.header.CSRC, packet.CSRC)
		assert.Equal(t, []byte{1, 2, 3}, packet.GetExtension(1))
	}
}

func BenchmarkPacketizeToH264(b *testing.B) {
	// An Annex B access unit with parameter sets and a fragmented IDR slice.
	data := []byte{0, 0, 1, 0x67, 1, 2, 0, 0, 1, 0x68, 3, 4, 0, 0, 1, 0x65}
	data = append(data, bytes.Repeat([]byte{0xff}, 6000)...)
	sample := rtp.MediaSample{Payload: data}
	header := rtp.Header{Version: 2, PayloadType: 96, SSRC: 1}
	var buf [1200]byte
	dst := buf[header.MarshalSize():]
	emit := func(fragment rtp.PayloadFragment) error {
		header.Marker = fragment.Marker
		_, err := header.MarshalTo(buf[:])
		header.SequenceNumber++

		return err
	}
	var payloader codecs.H264Payloader
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if err := payloader.PacketizeTo(dst, sample, emit); err != nil {
			b.Fatal(err)
		}
		header.Timestamp += 3000
	}
}

func FuzzG722PacketizeTo(f *testing.F) {
	f.Add(uint16(80), uint32(1024), make([]byte, 160))
	f.Add(uint16(3), uint32(math.MaxUint32), []byte{1, 2, 3, 4})
	f.Add(uint16(1), uint32(0), []byte{})

	f.Fuzz(func(t *testing.T, budget uint16, timestamp uint32, input []byte) {
		if budget == 0 || len(input) > math.MaxUint16 {
			t.Skip()
		}
		stream := &recordingStream{header: rtp.Header{Version: 2, Timestamp: timestamp}}
		sample := rtp.MediaSample{Payload: input}
		require.NoError(t, (&codecs.G722Payloader{}).PacketizeTo(make([]byte, budget), sample, stream.writePayload))
		var decoded []byte
		for _, wire := range stream.packets {
			var packet rtp.Packet
			require.NoError(t, packet.Unmarshal(wire))
			require.LessOrEqual(t, len(packet.Payload), int(budget))
			assert.Equal(t, timestamp+uint32(len(decoded)), packet.Timestamp) //nolint:gosec // Bounded by the sample size.
			decoded = append(decoded, packet.Payload...)
		}
		assert.True(t, bytes.Equal(input, decoded))
	})
}
