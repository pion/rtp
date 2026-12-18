// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"io"
	"testing"

	"github.com/pion/rtp/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestH264Payloader_Payload(t *testing.T) {
	pck := H264Payloader{}
	smallpayload := []byte{0x90, 0x90, 0x90}
	multiplepayload := []byte{0x00, 0x00, 0x01, 0x90, 0x00, 0x00, 0x01, 0x90}
	mixednalupayload := []byte{
		0x00, 0x00, 0x01, 0x90,
		0x00, 0x00, 0x00, 0x01, 0x90,
		0x00, 0x00, 0x01, 0x90,
		0x00, 0x00, 0x00, 0x01, 0x90,
	}

	largepayload := []byte{
		0x00, 0x00, 0x01, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07,
		0x08, 0x09, 0x10, 0x11, 0x12, 0x13, 0x14, 0x15,
	}
	largePayloadPacketized := [][]byte{
		{0x1c, 0x80, 0x01, 0x02, 0x03},
		{0x1c, 0x00, 0x04, 0x05, 0x06},
		{0x1c, 0x00, 0x07, 0x08, 0x09},
		{0x1c, 0x00, 0x10, 0x11, 0x12},
		{0x1c, 0x40, 0x13, 0x14, 0x15},
	}

	for _, payload := range [][]byte{nil, {}, {0, 0, 1}, {0x09, 0, 0}, {0x0c, 1}} {
		assert.Empty(t, packetizePayloads(t, &pck, 5, payload))
	}
	assert.Equal(t, [][]byte{smallpayload}, packetizePayloads(t, &pck, 5, smallpayload))
	assert.Equal(t, [][]byte{{0x90}, {0x90}}, packetizePayloads(t, &pck, 5, multiplepayload))
	assert.Equal(t, [][]byte{{0x90}, {0x90}, {0x90}, {0x90}}, packetizePayloads(t, &pck, 5, mixednalupayload))
	assert.Equal(t, largePayloadPacketized, packetizePayloads(t, &pck, 5, largepayload))

	sample := rtp.MediaSample{Payload: append(multiplepayload, largepayload...)}
	var collector fragmentCollector
	for size := range 3 {
		require.ErrorIs(t, pck.PacketizeTo(make([]byte, size), sample, collector.emit), io.ErrShortBuffer)
		require.Empty(t, collector.fragments)
	}
	require.NoError(t, pck.PacketizeTo(make([]byte, 5), sample, collector.emit))
	require.Len(t, collector.fragments, len(largePayloadPacketized)+2)
	for i, fragment := range collector.fragments {
		assert.Equal(t, i == len(collector.fragments)-1, fragment.Marker)
	}
}

func TestH264Packet_Unmarshal(t *testing.T) {
	singlePayload := []byte{0x90, 0x90, 0x90}
	singlePayloadUnmarshaled := []byte{0x00, 0x00, 0x00, 0x01, 0x90, 0x90, 0x90}
	singlePayloadUnmarshaledAVC := []byte{0x00, 0x00, 0x00, 0x03, 0x90, 0x90, 0x90}

	largepayload := []byte{
		0x00, 0x00, 0x00, 0x01, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09,
		0x10, 0x11, 0x12, 0x13, 0x14, 0x15,
	}
	largepayloadAVC := []byte{
		0x00, 0x00, 0x00, 0x10, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09,
		0x10, 0x11, 0x12, 0x13, 0x14, 0x15,
	}
	largePayloadPacketized := [][]byte{
		{0x1c, 0x80, 0x01, 0x02, 0x03},
		{0x1c, 0x00, 0x04, 0x05, 0x06},
		{0x1c, 0x00, 0x07, 0x08, 0x09},
		{0x1c, 0x00, 0x10, 0x11, 0x12},
		{0x1c, 0x40, 0x13, 0x14, 0x15},
	}

	singlePayloadMultiNALU := []byte{
		0x78, 0x00, 0x0f, 0x67, 0x42, 0xc0, 0x1f, 0x1a, 0x32, 0x35, 0x01, 0x40, 0x7a, 0x40,
		0x3c, 0x22, 0x11, 0xa8, 0x00, 0x05, 0x68, 0x1a, 0x34, 0xe3, 0xc8,
	}
	singlePayloadMultiNALUUnmarshaled := []byte{
		0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f, 0x1a, 0x32, 0x35, 0x01, 0x40, 0x7a,
		0x40, 0x3c, 0x22, 0x11, 0xa8, 0x00, 0x00, 0x00, 0x01, 0x68, 0x1a, 0x34, 0xe3, 0xc8,
	}
	singlePayloadMultiNALUUnmarshaledAVC := []byte{
		0x00, 0x00, 0x00, 0x0f, 0x67, 0x42, 0xc0, 0x1f, 0x1a, 0x32, 0x35, 0x01, 0x40, 0x7a,
		0x40, 0x3c, 0x22, 0x11, 0xa8, 0x00, 0x00, 0x00, 0x05, 0x68, 0x1a, 0x34, 0xe3, 0xc8,
	}
	singlePayloadWithBrokenSecondNALU := []byte{
		0x78, 0x00, 0x0f, 0x67, 0x42, 0xc0, 0x1f, 0x1a, 0x32, 0x35, 0x01, 0x40, 0x7a, 0x40,
		0x3c, 0x22, 0x11, 0xa8, 0x00,
	}
	singlePayloadWithBrokenSecondNALUUnmarshaled := []byte{
		0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xc0, 0x1f, 0x1a, 0x32, 0x35, 0x01, 0x40, 0x7a,
		0x40, 0x3c, 0x22, 0x11, 0xa8,
	}
	singlePayloadWithBrokenSecondUnmarshaledAVC := []byte{
		0x00, 0x00, 0x00, 0x0f, 0x67, 0x42, 0xc0, 0x1f, 0x1a, 0x32, 0x35, 0x01, 0x40, 0x7a,
		0x40, 0x3c, 0x22, 0x11, 0xa8,
	}

	incompleteSinglePayloadMultiNALU := []byte{
		0x78, 0x00, 0x0f, 0x67, 0x42, 0xc0, 0x1f, 0x1a, 0x32, 0x35, 0x01, 0x40, 0x7a, 0x40,
		0x3c, 0x22, 0x11,
	}

	pkt := H264Packet{}
	avcPkt := H264Packet{IsAVC: true}
	_, err := pkt.Unmarshal(nil)
	assert.Error(t, err, "Unmarshal did not fail on nil payload")

	_, err = pkt.Unmarshal([]byte{})
	assert.Error(t, err, "Unmarshal did not fail on []byte{}")

	_, err = pkt.Unmarshal([]byte{0xFC})
	assert.Error(t, err, "Unmarshal accepted a FU-A packet that is too small for a payload and header")

	_, err = pkt.Unmarshal([]byte{0x0A})
	assert.NoError(t, err, "Unmarshaling end of sequence(NALU Type : 10) should succeed")

	_, err = pkt.Unmarshal([]byte{0xFF, 0x00, 0x00})
	assert.Error(t, err, "Unmarshal accepted a packet with a NALU Type we don't handle")

	_, err = pkt.Unmarshal(incompleteSinglePayloadMultiNALU)
	assert.Error(t, err, "Unmarshal accepted a STAP-A packet with insufficient data")

	res, err := pkt.Unmarshal(singlePayload)
	assert.NoError(t, err)
	assert.Equal(t, singlePayloadUnmarshaled, res)

	res, err = avcPkt.Unmarshal(singlePayload)
	assert.NoError(t, err)
	assert.Equal(t, singlePayloadUnmarshaledAVC, res)

	largePayloadResult := []byte{}
	for i := range largePayloadPacketized {
		res, err = pkt.Unmarshal(largePayloadPacketized[i])
		assert.NoError(t, err)
		largePayloadResult = append(largePayloadResult, res...)
	}
	assert.Equal(t, largepayload, largePayloadResult)

	largePayloadResultAVC := []byte{}
	for i := range largePayloadPacketized {
		res, err = avcPkt.Unmarshal(largePayloadPacketized[i])
		assert.NoError(t, err)
		largePayloadResultAVC = append(largePayloadResultAVC, res...)
	}
	assert.Equal(t, largepayloadAVC, largePayloadResultAVC)

	res, err = pkt.Unmarshal(singlePayloadMultiNALU)
	assert.NoError(t, err)
	assert.Equal(t, singlePayloadMultiNALUUnmarshaled, res)

	res, err = avcPkt.Unmarshal(singlePayloadMultiNALU)
	assert.NoError(t, err)
	assert.Equal(t, singlePayloadMultiNALUUnmarshaledAVC, res)

	res, err = pkt.Unmarshal(singlePayloadWithBrokenSecondNALU)
	assert.NoError(t, err)
	assert.Equal(t, singlePayloadWithBrokenSecondNALUUnmarshaled, res)

	res, err = avcPkt.Unmarshal(singlePayloadWithBrokenSecondNALU)
	assert.NoError(t, err)
	assert.Equal(t, singlePayloadWithBrokenSecondUnmarshaledAVC, res)
}

func TestH264Packet_UnmarshalFUA(t *testing.T) {
	// One IDR slice (nal_ref_idc 3, type 5) split into FU-A fragments.
	// FU indicator 0x7c, FU header S=0x80, E=0x40, type 5.
	fuStart := []byte{0x7c, 0x85, 0xaa, 0xaa}
	fuMiddle := []byte{0x7c, 0x05, 0xbb, 0xbb}
	fuEnd := []byte{0x7c, 0x45, 0xcc, 0xcc}
	fuStartEnd := []byte{0x7c, 0xc5, 0xdd, 0xdd}

	// A second NAL unit (nal_ref_idc 2, type 1) split into FU-A fragments.
	otherStart := []byte{0x5c, 0x81, 0x11, 0x11}
	otherEnd := []byte{0x5c, 0x41, 0x22, 0x22}

	single := []byte{0x41, 0x33, 0x33}
	stapA := []byte{0x78, 0x00, 0x02, 0x67, 0x42, 0x00, 0x02, 0x68, 0xce}

	annexB := func(nalu ...byte) []byte {
		return append([]byte{0x00, 0x00, 0x00, 0x01}, nalu...)
	}

	for _, test := range []struct {
		name    string
		packets [][]byte
		want    [][]byte
	}{
		{
			name:    "complete",
			packets: [][]byte{fuStart, fuMiddle, fuEnd},
			want:    [][]byte{annexB(0x65, 0xaa, 0xaa, 0xbb, 0xbb, 0xcc, 0xcc)},
		},
		{
			name:    "start and end in one fragment",
			packets: [][]byte{fuStartEnd},
			want:    [][]byte{annexB(0x65, 0xdd, 0xdd)},
		},
		{
			name:    "empty fragments",
			packets: [][]byte{{0x7c, 0x85}, {0x7c, 0x05}, {0x7c, 0x45}},
			want:    [][]byte{annexB(0x65)},
		},
		{
			name:    "missing start",
			packets: [][]byte{fuMiddle, fuEnd},
		},
		{
			name:    "missing start and middle",
			packets: [][]byte{fuEnd},
		},
		{
			name:    "missing start then complete",
			packets: [][]byte{fuMiddle, fuEnd, otherStart, otherEnd},
			want:    [][]byte{annexB(0x41, 0x11, 0x11, 0x22, 0x22)},
		},
		{
			name:    "missing end then new start",
			packets: [][]byte{fuStart, fuMiddle, otherStart, otherEnd},
			want:    [][]byte{annexB(0x41, 0x11, 0x11, 0x22, 0x22)},
		},
		{
			name:    "repeated start",
			packets: [][]byte{fuStart, fuStart, fuEnd},
			want:    [][]byte{annexB(0x65, 0xaa, 0xaa, 0xcc, 0xcc)},
		},
		{
			name:    "missing end then single NAL",
			packets: [][]byte{fuStart, single, fuEnd},
			want:    [][]byte{annexB(0x41, 0x33, 0x33)},
		},
		{
			name:    "missing end then STAP-A",
			packets: [][]byte{fuStart, stapA, fuEnd},
			want:    [][]byte{append(annexB(0x67, 0x42), annexB(0x68, 0xce)...)},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			pkt := H264Packet{}
			var got [][]byte
			for _, payload := range test.packets {
				out, err := pkt.Unmarshal(payload)
				assert.NoError(t, err)
				if len(out) > 0 {
					got = append(got, out)
				}
			}
			assert.Equal(t, test.want, got)
		})
	}
}

func TestH264IsPartitionHead(t *testing.T) {
	h264 := H264Packet{}

	assert.False(t, h264.IsPartitionHead(nil), "nil must not be a partition head")
	assert.False(t, h264.IsPartitionHead([]byte{}), "empty nalu must not be a partition head")

	singleNalu := []byte{1, 0}
	assert.True(t, h264.IsPartitionHead(singleNalu), "single nalu must be a partition head")

	stapaNalu := []byte{stapaNALUType, 0}
	assert.True(t, h264.IsPartitionHead(stapaNalu), "stapa nalu must be a partition head")

	fuaStartNalu := []byte{fuaNALUType, fuStartBitmask}
	assert.True(t, h264.IsPartitionHead(fuaStartNalu), "fua start nalu must be a partition head")

	fuaEndNalu := []byte{fuaNALUType, fuEndBitmask}
	assert.False(t, h264.IsPartitionHead(fuaEndNalu), "fua end nalu must not be a partition head")

	fubStartNalu := []byte{fubNALUType, fuStartBitmask}
	assert.True(t, h264.IsPartitionHead(fubStartNalu), "fub start nalu must be a partition head")

	fubEndNalu := []byte{fubNALUType, fuEndBitmask}
	assert.False(t, h264.IsPartitionHead(fubEndNalu), "fub end nalu must not be a partition head")
}

func TestH264Payloader_Payload_SPS_and_PPS_handling(t *testing.T) {
	pck := H264Payloader{}
	expected := [][]byte{
		{0x78, 0x00, 0x03, 0x07, 0x00, 0x01, 0x00, 0x03, 0x08, 0x02, 0x03},
		{0x05, 0x04, 0x05},
	}

	storage := []byte{0x07, 0x00, 0x01}
	require.Empty(t, packetizePayloads(t, &pck, 1500, storage))
	copy(storage, []byte{0x08, 0x02, 0x03})
	require.Empty(t, packetizePayloads(t, &pck, 1500, storage))
	clear(storage)

	collector := fragmentCollector{failOn: 1}
	require.ErrorIs(t, pck.PacketizeTo(storage[:2], rtp.MediaSample{Payload: []byte{0x65}}, collector.emit), io.ErrShortBuffer)
	idr := rtp.MediaSample{Payload: expected[1]}
	require.ErrorIs(t, pck.PacketizeTo(make([]byte, 1500), idr, collector.emit), io.ErrClosedPipe)
	require.Equal(t, expected, packetizePayloads(t, &pck, 1500, idr.Payload))
}

func TestH264PacketizeToParameterSetRetry(t *testing.T) {
	sps, pps, idr := []byte{0x67, 1, 2, 3, 4}, []byte{0x68, 3}, []byte{0x65, 4}
	for _, tc := range []struct {
		name           string
		budget, failOn int
		retry          [][]byte
	}{
		{"BeforeSTAP-A", 16, 1, [][]byte{sps, pps, idr}},
		{"AfterSTAP-A", 16, 3, [][]byte{idr}},
		{"AfterSPS", 5, 3, [][]byte{pps, idr}},
		{"FragmentedSPS", 4, 3, [][]byte{sps, pps, idr}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p H264Payloader
			sample := rtp.MediaSample{Payload: []byte{
				0, 0, 1, 0x61, 1, 0, 0, 1, 0x67, 1, 2, 3, 4,
				0, 0, 1, 0x68, 3, 0, 0, 1, 0x65, 4,
			}}
			collector := fragmentCollector{failOn: tc.failOn}
			require.ErrorIs(t, p.PacketizeTo(make([]byte, tc.budget), sample, collector.emit), io.ErrClosedPipe)
			clear(sample.Payload)
			require.Equal(t, tc.retry, packetizePayloads(t, &p, 5, idr))
		})
	}
}

func TestH264Payloader_Payload_SPS_and_PPS_handling_no_stapA(t *testing.T) {
	pck := H264Payloader{DisableStapA: true}
	for _, set := range [][]byte{{0x07, 0x00, 0x01}, {0x08, 0x02, 0x03}} {
		assert.Equal(t, [][]byte{set}, packetizePayloads(t, &pck, 1500, set))
	}
}

func TestH264DepacketizeReset(t *testing.T) {
	decoder := &H264Depacketizer{IsAVC: true}
	var units []rtp.MediaUnit
	emit := collectUnits(&units)
	require.NoError(t, decoder.Depacketize(mediaPacket(99, false, 0x61, 0x11), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(99, false, 0x7c, 0x85, 0x22), emit))
	decoder.Reset()
	require.Error(t, decoder.Depacketize(mediaPacket(99, true, 0x7c, 0x45, 0x33), emit))
	require.Error(t, decoder.Depacketize(mediaPacket(99, false, 0x7c, 0xc5, 0x11), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(99, true, 0x65, 0x22), emit))
	require.Empty(t, units)

	require.NoError(t, decoder.Depacketize(mediaPacket(99, false, 0x61, 1), emit))
	require.Error(t, decoder.Depacketize(mediaPacket(99, false, 0x78, 0, 5, 0x61), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(99, false, 0x65, 2), emit))

	require.NoError(t, decoder.Depacketize(mediaPacket(100, false, 0x7c, 0x85, 1), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(100, false, 0x61, 2), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(100, true, 0x7c, 0x45, 3), emit))
	require.Empty(t, units)

	require.NoError(t, decoder.Depacketize(mediaPacket(0, false, 0x61, 0x44), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(0, false, 0x7c, 0x85, 0x55), emit))
	require.Empty(t, units)
	require.NoError(t, decoder.Depacketize(mediaPacket(0, true, 0x7c, 0x45, 0x66), emit))
	require.Equal(t, []rtp.MediaUnit{{Timestamp: 0, Payload: []byte{
		0, 0, 0, 2, 0x61, 0x44,
		0, 0, 0, 3, 0x65, 0x55, 0x66,
	}}}, units)
}
