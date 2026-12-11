// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"encoding/binary"

	"github.com/pion/rtp/v3"
	"github.com/pion/rtp/v3/codecs/av1/obu"
)

const (
	av1ZMask     = byte(0b10000000)
	av1ZBitshift = 7

	av1YMask     = byte(0b01000000)
	av1YBitshift = 6

	av1WMask     = byte(0b00110000)
	av1WBitshift = 4

	av1NMask     = byte(0b00001000)
	av1NBitshift = 3
)

// AV1Metadata can be supplied as rtp.MediaSample.Metadata for one AV1 temporal
// unit. NewCodedVideoSequence sets N on the first packet as specified in the
// AV1 RTP payload format, section 4.4. Without metadata the payloader retains
// its sequence-header OBU detection.
type AV1Metadata struct {
	NewCodedVideoSequence bool
}

// AV1Payloader payloads AV1 packets.
type AV1Payloader struct{}

// PacketizeTo reads one temporal unit in AV1 low-overhead bitstream format.
// It writes successive RTP payloads to dst, marking the last packet.
func (p *AV1Payloader) PacketizeTo(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	metadata, ok := sample.Metadata.(AV1Metadata)
	if sample.Metadata != nil && !ok {
		return errAV1Metadata
	}
	// An aggregation header and at least one byte of OBU data must fit.
	if len(dst) < 2 && len(sample.Payload) > 0 {
		return errPayloadBudget
	}
	// Check the entire temporal unit before exposing any fragments to emit.
	for payload := sample.Payload; len(payload) > 0; {
		_, rest, err := readAV1OBU(payload)
		if err != nil {
			return err
		}
		payload = rest
	}

	w := av1PacketWriter{
		videoWriter: videoWriter{dst: dst, emit: emit},
		metadata:    metadata,
		hasMetadata: ok,
	}

	return p.writeOBUs(&w, sample.Payload)
}

// Keep the header separate to omit the size field without copying the OBU body.
type av1OBU struct {
	header     [2]byte
	headerSize int
	payload    []byte
}

func (o av1OBU) kind() obu.Type {
	return obu.Type((o.header[0] >> 3) & 0x0f)
}

// readAV1OBU reads one low-overhead bitstream OBU from nonempty data.
func readAV1OBU(data []byte) (av1OBU, []byte, error) {
	if data[0]&0x80 != 0 {
		return av1OBU{}, nil, obu.ErrInvalidOBUHeader
	}
	element := av1OBU{headerSize: 1}
	if data[0]&0x04 != 0 {
		if len(data) < 2 {
			return av1OBU{}, nil, obu.ErrShortHeader
		}
		element.headerSize++
	}
	copy(element.header[:], data[:element.headerSize])
	data = data[element.headerSize:]
	if element.header[0]&0x02 == 0 {
		element.payload = data

		return element, nil, nil
	}

	// AV1 limits leb128() to eight bytes.
	size, n := binary.Uvarint(data)
	if n <= 0 || n > 8 {
		return av1OBU{}, nil, obu.ErrFailedToReadLEB128
	}
	data = data[n:]
	if size > uint64(len(data)) {
		return av1OBU{}, nil, errShortPacket
	}
	element.header[0] &^= 0x02 // Clear obu_has_size_field for RTP.
	element.payload = data[:size]

	return element, data[size:], nil
}

type av1PacketWriter struct {
	videoWriter
	metadata    AV1Metadata
	hasMetadata bool
	elements    int
}

func (p *AV1Payloader) writeOBUs(writer *av1PacketWriter, payload []byte) error { //nolint:cyclop
	// Keep one OBU pending so the final element of a packet can omit its length.
	var pending av1OBU
	startPacket, boundary := false, false
	layer := -1
	for len(payload) > 0 {
		element, rest, err := readAV1OBU(payload)
		if err != nil {
			return err
		}
		payload = rest
		kind := element.kind()
		if kind == obu.OBUPadding || kind == obu.OBUTileList {
			continue
		}
		if kind == obu.OBUTemporalDelimiter || kind == obu.OBUSequenceHeader {
			boundary = true
		}
		if kind == obu.OBUTemporalDelimiter {
			continue
		}

		// All extension headers in an RTP packet must have the same
		// temporal_id and spatial_id (AV1 RTP payload format, section 5).
		hasExtension := element.headerSize == 2
		nextLayer := int(element.header[1] >> 3)
		if hasExtension && layer >= 0 && layer != nextLayer {
			boundary = true
		}
		if pending.headerSize != 0 {
			if err := p.appendOBU(writer, pending, startPacket, boundary); err != nil {
				return err
			}
		}
		if boundary {
			layer = -1
		}
		if hasExtension {
			layer = nextLayer
		}
		pending, startPacket, boundary = element, boundary, false
	}
	if pending.headerSize != 0 {
		if err := p.appendOBU(writer, pending, startPacket, true); err != nil {
			return err
		}
	}

	return writer.finish()
}

func (w *av1PacketWriter) startPacket(sequence, continuation bool) error {
	if w.hasMetadata {
		sequence = w.n == 0 && w.metadata.NewCodedVideoSequence
	}
	header, err := w.next(1)
	if err != nil {
		return err
	}
	w.elements = 0
	header[0] = 0
	if sequence {
		header[0] |= av1NMask
	}
	if continuation {
		header[0] |= av1ZMask
	}

	return nil
}

func (p *AV1Payloader) appendOBU(writer *av1PacketWriter, element av1OBU, startPacket, last bool) error {
	if writer.n == 0 || writer.n == len(writer.dst) || startPacket {
		if err := writer.startPacket(element.kind() == obu.OBUSequenceHeader, false); err != nil {
			return err
		}
	}

	header, body := element.header[:element.headerSize], element.payload
	for {
		size := len(header) + len(body)
		n := p.writeElementLength(writer, size, last)
		dst := writer.dst[writer.n : writer.n+n]
		copied := copy(dst, header)
		copy(dst[copied:], body)
		writer.n += n
		writer.elements++
		if n == size {
			return nil
		}
		header, body = header[copied:], body[n-copied:]
		if n > 0 {
			writer.dst[0] |= av1YMask
		}
		if err := writer.startPacket(false, n > 0); err != nil {
			return err
		}
	}
}

// writeElementLength encodes the length and returns how much of this OBU fits.
func (p *AV1Payloader) writeElementLength(writer *av1PacketWriter, size int, last bool) int {
	free := len(writer.dst) - writer.n
	if (last || size >= free) && writer.elements < 3 {
		// W counts up to three elements, omitting the last length field.
		writer.dst[0] |= byte((writer.elements+1)&0x03) << av1WBitshift

		return min(size, free)
	}
	// The length field and the first byte must fit together.
	if free < 2 {
		return 0
	}
	n := p.computeWriteSize(min(size, free), free)
	writer.n += binary.PutUvarint(writer.dst[writer.n:], uint64(n)) //nolint:gosec // n is a nonnegative fragment length.

	return n
}

// Measure the maximum write size for a payload with leb128 encoding added.
func (p *AV1Payloader) computeWriteSize(wantToWrite, canWrite int) int {
	leb128Size, isAtEdge := p.leb128Size(wantToWrite)
	if canWrite >= wantToWrite+leb128Size {
		return wantToWrite
	}

	// Handle edge case where subtracting one from the leb128 size
	// results in a smaller leb128 size that can fit in the remaining space.
	if isAtEdge && canWrite >= wantToWrite+leb128Size-1 {
		return wantToWrite - 1
	}

	return wantToWrite - leb128Size
}

func (p *AV1Payloader) leb128Size(leb128 int) (size int, isAtEge bool) {
	switch {
	case leb128 >= 268435456: // 2^28
		return 5, leb128 == 268435456
	case leb128 >= 2097152: // 2^21
		return 4, leb128 == 2097152
	case leb128 >= 16384: // 2^14
		return 3, leb128 == 16384
	case leb128 >= 128: // 2^7
		return 2, leb128 == 128
	default:
		return 1, false
	}
}

// AV1Packet represents a depacketized AV1 RTP Packet
/*
*  0 1 2 3 4 5 6 7
* +-+-+-+-+-+-+-+-+
* |Z|Y| W |N|-|-|-|
* +-+-+-+-+-+-+-+-+
**/
// https://aomediacodec.github.io/av1-rtp-spec/#44-av1-aggregation-header
//
// Deprecated: Use AV1Depacketizer instead.
type AV1Packet struct {
	// Z: MUST be set to 1 if the first OBU element is an
	//    OBU fragment that is a continuation of an OBU fragment
	//    from the previous packet, and MUST be set to 0 otherwise.
	Z bool

	// Y: MUST be set to 1 if the last OBU element is an OBU fragment
	//    that will continue in the next packet, and MUST be set to 0 otherwise.
	Y bool

	// W: two bit field that describes the number of OBU elements in the packet.
	//    This field MUST be set equal to 0 or equal to the number of OBU elements
	//    contained in the packet. If set to 0, each OBU element MUST be preceded by
	//    a length field. If not set to 0 (i.e., W = 1, 2 or 3) the last OBU element
	//    MUST NOT be preceded by a length field. Instead, the length of the last OBU
	//    element contained in the packet can be calculated as follows:
	// Length of the last OBU element =
	//    length of the RTP payload
	//  - length of aggregation header
	//  - length of previous OBU elements including length fields
	W byte

	// N: MUST be set to 1 if the packet is the first packet of a coded video sequence, and MUST be set to 0 otherwise.
	N bool

	// Each AV1 RTP Packet is a collection of OBU Elements. Each OBU Element may be a full OBU, or just a fragment of one.
	// AV1Frame provides the tools to construct a collection of OBUs from a collection of OBU Elements
	OBUElements [][]byte

	// zeroAllocation prevents populating the OBUElements field
	zeroAllocation bool
}

// Unmarshal parses the passed byte slice and stores the result in the AV1Packet this method is called upon.
func (p *AV1Packet) Unmarshal(payload []byte) ([]byte, error) {
	if payload == nil {
		return nil, errNilPacket
	} else if len(payload) < 2 {
		return nil, errShortPacket
	}

	p.Z = ((payload[0] & av1ZMask) >> av1ZBitshift) != 0
	p.Y = ((payload[0] & av1YMask) >> av1YBitshift) != 0
	p.N = ((payload[0] & av1NMask) >> av1NBitshift) != 0
	p.W = (payload[0] & av1WMask) >> av1WBitshift

	if p.Z && p.N {
		return nil, errIsKeyframeAndFragment
	}

	if !p.zeroAllocation {
		obuElements, err := p.parseBody(payload[1:])
		if err != nil {
			return nil, err
		}
		p.OBUElements = obuElements
	}

	return payload[1:], nil
}

func (p *AV1Packet) parseBody(payload []byte) ([][]byte, error) {
	if p.OBUElements != nil {
		return p.OBUElements, nil
	}

	obuElements := [][]byte{}

	var obuElementLength, bytesRead uint
	currentIndex := uint(0)
	for i := 1; ; i++ {
		if currentIndex == uint(len(payload)) {
			break
		}

		// If W bit is set the last OBU Element will have no length header
		if byte(i) == p.W {
			bytesRead = 0
			obuElementLength = uint(len(payload)) - currentIndex
		} else {
			var err error
			obuElementLength, bytesRead, err = obu.ReadLeb128(payload[currentIndex:])
			if err != nil {
				return nil, err
			}
		}

		currentIndex += bytesRead
		if uint(len(payload)) < currentIndex+obuElementLength {
			return nil, errShortPacket
		}
		obuElements = append(obuElements, payload[currentIndex:currentIndex+obuElementLength])
		currentIndex += obuElementLength
	}

	return obuElements, nil
}
