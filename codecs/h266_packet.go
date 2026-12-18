// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"encoding/binary"
	"errors"
	"slices"

	"github.com/pion/rtp/v3"
)

var (
	errNalCorrupted                  = errors.New("NAL could not be parsed to one of known types")
	errInvalidNalType                = errors.New("NAL types 28 and 29 are reserved for RTP streams")
	errPacketTooLarge                = errors.New("packet passed in is larger than 65535 bytes")
	errNotEnoughPackets              = errors.New("aggregation and fragmentation packets requires at least 2 packets")
	errFirstFragmentationUnitMissing = errors.New("expecting the first fragmentation packet")
	errLastFragmentationUnitMissing  = errors.New("expecting the last fragmentation packet")
)

const (
	// sizeof(uint16).
	h266NaluHeaderSize = 2
	// sizeof(uint16).
	h266NaluDonlSize = 2
	// https://datatracker.ietf.org/doc/html/rfc9328#section-4.3.2
	h266NaluAggregationPacketType = 28
	// https://datatracker.ietf.org/doc/html/rfc9328#section-4.3.3
	h266NaluFragmentationUnitType   = 29
	h266FragmentationUnitHeaderSize = 1
)

type isH266Packet interface {
	isH266Packet()
	// write the packet in its wire format
	packetize([]byte) []byte
}

// h266NALUHeader is an H266 NAL Unit Header.
// https://datatracker.ietf.org/doc/html/rfc9328#section-1.1.4
//
//	+---------------+---------------+
//	|0|1|2|3|4|5|6|7|0|1|2|3|4|5|6|7|
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|F|Z| LayerID   |  Type   | TID |
//	+---------------+---------------+
type h266NALUHeader uint16

func newH266NALUHeader(highByte, lowByte uint8) h266NALUHeader {
	return h266NALUHeader((uint16(highByte) << 8) | uint16(lowByte))
}

// F is the forbidden bit, should always be 0.
func (h h266NALUHeader) F() bool {
	return (uint16(h) >> 15) != 0
}

// Z is a reserved bit, should always be 0.
func (h h266NALUHeader) Z() bool {
	const mask = 0b01000000 << 8

	return (uint16(h) & mask) != 0
}

// Type of NAL Unit.
func (h h266NALUHeader) Type() uint8 {
	const mask = 0b11111000

	return uint8((h & mask) >> 3) // nolint: gosec // G115 false positive
}

// IsTypeVCLUnit returns whether or not the NAL Unit type is a VCL NAL unit.
func (h h266NALUHeader) IsTypeVCLUnit() bool {
	// Section 7.4.2.2 http://www.itu.int/rec/T-REC-H.266
	return (h.Type() <= 11)
}

func (h h266NALUHeader) LayerID() uint8 {
	// 00111111 00000000
	const mask = 0b00111111 << 8

	return uint8((uint16(h) & mask) >> 8) // nolint: gosec // G115 false positive
}

func (h h266NALUHeader) TID() uint8 {
	const mask = 0b00000111

	return uint8(uint16(h) & mask) // nolint: gosec // G115 false positive
}

// IsAggregationPacket returns whether or not the packet is an Aggregation packet.
func (h h266NALUHeader) IsAggregationPacket() bool {
	return h.Type() == h266NaluAggregationPacketType
}

// IsFragmentationUnit returns whether or not the packet is a Fragmentation Unit packet.
func (h h266NALUHeader) IsFragmentationUnit() bool {
	return h.Type() == h266NaluFragmentationUnitType
}

// h266SingleNALUnitPacket represents a NALU packet, containing exactly one NAL unit.
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|           PayloadHdr          |      DONL (conditional)       |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                                                               |
//	|                  NAL unit payload data                        |
//	|                                                               |
//	|                               +-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                               :...OPTIONAL RTP padding        |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Reference: https://datatracker.ietf.org/doc/html/rfc7798#section-4.4.1
type h266SingleNALUnitPacket struct {
	// payloadHeader is the header of the H266 packet.
	payloadHeader h266NALUHeader
	// donl is a 16-bit field, that may or may not be present.
	donl *uint16
	// payload of the NAL unit.
	payload []byte
}

func (p h266SingleNALUnitPacket) isH266Packet() {}

func (p *h266SingleNALUnitPacket) packetize(buf []byte) []byte {
	buf = binary.BigEndian.AppendUint16(buf, uint16(p.payloadHeader))

	if p.donl != nil {
		buf = binary.BigEndian.AppendUint16(buf, *p.donl)
	}

	buf = append(buf, p.payload...)

	return buf
}

// Aggregation Packet implementation

// h266AggregationPacket is a single H266 aggregation packet.
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|    PayloadHdr (Type=28)       |                               |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+                               |
//	|                                                               |
//	|             two or more aggregation units                     |
//	|                                                               |
//	|                               +-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                               :...OPTIONAL RTP padding        |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Reference: https://datatracker.ietf.org/doc/html/rfc9328#section-4.3.2
type h266AggregationPacket struct {
	payloadHeader h266NALUHeader
	donl          *uint16
	payload       []byte
}

func h266AggregationHeader(first, next h266NALUHeader) h266NALUHeader {
	header := uint16(h266NaluAggregationPacketType << 3)
	header |= uint16(min(first.LayerID(), next.LayerID())) << 8
	header |= uint16(min(first.TID(), next.TID()))
	if first.F() || next.F() {
		header |= 1 << 15
	}

	return h266NALUHeader(header)
}

func splitH266AggregationPacket(packet h266AggregationPacket) ([]h266SingleNALUnitPacket, error) {
	curDonl := packet.donl
	packets := make([]h266SingleNALUnitPacket, 0)
	payload := packet.payload
	for len(payload) > 0 {
		if len(payload) < 2 {
			return nil, errShortPacket
		}
		curLen := binary.BigEndian.Uint16(payload)
		if len(payload[2:]) < int(curLen) {
			return nil, errShortPacket
		}

		parsed, err := parseH266Packet(payload[2:2+curLen], false)
		if err != nil {
			return nil, err
		}
		p, ok := parsed.(*h266SingleNALUnitPacket)
		if !ok {
			return nil, errInvalidNalType
		}
		if curDonl != nil {
			nextDonl := *curDonl + 1
			p.donl = curDonl
			curDonl = &nextDonl
		}
		packets = append(packets, *p)
		payload = payload[2+curLen:]
	}
	if len(packets) < 2 {
		return nil, errNotEnoughPackets
	}

	return packets, nil
}

func (p *h266AggregationPacket) isH266Packet() {}

func (p *h266AggregationPacket) packetize(buf []byte) []byte {
	buf = binary.BigEndian.AppendUint16(buf, uint16(p.payloadHeader))

	if p.donl != nil {
		buf = binary.BigEndian.AppendUint16(buf, *p.donl)
	}

	buf = append(buf, p.payload...)

	return buf
}

// Fragmentation Unit implementation

// h266FragmentationUnitHeader is the header for each H266FragmentationPacket.
//
//	+---------------+
//	|0|1|2|3|4|5|6|7|
//	+-+-+-+-+-+-+-+-+
//	|S|E|P|  FuType |
//	+---------------+
type h266FragmentationUnitHeader uint8

func newH266FragmentationUnitHeader(
	payloadHeader h266NALUHeader,
	s, e, p bool, //nolint:unparam
) h266FragmentationUnitHeader {
	header := payloadHeader.Type()
	if s {
		header |= 0b1 << 7
	}
	if e {
		header |= 0b1 << 6
	}
	if p {
		header |= 0b1 << 5
	}

	return h266FragmentationUnitHeader(header)
}

// S represents the start of a fragmented NAL unit.
func (h h266FragmentationUnitHeader) S() bool {
	const mask = 0b10000000

	return (h & mask) != 0
}

// E represents the end of a fragmented NAL unit.
func (h h266FragmentationUnitHeader) E() bool {
	const mask = 0b01000000

	return (h & mask) != 0
}

// P indicates the last FU of the last VCL NAL unit of a coded picture.
func (h h266FragmentationUnitHeader) P() bool {
	const mask = 0b00100000

	return (h & mask) != 0
}

// FuType MUST be equal to the field Type of the fragmented NAL unit.
func (h h266FragmentationUnitHeader) FuType() uint8 {
	const mask = 0b00011111

	return uint8(h) & mask
}

// h266FragmentationPacket is a single H266 Fragmentation Unit.
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   PayloadHdr (Type=29)        |   FU header   | DONL (cond)   |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-|
//	|   DONL (cond) |                                               |
//	|-+-+-+-+-+-+-+-+                                               |
//	|                         FU payload                            |
//	|                                                               |
//	|                               +-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                               :...OPTIONAL RTP padding        |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Reference: https://datatracker.ietf.org/doc/html/rfc9328#section-4.3.3
type h266FragmentationPacket struct {
	payloadHeader h266NALUHeader
	fuHeader      h266FragmentationUnitHeader
	donl          *uint16
	payload       []byte
}

// Replaces the original header's type with 29, while keeping other fields.
func newH266FragmentationPacketHeader(payloadHeader h266NALUHeader) h266NALUHeader {
	typeMask := ^uint16(0b11111000)

	return h266NALUHeader((uint16(payloadHeader) & typeMask) | (h266NaluFragmentationUnitType << 3))
}

// Replaces the FU's payload header's type with the FU Header's type, while keeping other fields.
func rebuildH266FragmentationPacketHeader(
	payloadHeader h266NALUHeader,
	fuHeader h266FragmentationUnitHeader,
) h266NALUHeader {
	typeMask := ^uint16(0b11111000)
	origType := uint8(fuHeader) & 0b00011111

	return h266NALUHeader((uint16(payloadHeader) & typeMask) | (uint16(origType) << 3))
}

func emitH266Fragments(mtu int, packet h266SingleNALUnitPacket, emit func(h266FragmentationPacket) error) error {
	bodySize := mtu - h266NaluHeaderSize - h266FragmentationUnitHeaderSize
	if packet.donl != nil {
		bodySize -= h266NaluDonlSize
	}
	if bodySize <= 0 {
		return errPayloadBudget
	}
	if len(packet.payload) <= bodySize {
		return errShortPacket
	}

	fragment := h266FragmentationPacket{
		payloadHeader: newH266FragmentationPacketHeader(packet.payloadHeader),
		donl:          packet.donl,
	}
	for offset := 0; offset < len(packet.payload); {
		size := min(bodySize, len(packet.payload)-offset)
		fragment.payload = packet.payload[offset : offset+size]
		fragment.fuHeader = newH266FragmentationUnitHeader(packet.payloadHeader, offset == 0, offset+size == len(packet.payload), false)
		if err := emit(fragment); err != nil {
			return err
		}
		fragment.donl = nil
		offset += size
	}

	return nil
}

func rebuildH266FragmentationPackets(packets []h266FragmentationPacket) (*h266SingleNALUnitPacket, error) {
	if len(packets) < 2 {
		return nil, errNotEnoughPackets
	}

	if !packets[0].fuHeader.S() {
		return nil, errFirstFragmentationUnitMissing
	}
	if !packets[len(packets)-1].fuHeader.E() {
		return nil, errLastFragmentationUnitMissing
	}

	payload := make([]byte, 0)
	for _, fu := range packets {
		payload = append(payload, fu.payload...)
	}

	rebuilt := h266SingleNALUnitPacket{
		payloadHeader: rebuildH266FragmentationPacketHeader(packets[0].payloadHeader, packets[0].fuHeader),
		donl:          packets[0].donl,
		payload:       payload,
	}

	return &rebuilt, nil
}

func (p *h266FragmentationPacket) isH266Packet() {}

func (p *h266FragmentationPacket) packetize(buf []byte) []byte {
	buf = binary.BigEndian.AppendUint16(buf, uint16(p.payloadHeader))
	buf = append(buf, uint8(p.fuHeader))

	if p.donl != nil {
		buf = binary.BigEndian.AppendUint16(buf, *p.donl)
	}

	buf = append(buf, p.payload...)

	return buf
}

func parseH266Packet(buf []byte, hasDonl bool) (isH266Packet, error) { // nolint:cyclop
	if buf == nil {
		return nil, errNilPacket
	}
	minLength := h266NaluHeaderSize
	payloadStart := h266NaluHeaderSize
	donlStart := h266NaluHeaderSize

	if hasDonl {
		payloadStart += h266NaluDonlSize
		minLength += h266NaluDonlSize
	}

	if len(buf) < minLength {
		return nil, errShortPacket
	}

	header := newH266NALUHeader(buf[0], buf[1])

	// take into account FuPacket
	if header.IsFragmentationUnit() {
		payloadStart += 1
		donlStart += 1
		minLength += 1
	}

	if len(buf) < minLength {
		return nil, errShortPacket
	}

	var donl *uint16
	if hasDonl {
		donlVal := binary.BigEndian.Uint16(buf[donlStart : donlStart+2])
		donl = &donlVal
	}

	switch {
	case header.IsAggregationPacket():
		packet := &h266AggregationPacket{
			payloadHeader: header,
			donl:          donl,
			payload:       buf[payloadStart:],
		}

		return packet, nil
	case header.IsFragmentationUnit():
		packet := &h266FragmentationPacket{
			payloadHeader: header,
			fuHeader:      h266FragmentationUnitHeader(buf[2]),
			donl:          donl,
			payload:       buf[payloadStart:],
		}

		return packet, nil
	default:
		packet := &h266SingleNALUnitPacket{
			payloadHeader: header,
			donl:          donl,
			payload:       buf[payloadStart:],
		}

		return packet, nil
	}
}

type H266Depacketizer struct {
	unit        accessUnit
	discardUnit bool
	hasDonl     bool
	partials    []h266FragmentationPacket
}

// Depacketize consumes an ordered RTP packet and emits complete Annex B access units.
func (d *H266Depacketizer) Depacketize(packet *rtp.Packet, emit func(rtp.MediaUnit) error) error {
	return d.unit.push(packet, d, emit)
}

func (d *H266Depacketizer) decodeFragment(payload []byte) ([]byte, bool, error) {
	if d.discardUnit {
		return nil, true, nil
	}
	packet, err := d.parsePacket(payload)
	if err != nil {
		return nil, false, err
	}
	if !d.validFragment(packet) {
		d.discardUnit = true

		return nil, true, nil
	}
	media, err := d.assemble(packet)

	return media, len(d.partials) != 0, err
}

func (d *H266Depacketizer) validFragment(packet isH266Packet) bool {
	fragment, ok := packet.(*h266FragmentationPacket)
	if !ok {
		return len(d.partials) == 0
	}
	if len(fragment.payload) == 0 {
		return false
	}
	if len(d.partials) == 0 {
		return fragment.fuHeader.S() && !fragment.fuHeader.E()
	}
	first := d.partials[0]

	return !fragment.fuHeader.S() && fragment.payloadHeader == first.payloadHeader &&
		fragment.fuHeader.FuType() == first.fuHeader.FuType()
}

// Reset discards incomplete H.266 access units and NAL fragments.
func (d *H266Depacketizer) Reset() {
	d.unit = accessUnit{}
	d.discardUnit = false
	d.partials = nil
}

func (d *H266Depacketizer) parsePacket(payload []byte) (isH266Packet, error) {
	parseDonl := d.hasDonl
	if parseDonl && len(d.partials) != 0 && len(payload) >= h266NaluHeaderSize {
		parseDonl = !newH266NALUHeader(payload[0], payload[1]).IsFragmentationUnit()
	}

	return parseH266Packet(payload, parseDonl)
}

func (d *H266Depacketizer) Unmarshal(packet []byte) ([]byte, error) {
	parsed, err := d.parsePacket(packet)
	if err != nil {
		return nil, err
	}

	return d.assemble(parsed)
}

func (d *H266Depacketizer) assemble(parsed isH266Packet) ([]byte, error) {
	output := make([]byte, 0)

	fragment, ok := parsed.(*h266FragmentationPacket)

	if ok { // nolint:nestif
		if fragment.fuHeader.E() {
			d.partials = append(d.partials, *fragment)
			output = append(output, annexbNALUStartCode...)

			rebuilt, err := rebuildH266FragmentationPackets(d.partials)
			if err != nil {
				return nil, err
			}
			rebuilt.donl = nil
			output = rebuilt.packetize(output)
			d.partials = d.partials[:0]

			return output, nil
		} else {
			// discard lost partial fragments
			if fragment.fuHeader.S() {
				d.partials = d.partials[:0]
			} else if len(d.partials) == 0 {
				return nil, errExpectFragmentationStartUnit
			}

			fragment.payload = slices.Clone(fragment.payload)
			d.partials = append(d.partials, *fragment)

			return nil, nil
		}
	}

	d.partials = d.partials[:0]

	aggregation, ok := parsed.(*h266AggregationPacket)
	if ok {
		aggregated, err := splitH266AggregationPacket(*aggregation)
		if err != nil {
			return nil, err
		}
		for _, p := range aggregated {
			output = append(output, annexbNALUStartCode...)
			p.donl = nil
			output = p.packetize(output)
		}

		return output, nil
	}

	output = append(output, annexbNALUStartCode...)
	single, ok := parsed.(*h266SingleNALUnitPacket)
	if !ok {
		return nil, errNalCorrupted
	}

	single.donl = nil
	output = single.packetize(output)

	return output, nil
}

// H266Packetizer packetizes H.266 access units.
type H266Packetizer struct{}

// PacketizeTo writes one H.266 access unit into dst, marking its last packet.
func (*H266Packetizer) PacketizeTo(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	size, err := videoPayloadSize(dst, sample)
	if err != nil {
		return err
	}
	// If a FU cannot fit, check the entire access unit before emitting.
	if size <= h266NaluHeaderSize+h266FragmentationUnitHeaderSize {
		if err = packetizeH266(dst, sample.Payload, func(rtp.PayloadFragment) error { return nil }); err != nil {
			return err
		}
	}

	return packetizeH266(dst[:size:size], sample.Payload, emit)
}

func packetizeH266(dst, payload []byte, emit func(rtp.PayloadFragment) error) error {
	writer := videoWriter{dst: dst, emit: emit}
	for nalu := range nalus(payload) {
		if len(nalu) < h266NaluHeaderSize {
			continue
		}
		header := h266NALUHeader(binary.BigEndian.Uint16(nalu))
		if header.IsAggregationPacket() || header.IsFragmentationUnit() {
			continue
		}
		packet := h266SingleNALUnitPacket{payloadHeader: header, payload: nalu[h266NaluHeaderSize:]}
		if err := writeH266NALU(&writer, packet); err != nil {
			return err
		}
	}

	return writer.finish()
}

func writeH266NALU(writer *videoWriter, packet h266SingleNALUnitPacket) error {
	write := func(size int, packetize func([]byte) []byte) error {
		dst, err := writer.next(size)
		if err == nil {
			packetize(dst[:0])
		}

		return err
	}
	size := h266NaluHeaderSize + len(packet.payload)
	if size > len(writer.dst) {
		return emitH266Fragments(len(writer.dst), packet, func(fragment h266FragmentationPacket) error {
			return write(h266NaluHeaderSize+h266FragmentationUnitHeaderSize+len(fragment.payload), fragment.packetize)
		})
	}

	if writer.n > 0 {
		previous := h266NALUHeader(binary.BigEndian.Uint16(writer.dst))
		if !previous.IsFragmentationUnit() && writer.appendAggregationUnit(uint16(packet.payloadHeader), packet.payload, previous.IsAggregationPacket()) {
			binary.BigEndian.PutUint16(writer.dst, uint16(h266AggregationHeader(previous, packet.payloadHeader)))

			return nil
		}
	}

	return write(size, packet.packetize)
}
