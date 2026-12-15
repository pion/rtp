// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"encoding/binary"
	"io"
	"slices"
	"testing"

	"github.com/pion/rtp/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newH266AggregationPacket(packets []h266SingleNALUnitPacket) (*h266AggregationPacket, error) {
	size := h266NaluHeaderSize
	for _, packet := range packets {
		size += 2 + h266NaluHeaderSize + len(packet.payload)
	}
	writer := videoWriter{dst: make([]byte, size)}
	for _, packet := range packets {
		packet.donl = nil
		if err := writeH266NALU(&writer, packet); err != nil {
			return nil, err
		}
	}

	return &h266AggregationPacket{
		payloadHeader: h266NALUHeader(binary.BigEndian.Uint16(writer.dst)),
		donl:          packets[0].donl,
		payload:       writer.dst[h266NaluHeaderSize:writer.n],
	}, nil
}

func newH266FragmentationPackets(mtu int, packet *h266SingleNALUnitPacket) ([]h266FragmentationPacket, error) {
	var fragments []h266FragmentationPacket
	err := emitH266Fragments(mtu, *packet, func(fragment h266FragmentationPacket) error {
		fragments = append(fragments, fragment)

		return nil
	})

	return fragments, err
}

func createTestH266Header(pType, layerID, tid uint8, f, z bool) h266NALUHeader {
	var fVal, zVal uint16
	if f {
		fVal = 1 << 15
	}
	if z {
		zVal = 1 << 14
	}

	return h266NALUHeader(uint16(tid) | (uint16(pType) << 3) | (uint16(layerID) << 8) | fVal | zVal)
}

func TestH266_AggregationRoundtrip(t *testing.T) {
	simplePacket := h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 1, false, false),
		nil,
		[]byte{0x00, 0x01, 0x02, 0x03},
	}
	diffPacket := h266SingleNALUnitPacket{
		newH266NALUHeader(0b1000000, 0b00010000),
		nil,
		[]byte{0x03, 0x02, 0x01, 0x00, 0x12},
	}
	testAggregation := func(expected []h266SingleNALUnitPacket) {
		created, err := newH266AggregationPacket(expected)
		assert.Nil(t, err)
		packet := created.packetize(make([]byte, 0))
		parsed, err := parseH266Packet(packet, false)
		assert.Nil(t, err)
		aggr, ok := parsed.(*h266AggregationPacket)
		assert.True(t, ok)
		split, err := splitH266AggregationPacket(*aggr)
		assert.Equal(t, len(expected), len(split))
		assert.Nil(t, err)

		assert.True(t, slices.EqualFunc(split, expected, func(a, b h266SingleNALUnitPacket) bool {
			return slices.Equal(a.payload, b.payload) && a.payloadHeader == b.payloadHeader
		}))
	}
	testAggregation([]h266SingleNALUnitPacket{simplePacket, simplePacket, simplePacket})
	testAggregation([]h266SingleNALUnitPacket{diffPacket, simplePacket, simplePacket})
	testAggregation([]h266SingleNALUnitPacket{diffPacket, diffPacket, simplePacket})
}

func TestH266_AggregationHeader(t *testing.T) {
	simplePacket := h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 0, false, false),
		nil,
		[]byte{0x00, 0x01, 0x02, 0x03},
	}
	// packet with F bit set
	fPacket := h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 0, true, false),
		nil,
		[]byte{0x03, 0x02, 0x01, 0x00, 0x12},
	}
	// packet with Z bit set
	zPacket := h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 0, false, true),
		nil,
		[]byte{0x03, 0x02, 0x01, 0x00, 0x12},
	}
	// packet with layer ID 1
	layerOnePacket := h266SingleNALUnitPacket{
		createTestH266Header(0, 1, 0, false, false),
		nil,
		[]byte{0x03, 0x02, 0x01, 0x00, 0x12},
	}
	// packet with TID 1
	tidOnePacket := h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 1, false, false),
		nil,
		[]byte{0x03, 0x02, 0x01, 0x00, 0x12},
	}

	testAggregation := func(toAggregate []h266SingleNALUnitPacket, expectedHeader h266NALUHeader, message string) {
		created, err := newH266AggregationPacket(toAggregate)
		assert.Nil(t, err)
		assert.Equal(t, expectedHeader, created.payloadHeader, message)
	}

	testAggregation(
		[]h266SingleNALUnitPacket{simplePacket, simplePacket, simplePacket},
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		"Expected all fields to match",
	)

	testAggregation(
		[]h266SingleNALUnitPacket{simplePacket, simplePacket, fPacket},
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, true, false),
		"Expected F bit to be set if any of the packets has it",
	)

	testAggregation(
		[]h266SingleNALUnitPacket{simplePacket, simplePacket, zPacket},
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		"Expected Z bit to be ignored",
	)
	testAggregation(
		[]h266SingleNALUnitPacket{zPacket, zPacket, zPacket},
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		"Expected Z bit to be ignored",
	)

	testAggregation(
		[]h266SingleNALUnitPacket{layerOnePacket, layerOnePacket, layerOnePacket},
		createTestH266Header(h266NaluAggregationPacketType, 1, 0, false, false),
		"Expected layer ID to be equal to 1",
	)

	testAggregation(
		[]h266SingleNALUnitPacket{layerOnePacket, simplePacket, layerOnePacket},
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		"Expected layer ID to be equal to the lowest of aggregated packets",
	)
	testAggregation(
		[]h266SingleNALUnitPacket{tidOnePacket, tidOnePacket, tidOnePacket},
		createTestH266Header(h266NaluAggregationPacketType, 0, 1, false, false),
		"Expected TID to be equal to 1",
	)

	testAggregation(
		[]h266SingleNALUnitPacket{tidOnePacket, tidOnePacket, simplePacket},
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		"Expected TID to be equal to the lowest of aggregated packets",
	)
}

func TestH266_AggregationMalformed(t *testing.T) {
	noPackets := h266AggregationPacket{
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		nil,
		[]byte{},
	}
	_, err := splitH266AggregationPacket(noPackets)
	assert.ErrorIs(t, err, errNotEnoughPackets)

	onlyOnePacket := h266AggregationPacket{
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		nil,
		[]byte{0x00, 0x03, 0x00, 0x00, 0x01},
	}
	_, err = splitH266AggregationPacket(onlyOnePacket)
	assert.ErrorIs(t, err, errNotEnoughPackets)

	// length field (0x00ff) too large for payload size
	tooShortPacket := h266AggregationPacket{
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		nil,
		[]byte{0x00, 0xff, 0x00, 0x00, 0xff},
	}
	_, err = splitH266AggregationPacket(tooShortPacket)
	assert.ErrorIs(t, err, errShortPacket)

	// contains an aggregation packet
	containsAggregation := h266AggregationPacket{
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		nil,
		[]byte{0x00, 0x03, 0x00, 0xe0, 0xff},
	}
	_, err = splitH266AggregationPacket(containsAggregation)
	assert.ErrorIs(t, err, errInvalidNalType)

	// contains a fragmentation packet
	containsFragmentation := h266AggregationPacket{
		createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		nil,
		[]byte{0x00, 0x04, 0x00, 0xe8, 0xff, 0xff, 0xff},
	}
	_, err = splitH266AggregationPacket(containsFragmentation)
	assert.ErrorIs(t, err, errInvalidNalType)
}

func TestH266_AggregationDONL(t *testing.T) {
	initialDonl := uint16(100)
	// packet with 3 inner packets
	testPacket := h266AggregationPacket{
		payloadHeader: createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
		donl:          &initialDonl,
		payload:       []byte{0x00, 0x03, 0xff, 0xff, 0xff, 0x00, 0x03, 0xff, 0xff, 0xff, 0x00, 0x03, 0xff, 0xff, 0xff},
	}
	packets, err := splitH266AggregationPacket(testPacket)
	assert.Nil(t, err)
	for i, p := range packets {
		assert.Equal(t, initialDonl+uint16(i), *p.donl) // nolint: gosec // idc
	}
}

func TestH266_FragmentationRoundtrip(t *testing.T) {
	testFragmentation := func(packet h266SingleNALUnitPacket) {
		fragments, err := newH266FragmentationPackets(100, &packet)
		assert.Nil(t, err)

		rebuilt, err := rebuildH266FragmentationPackets(fragments)
		assert.Nil(t, err)

		assert.Equal(
			t,
			packet.packetize(make([]byte, 0)),
			rebuilt.packetize(make([]byte, 0)),
			"Expected packets to match after fragmentation",
		)
	}

	payload := make([]byte, 0)
	testDonl := uint16(100)

	for i := range 200 {
		payload = append(payload, uint8(i)) //nolint: gosec // idc
	}

	simplePacket := h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 0, false, false),
		nil,
		payload,
	}

	testFragmentation(simplePacket)

	packetWithDonl := h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 0, false, false),
		&testDonl,
		payload,
	}
	testFragmentation(packetWithDonl)

	everyFlagSet := h266SingleNALUnitPacket{
		createTestH266Header(1, 1, 1, true, true),
		&testDonl,
		payload,
	}

	testFragmentation(everyFlagSet)
}

func TestH266_FragmentationHeader(t *testing.T) {
	simplePacket := h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 1, false, false),
		nil,
		make([]byte, 0),
	}

	for i := range 1000 {
		simplePacket.payload = append(simplePacket.payload, uint8(i)) //nolint: gosec // idc
	}

	fragments, err := newH266FragmentationPackets(100, &simplePacket)
	assert.Nil(t, err)

	assert.True(t, fragments[0].fuHeader.S(), "Expected first fragmentation packet to have S flag")
	assert.True(t, fragments[len(fragments)-1].fuHeader.E(), "Expected last fragmentation packet to have E flag")

	for _, fragment := range fragments {
		assert.Equal(
			t,
			simplePacket.payloadHeader.Type(),
			fragment.fuHeader.FuType(),
			"Expected each fragment to have the same type as contained packet",
		)
	}
}

func TestH266_FragmentationEdgeCase(t *testing.T) {
	// Exacly large enough to fill two full FUs
	simplePacket := h266SingleNALUnitPacket{
		createTestH266Header(1, 1, 1, false, false),
		nil,
		make([]byte, 0),
	}

	for i := range 200 {
		simplePacket.payload = append(simplePacket.payload, uint8(i)) //nolint: gosec // idc
	}

	// (payload length / 2) + payloadHeader length + fuHeader length
	fragments, err := newH266FragmentationPackets(103, &simplePacket)
	assert.Nil(t, err)

	assert.Equal(t, 2, len(fragments), "Expected exactly two, completely full packets")

	// Exactly large enough to fill one FU

	simplePacket.payload = make([]byte, 0)
	for i := range 100 {
		simplePacket.payload = append(simplePacket.payload, uint8(i)) //nolint: gosec // idc
	}

	// payload length + payloadHeader length + fuHeader length
	fragments, err = newH266FragmentationPackets(103, &simplePacket)
	assert.NotNil(t, err)

	assert.Equal(t, 0, len(fragments), "Expected exactly one, completely full packets")
}

func TestH266_PacketParsing(t *testing.T) {
	testParser := func(packet []byte, withDONL bool, expected isH266Packet) {
		parsed, err := parseH266Packet(packet, withDONL)
		assert.Nil(t, err)
		assert.Equal(t, expected, parsed)
	}

	// nothingburger packet
	testParser(
		[]byte{0x00, 0x00, 1, 2, 3},
		false,
		&h266SingleNALUnitPacket{
			createTestH266Header(0, 0, 0, false, false),
			nil,
			[]byte{1, 2, 3},
		},
	)

	// nothingburger packet with DONL
	testDONL := uint16(123)
	testParser(
		[]byte{0x00, 0x00, 0, 123, 1, 2, 3},
		true,
		&h266SingleNALUnitPacket{
			createTestH266Header(0, 0, 0, false, false),
			&testDONL,
			[]byte{1, 2, 3},
		},
	)

	// aggregation packet, with 2 1 byte long packets
	testParser(
		[]byte{0x00, 0xe0, 0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		false,
		&h266AggregationPacket{
			createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
			nil,
			[]byte{0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		},
	)

	// aggregation packet, with 2 1 byte long packets, with DONL
	testParser(
		[]byte{0x00, 0xe0, 0x00, 123, 0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		true,
		&h266AggregationPacket{
			createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
			&testDONL,
			[]byte{0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		},
	)

	// fragmentation packet
	testParser(
		[]byte{0x00, 0xe8, 0x00, 0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		false,
		&h266FragmentationPacket{
			createTestH266Header(h266NaluFragmentationUnitType, 0, 0, false, false),
			newH266FragmentationUnitHeader(newH266NALUHeader(0x00, 0x01), false, false, false),
			nil,
			[]byte{0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		},
	)
}

func TestH266_PacketRoundtrip(t *testing.T) {
	testRoundtrip := func(packet isH266Packet, hasDONL bool) {
		packetized := packet.packetize(make([]byte, 0))
		parsed, err := parseH266Packet(packetized, hasDONL)
		assert.Nil(t, err)
		assert.Equal(t, packet, parsed)
	}

	// nothingburger packet
	testRoundtrip(
		&h266SingleNALUnitPacket{
			createTestH266Header(0, 0, 0, false, false),
			nil,
			[]byte{1, 2, 3},
		},
		false,
	)

	// nothingburger packet with DONL
	testDONL := uint16(123)
	testRoundtrip(
		&h266SingleNALUnitPacket{
			createTestH266Header(0, 0, 0, false, false),
			&testDONL,
			[]byte{1, 2, 3},
		},
		true,
	)

	// aggregation packet, with 2 1 byte long packets
	testRoundtrip(
		&h266AggregationPacket{
			createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
			nil,
			[]byte{0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		},
		false,
	)

	// aggregation packet, with 2 1 byte long packets, with DONL
	testRoundtrip(
		&h266AggregationPacket{
			createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
			&testDONL,
			[]byte{0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		},
		true,
	)

	// fragmentation packet, with 2 1 byte long packets
	testRoundtrip(
		&h266AggregationPacket{
			createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
			nil,
			[]byte{0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		},
		false,
	)

	// fragmentation packet, with 2 1 byte long packets, with DONL
	testRoundtrip(
		&h266AggregationPacket{
			createTestH266Header(h266NaluAggregationPacketType, 0, 0, false, false),
			&testDONL,
			[]byte{0x00, 0x01, 0x42, 0x00, 0x01, 0x42},
		},
		true,
	)
}

func TestH266Packetizer_Single(t *testing.T) {
	packetizer := H266Packetizer{}

	// type 1, 8 payload length NALU
	basicPacket := make([]byte, 0)
	basicPacket = append(basicPacket, annexbNALUStartCode...)
	header := createTestH266Header(1, 0, 0, false, false)
	basicPacket = binary.BigEndian.AppendUint16(basicPacket, uint16(header))
	payload := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	basicPacket = append(basicPacket, payload...)

	packets := packetizePayloads(t, &packetizer, 100, basicPacket)
	require.Len(t, packets, 1)
	assert.Equal(t, uint16(header), binary.BigEndian.Uint16(packets[0][0:2]), "Expected headers to match")
	assert.Equal(t, payload, packets[0][2:], "Expected payloads to match")
}

func TestH266PacketizeTo(t *testing.T) {
	var packetizer H266Packetizer
	dst := make([]byte, 12, 64)
	sample := rtp.MediaSample{Payload: []byte{
		0, 0, 1, 2, 0x0a, 1,
		0, 0, 1, 1, 0x11, 2,
		0, 0, 1, 0, 0x19, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11,
		0, 0, 1, 0, 0x09, 3,
	}}
	expected := [][]byte{
		{1, 0xe1, 0, 3, 2, 0x0a, 1, 0, 3, 1, 0x11, 2},
		{0, 0xe9, 0x83, 1, 2, 3, 4, 5, 6, 7, 8, 9},
		{0, 0xe9, 0x43, 10, 11},
		{0, 0x09, 3},
	}
	calls := 0
	err := packetizer.PacketizeTo(dst, sample, func(fragment rtp.PayloadFragment) error {
		require.Less(t, calls, len(expected))
		require.Equal(t, expected[calls], fragment.Payload)
		require.Same(t, &dst[0], &fragment.Payload[0])
		require.Equal(t, len(fragment.Payload), cap(fragment.Payload))
		require.Equal(t, calls == len(expected)-1, fragment.Marker)
		calls++

		return nil
	})
	require.NoError(t, err)
	require.Equal(t, len(expected), calls)

	calls = 0
	err = packetizer.PacketizeTo(dst, sample, func(rtp.PayloadFragment) error {
		calls++

		return io.ErrClosedPipe
	})
	require.ErrorIs(t, err, io.ErrClosedPipe)
	require.Equal(t, 1, calls)

	var collector fragmentCollector
	sample.Payload = []byte{0, 0x19, 1, 2}
	require.ErrorIs(t, packetizer.PacketizeTo(dst[:3], sample, collector.emit), io.ErrShortBuffer)
	require.Empty(t, collector.fragments)
}

func TestH266PacketizeToShortBufferRetry(t *testing.T) {
	var packetizer H266Packetizer
	var collector fragmentCollector
	dst := make([]byte, 4)
	sample := rtp.MediaSample{Payload: []byte{
		0, 0, 1, 0, 0x09, 1,
		0, 0, 1, 0, 0x11, 2,
		0, 0, 1, 0, 0x19, 3, 4,
	}}

	require.ErrorIs(t, packetizer.PacketizeTo(dst[:3], sample, collector.emit), io.ErrShortBuffer)
	require.Empty(t, collector.fragments)

	require.NoError(t, packetizer.PacketizeTo(dst, sample, collector.emit))
	require.Equal(t, []rtp.PayloadFragment{
		{Payload: []byte{0, 0x09, 1}},
		{Payload: []byte{0, 0x11, 2}},
		{Payload: []byte{0, 0x19, 3, 4}, Marker: true},
	}, collector.fragments)
}

func TestH266PacketizeToSmallNALUs(t *testing.T) {
	var packetizer H266Packetizer
	var collector fragmentCollector
	sample := rtp.MediaSample{Payload: []byte{
		0, 0, 1, 0, 0x09, 1,
		0, 0, 1, 0, 0xe1, 3, 4, // Skip aggregation packets.
		0, 0, 1, 0, 0x11, 2,
		0, 0, 1, 0, 0xe9, 5, 6, // Skip fragmentation units.
	}}

	require.NoError(t, packetizer.PacketizeTo(make([]byte, 3), sample, collector.emit))
	require.Equal(t, []rtp.PayloadFragment{
		{Payload: []byte{0, 0x09, 1}},
		{Payload: []byte{0, 0x11, 2}, Marker: true},
	}, collector.fragments)
}

func TestH266Packetizer_Aggregated(t *testing.T) {
	packetizer := H266Packetizer{}
	// type 0, 8 payload length
	basicPacket := make([]byte, 0)
	basicPacket = append(basicPacket, annexbNALUStartCode...)
	header := createTestH266Header(1, 0, 0, false, false)
	basicPacket = binary.BigEndian.AppendUint16(basicPacket, uint16(header))
	payload := []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	basicPacket = append(basicPacket, payload...)

	two := make([]byte, len(basicPacket)*2)
	copy(two, basicPacket)
	copy(two[len(basicPacket):], basicPacket)

	packets := packetizePayloads(t, &packetizer, 100, two)

	require.Len(t, packets, 1)
	aggregated := packets[0]
	parsedHeader := h266NALUHeader(binary.BigEndian.Uint16(aggregated[0:2]))

	assert.Equal(t, h266NaluAggregationPacketType, int(parsedHeader.Type()), "NALU header should be type 28")

	assert.Equal(
		t,
		h266NaluHeaderSize+len(payload),
		int(binary.BigEndian.Uint16(aggregated[2:4])),
		"Expected length to match",
	)
	assert.Equal(t, uint16(header), binary.BigEndian.Uint16(aggregated[4:6]), "Expected headers to match")
	assert.Equal(t, payload, aggregated[6:14], "Expected payloads to match")

	assert.Equal(
		t,
		h266NaluHeaderSize+len(payload),
		int(binary.BigEndian.Uint16(aggregated[14:16])),
		"Expected length to match",
	)
	assert.Equal(t, uint16(header), binary.BigEndian.Uint16(aggregated[16:18]), "Expected headers to match")
	assert.Equal(t, payload, aggregated[18:], "Expected payloads to match")
}

func TestH266Packetizer_Fragmented(t *testing.T) {
	initSequence := []byte{0x00, 0x00, 0x00, 0x01, 0x00}

	packetizer := H266Packetizer{}
	// type 0, 50 payload length
	bigPacket := make([]byte, 0)
	bigPacket = append(bigPacket, initSequence...)
	header := createTestH266Header(1, 0, 0, false, false)

	bigPacket = binary.BigEndian.AppendUint16(bigPacket, uint16(header))

	payload := make([]byte, 0)
	for range 50 {
		payload = append(payload, 0xff)
	}
	bigPacket = append(bigPacket, payload...)

	packets := packetizePayloads(t, &packetizer, 50, bigPacket)

	require.Len(t, packets, 2)
	parsedHeader := h266NALUHeader(binary.BigEndian.Uint16(packets[0][0:2]))

	assert.Equal(t, h266NaluFragmentationUnitType, int(parsedHeader.Type()), "NALU header should be type 28")
	assert.True(t, H265FragmentationUnitHeader(packets[0][2]).S(), "First FU header should be S")
	assert.True(t, H265FragmentationUnitHeader(packets[1][2]).E(), "Second FU header should be E")
}

func TestH266Depacketizer_Roundtrip(t *testing.T) {
	testDepacketizer := func(packets [][]byte, expected []isH266Packet, withDonl bool) {
		depacketizer := H266Depacketizer{
			hasDonl: withDonl,
		}
		output := make([]isH266Packet, 0)
		for _, packet := range packets {
			p, err := depacketizer.Unmarshal(packet)
			assert.Nil(t, err)

			if p == nil {
				continue
			}

			for b := range nalus(p) {
				parsed, err := parseH266Packet(b, false)
				assert.Nil(t, err)
				if err != nil {
					continue
				}
				output = append(output, parsed)
			}
		}
		assert.Equal(t, expected, output)
	}

	testDonl := uint16(100)
	testDonl2 := uint16(101)

	// Single NAL

	basicPacket := &h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 0, false, false),
		nil,
		[]byte{0xff, 0xff, 0xff},
	}

	testDepacketizer([][]byte{basicPacket.packetize(make([]byte, 0))}, []isH266Packet{basicPacket}, false)

	// with DONL

	basicPacket.donl = &testDonl
	packetized := basicPacket.packetize(make([]byte, 0))
	basicPacket.donl = nil

	testDepacketizer([][]byte{packetized}, []isH266Packet{basicPacket}, true)

	// Multiple NALs aggregated

	firstPacket := &h266SingleNALUnitPacket{
		createTestH266Header(0, 0, 0, false, false),
		nil,
		[]byte{0xff, 0xff, 0xff},
	}

	secondPacket := &h266SingleNALUnitPacket{
		createTestH266Header(1, 2, 3, true, true),
		nil,
		[]byte{0x67, 0x67, 0x67},
	}

	aggregation, err := newH266AggregationPacket([]h266SingleNALUnitPacket{*firstPacket, *secondPacket})
	assert.Nil(t, err)
	aggregationPacketized := aggregation.packetize(make([]byte, 0))

	testDepacketizer([][]byte{aggregationPacketized}, []isH266Packet{firstPacket, secondPacket}, false)

	// with DONL

	firstPacket.donl = &testDonl
	secondPacket.donl = &testDonl2

	donlAggregation, err := newH266AggregationPacket([]h266SingleNALUnitPacket{*firstPacket, *secondPacket})
	assert.Nil(t, err)
	donlAggregationPacketized := donlAggregation.packetize(make([]byte, 0))

	firstPacket.donl = nil
	secondPacket.donl = nil

	testDepacketizer([][]byte{donlAggregationPacketized}, []isH266Packet{firstPacket, secondPacket}, true)

	// Large NAL that gets fragmented

	largePacket := &h266SingleNALUnitPacket{
		createTestH266Header(1, 1, 1, false, false),
		nil,
		make([]byte, 0),
	}
	for i := range 512 {
		largePacket.payload = append(largePacket.payload, uint8(i)) // nolint:gosec
	}

	fragments, err := newH266FragmentationPackets(100, largePacket)
	assert.Nil(t, err)

	fragmentsPacketized := make([][]byte, 0)

	for _, f := range fragments {
		fragmentsPacketized = append(fragmentsPacketized, f.packetize(make([]byte, 0)))
	}

	testDepacketizer(fragmentsPacketized, []isH266Packet{largePacket}, false)

	// with DONL

	largePacket.donl = &testDonl

	donlFragments, err := newH266FragmentationPackets(100, largePacket)
	assert.Nil(t, err)

	donlFragmentsPacketized := make([][]byte, 0)

	for _, f := range donlFragments {
		donlFragmentsPacketized = append(donlFragmentsPacketized, f.packetize(make([]byte, 0)))
	}

	largePacket.donl = nil

	testDepacketizer(donlFragmentsPacketized, []isH266Packet{largePacket}, true)
}

func TestH266DepacketizeRetainedNALFragments(t *testing.T) {
	testRetainedNALFragments(t, &H266Depacketizer{}, []byte{0x00, 0xe9}, []byte{0x00, 0x09})
}
