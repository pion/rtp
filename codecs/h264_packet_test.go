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

func TestH264Payloader_PacketizeTo(t *testing.T) {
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

	// Positive MTU, nil payload
	res := packetizePayloads(t, &pck, 1, nil)
	assert.Len(t, res, 0, "Generated payload should be empty")

	// Positive MTU, empty payload
	res = packetizePayloads(t, &pck, 1, []byte{})
	assert.Len(t, res, 0, "Generated payload should be empty")

	// Positive MTU, empty NAL
	res = packetizePayloads(t, &pck, 1, []byte{0x00, 0x00, 0x01})
	assert.Len(t, res, 0, "Generated payload should be empty")

	// A FU-A needs two header bytes and at least one payload byte.
	var collector fragmentCollector
	for size := range 3 {
		err := pck.PacketizeTo(make([]byte, size), rtp.MediaSample{Payload: smallpayload}, collector.emit)
		require.ErrorIs(t, err, io.ErrShortBuffer)
		require.Empty(t, collector.fragments)
	}

	// Positive MTU, small payload
	res = packetizePayloads(t, &pck, 5, smallpayload)
	assert.Len(t, res, 1, "Generated payload should be the 1")
	assert.Len(t, smallpayload, len(res[0]), "Generated payload should be the same size as original payload size")

	// Multiple NALU in a single payload
	res = packetizePayloads(t, &pck, 5, multiplepayload)
	assert.Len(t, res, 2, "2 nal units should be broken out")
	for i := range 2 {
		assert.Lenf(t, res[i], 1, "Payload %d of 2 is packed incorrectly", i+1)
	}

	// Multiple NALU in a single payload with 3-byte and 4-byte start sequences
	res = packetizePayloads(t, &pck, 5, mixednalupayload)
	assert.Len(t, res, 4, "4 nal units should be broken out")
	for i := range 4 {
		assert.Lenf(t, res[i], 1, "Payload %d of 4 is packed incorrectly", i+1)
	}

	// Large Payload split across multiple RTP Packets
	res = packetizePayloads(t, &pck, 5, largepayload)
	assert.Equal(t, largePayloadPacketized, res, "FU-A packetization failed")

	// Nalu type 9 or 12
	res = packetizePayloads(t, &pck, 5, []byte{0x09, 0x00, 0x00})
	assert.Len(t, res, 0, "Generated payload should be empty")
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

func TestH264Payloader_PacketizeTo_SPS_and_PPS_handling(t *testing.T) {
	pck := H264Payloader{}
	expected := [][]byte{
		{0x78, 0x00, 0x03, 0x07, 0x00, 0x01, 0x00, 0x03, 0x08, 0x02, 0x03},
		{0x05, 0x04, 0x05},
	}

	// When packetizing SPS and PPS are emitted with following NALU
	res := packetizePayloads(t, &pck, 1500, []byte{0x07, 0x00, 0x01})
	assert.Len(t, res, 0, "Generated payload should be empty")

	res = packetizePayloads(t, &pck, 1500, []byte{0x08, 0x02, 0x03})
	assert.Len(t, res, 0, "Generated payload should be empty")
	assert.Equal(t, expected, packetizePayloads(t, &pck, 1500, []byte{0x05, 0x04, 0x05}), "SPS and PPS aren't packed together")
}

func TestH264Payloader_PacketizeTo_SPS_and_PPS_handling_no_stapA(t *testing.T) {
	pck := H264Payloader{}
	pck.DisableStapA = true

	expectedSps := []byte{0x07, 0x00, 0x01}
	// The SPS is packed as a single NALU
	res := packetizePayloads(t, &pck, 1500, expectedSps)
	assert.Len(t, res, 1, "Generated payload should not be empty")
	assert.Equal(t, expectedSps, res[0], "SPS has not been packed correctly")
	// The PPS is packed as a single NALU
	expectedPps := []byte{0x08, 0x02, 0x03}
	res = packetizePayloads(t, &pck, 1500, expectedPps)
	assert.Len(t, res, 1, "Generated payload should not be empty")
	assert.Equal(t, expectedPps, res[0], "PPS has not been packed correctly")
}

func TestH264DepacketizeReset(t *testing.T) {
	decoder := &H264Depacketizer{IsAVC: true}
	var units []rtp.MediaUnit
	emit := collectUnits(&units)
	require.NoError(t, decoder.Depacketize(mediaPacket(99, false, 0x61, 0x11), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(99, false, 0x7c, 0x85, 0x22), emit))
	decoder.Reset()
	require.Error(t, decoder.Depacketize(mediaPacket(99, true, 0x7c, 0x45, 0x33), emit))

	// A complete access unit with a single NAL and a fragmented NAL.
	require.NoError(t, decoder.Depacketize(mediaPacket(0, false, 0x61, 0x44), emit))
	require.NoError(t, decoder.Depacketize(mediaPacket(0, false, 0x7c, 0x85, 0x55), emit))
	require.Empty(t, units)
	require.NoError(t, decoder.Depacketize(mediaPacket(0, true, 0x7c, 0x45, 0x66), emit))
	require.Equal(t, []rtp.MediaUnit{{Timestamp: 0, Payload: []byte{
		0, 0, 0, 2, 0x61, 0x44,
		0, 0, 0, 3, 0x65, 0x55, 0x66,
	}}}, units)
}

func TestH264PacketizeToRetainedParameterSets(t *testing.T) {
	var payloader H264Payloader
	var collector fragmentCollector
	dst := make([]byte, 100)
	storage := []byte{0x67, 1, 2}
	require.NoError(t, payloader.PacketizeTo(dst, rtp.MediaSample{Payload: storage}, collector.emit))
	copy(storage, []byte{0x68, 3, 4})
	require.NoError(t, payloader.PacketizeTo(dst, rtp.MediaSample{Payload: storage}, collector.emit))
	copy(storage, []byte{0x65, 5, 6})
	require.Empty(t, collector.fragments)

	// Each parameter set fits separately in the new budget.
	require.NoError(t, payloader.PacketizeTo(dst[:3], rtp.MediaSample{Payload: storage}, collector.emit))
	assert.Equal(t, []rtp.PayloadFragment{
		{Payload: []byte{0x67, 1, 2}}, {Payload: []byte{0x68, 3, 4}}, {Payload: []byte{0x65, 5, 6}, Marker: true},
	}, collector.fragments)
}

func TestH264PacketizeToUpdatedParameterSet(t *testing.T) {
	var payloader H264Payloader
	var collector fragmentCollector
	dst := make([]byte, 4)
	pps := []byte{0x68, 1, 2, 3}
	slice := rtp.MediaSample{Payload: []byte{0x65, 5}}
	require.NoError(t, payloader.PacketizeTo(dst, rtp.MediaSample{Payload: pps}, collector.emit))
	require.ErrorIs(t, payloader.PacketizeTo(dst[:2], slice, collector.emit), io.ErrShortBuffer)
	require.Empty(t, collector.fragments)
	require.NoError(t, payloader.PacketizeTo(dst, slice, collector.emit))
	assert.Equal(t, []rtp.PayloadFragment{{Payload: pps}, {Payload: slice.Payload, Marker: true}}, collector.fragments)
}

func TestH264PacketizeToAccessUnit(t *testing.T) {
	var payloader H264Payloader
	var collector fragmentCollector
	dst := make([]byte, 4)
	sample := rtp.MediaSample{Payload: []byte{
		0, 0, 1, 0x61, 1,
		0, 0, 1, 0x61, 2,
		0, 0, 1, 0x65, 3, 4, 5, 6, 7,
		0, 0, 1, 0x0c, 8,
	}}
	require.ErrorIs(t, payloader.PacketizeTo(dst[:2], sample, collector.emit), io.ErrShortBuffer)
	require.Empty(t, collector.fragments)

	require.NoError(t, payloader.PacketizeTo(dst, sample, collector.emit))
	assert.Equal(t, []rtp.PayloadFragment{
		{Payload: []byte{0x61, 1}},
		{Payload: []byte{0x61, 2}},
		{Payload: []byte{0x7c, 0x85, 3, 4}},
		{Payload: []byte{0x7c, 0x05, 5, 6}},
		{Payload: []byte{0x7c, 0x45, 7}, Marker: true},
	}, collector.fragments)

	collector = fragmentCollector{failOn: 3}
	require.ErrorIs(t, payloader.PacketizeTo(dst, sample, collector.emit), io.ErrClosedPipe)
	require.Len(t, collector.fragments, 2)
}

func TestH264PacketizeToPendingSetsAfterWriteError(t *testing.T) {
	var payloader H264Payloader
	dst := make([]byte, 16)
	sample := rtp.MediaSample{Payload: []byte{
		0, 0, 1, 0x61, 1,
		0, 0, 1, 0x67, 2,
		0, 0, 1, 0x68, 3,
		0, 0, 1, 0x65, 4,
	}}
	// The first write fails just before the pending STAP-A can be built.
	collector := fragmentCollector{failOn: 1}
	require.ErrorIs(t, payloader.PacketizeTo(dst, sample, collector.emit), io.ErrClosedPipe)
	clear(sample.Payload)

	collector = fragmentCollector{}
	require.NoError(t, payloader.PacketizeTo(dst, rtp.MediaSample{Payload: []byte{0x65, 5}}, collector.emit))
	assert.Equal(t, []rtp.PayloadFragment{
		{Payload: []byte{0x78, 0, 2, 0x67, 2, 0, 2, 0x68, 3}},
		{Payload: []byte{0x65, 5}, Marker: true},
	}, collector.fragments)
}

func TestH264PacketizeToParameterSetEmitError(t *testing.T) {
	sps := []byte{0x67, 2}
	pps := []byte{0x68, 3}
	idr := []byte{0x65, 4}
	stap := []byte{0x78, 0, 2, 0x67, 2, 0, 2, 0x68, 3}
	for _, tc := range []struct {
		name   string
		budget int
		failOn int
		retry  [][]byte
	}{
		{"STAP-A", 16, 1, [][]byte{stap, idr}},
		{"AfterSTAP-A", 16, 2, [][]byte{idr}},
		{"AfterSPS", 4, 2, [][]byte{pps, idr}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var payloader H264Payloader
			for _, set := range [][]byte{sps, pps} {
				require.Empty(t, packetizePayloads(t, &payloader, tc.budget, set))
			}

			collector := fragmentCollector{failOn: tc.failOn}
			err := payloader.PacketizeTo(make([]byte, tc.budget), rtp.MediaSample{Payload: idr}, collector.emit)
			require.ErrorIs(t, err, io.ErrClosedPipe)
			require.Equal(t, tc.retry, packetizePayloads(t, &payloader, tc.budget, idr))
		})
	}
}
