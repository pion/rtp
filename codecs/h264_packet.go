// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"iter"

	"github.com/pion/rtp/v3"
)

// H264Payloader payloads H264 packets.
type H264Payloader struct {
	spsNalu, ppsNalu []byte
	DisableStapA     bool
}

const (
	stapaNALUType  = 24
	fuaNALUType    = 28
	fubNALUType    = 29
	spsNALUType    = 7
	ppsNALUType    = 8
	audNALUType    = 9
	fillerNALUType = 12

	fuaHeaderSize       = 2
	stapaHeaderSize     = 1
	stapaNALULengthSize = 2

	naluTypeBitmask   = 0x1F
	naluRefIdcBitmask = 0x60
	fuStartBitmask    = 0x80
	fuEndBitmask      = 0x40

	outputStapAHeader = 0x78
)

// nolint:gochecknoglobals
var (
	naluStartCode       = []byte{0x00, 0x00, 0x01}
	annexbNALUStartCode = []byte{0x00, 0x00, 0x00, 0x01}
)

// nalus yields NAL units separated by three- or four-byte Annex B start codes.
// A buffer without a start code represents one NAL unit.
func nalus(data []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		payload := data
		start := bytes.Index(payload, naluStartCode)
		if start == -1 {
			yield(payload)

			return
		}

		for {
			payload = payload[start+len(naluStartCode):]
			start = bytes.Index(payload, naluStartCode)
			if start == -1 {
				yield(payload)

				return
			}
			end := start
			if end > 0 && payload[end-1] == 0 {
				end--
			}
			if !yield(payload[:end]) {
				return
			}
		}
	}
}

// PacketizeTo sends one H.264 access unit, marking its last packet.
// A cached parameter set stays pending until emit accepts its last fragment
// or a newer set replaces it. A partially sent set restarts from the beginning.
func (p *H264Payloader) PacketizeTo(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	size, err := videoPayloadSize(dst, sample)
	if err != nil {
		return err
	}
	// With no room for a FU-A, check every NAL unit before emitting or
	// consuming cached parameter sets.
	if size <= fuaHeaderSize {
		probe := *p
		if err = probe.packetize(dst, sample.Payload, func(rtp.PayloadFragment) error { return nil }); err != nil {
			return err
		}
	}

	return p.packetize(dst[:size:size], sample.Payload, emit)
}

func retainH264ParameterSet(nalu []byte, borrowed bool) []byte {
	if borrowed {
		return bytes.Clone(nalu)
	}

	return nalu
}

func (p *H264Payloader) packetize(dst, payload []byte, emit func(rtp.PayloadFragment) error) error {
	writer := videoWriter{dst: dst, emit: emit}

	// An access unit often contains both parameter sets and a slice. Borrow
	// them until the slice consumes them, and copy only what remains pending.
	var borrowedSPS, borrowedPPS bool
	defer func() {
		p.spsNalu = retainH264ParameterSet(p.spsNalu, borrowedSPS)
		p.ppsNalu = retainH264ParameterSet(p.ppsNalu, borrowedPPS)
	}()

	for nalu := range nalus(payload) {
		if len(nalu) == 0 {
			continue
		}
		switch nalu[0] & naluTypeBitmask {
		case audNALUType, fillerNALUType:
			continue
		case spsNALUType:
			if !p.DisableStapA {
				p.spsNalu, borrowedSPS = nalu, true

				continue
			}
		case ppsNALUType:
			if !p.DisableStapA {
				p.ppsNalu, borrowedPPS = nalu, true

				continue
			}
		}

		if err := p.writeParameterSets(&writer); err != nil {
			return err
		}
		if err := writeH264NALU(&writer, nalu); err != nil {
			return err
		}
	}

	return writer.finish()
}

func (p *H264Payloader) writeParameterSets(writer *videoWriter) error {
	payloadSize := len(p.spsNalu) + len(p.ppsNalu)
	if p.DisableStapA || payloadSize == 0 {
		return nil
	}

	// Another NAL unit follows these sets. Emit them without a marker
	// before removing each successfully sent set from the cache.
	size := stapaHeaderSize + 2*stapaNALULengthSize + payloadSize
	if p.spsNalu != nil && p.ppsNalu != nil && size <= len(writer.dst) {
		return p.writeSTAPA(writer, size)
	}
	for _, set := range [2]*[]byte{&p.spsNalu, &p.ppsNalu} {
		if *set == nil {
			continue
		}
		if err := writeH264NALU(writer, *set); err != nil {
			return err
		}
		if err := writer.flush(); err != nil {
			return err
		}
		*set = nil
	}

	return nil
}

func (p *H264Payloader) writeSTAPA(writer *videoWriter, size int) error {
	stap, err := writer.next(size)
	if err != nil {
		return err
	}
	stap[0] = outputStapAHeader
	stap = stap[:stapaHeaderSize]
	for _, set := range [2][]byte{p.spsNalu, p.ppsNalu} {
		stap = binary.BigEndian.AppendUint16(stap, uint16(len(set))) //nolint:gosec // Fits in dst.
		stap = append(stap, set...)
	}
	if err := writer.flush(); err != nil {
		return err
	}
	p.spsNalu, p.ppsNalu = nil, nil

	return nil
}

func writeH264NALU(writer *videoWriter, nalu []byte) error {
	if len(nalu) == 0 {
		return nil
	}
	if len(nalu) <= len(writer.dst) {
		out, err := writer.next(len(nalu))
		if err != nil {
			return err
		}
		copy(out, nalu)

		return nil
	}

	// FU-A replaces the NAL header with a FU indicator and a FU header.
	maxFragmentSize := len(writer.dst) - fuaHeaderSize
	if maxFragmentSize <= 0 {
		return errPayloadBudget
	}
	for offset := 1; offset < len(nalu); {
		size := min(maxFragmentSize, len(nalu)-offset)
		out, err := writer.next(fuaHeaderSize + size)
		if err != nil {
			return err
		}
		out[0] = fuaNALUType | (nalu[0] & naluRefIdcBitmask)
		out[1] = nalu[0] & naluTypeBitmask
		if offset == 1 {
			out[1] |= fuStartBitmask
		}
		if offset+size == len(nalu) {
			out[1] |= fuEndBitmask
		}
		copy(out[fuaHeaderSize:], nalu[offset:offset+size])
		offset += size
	}

	return nil
}

// H264Packet represents the H264 header that is stored in the payload of an RTP Packet.
type H264Packet struct {
	IsAVC     bool
	fuaBuffer []byte

	videoDepacketizer
}

func (p *H264Packet) doPackaging(buf, nalu []byte) []byte {
	if p.IsAVC {
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(nalu))) // nolint: gosec // G115 false positive
		buf = append(buf, nalu...)

		return buf
	}

	buf = append(buf, annexbNALUStartCode...)
	buf = append(buf, nalu...)

	return buf
}

// IsDetectedFinalPacketInSequence returns true of the packet passed in has the
// marker bit set indicated the end of a packet sequence.
func (p *H264Packet) IsDetectedFinalPacketInSequence(rtpPacketMarketBit bool) bool {
	return rtpPacketMarketBit
}

// Unmarshal parses the passed byte slice and stores the result in the H264Packet this method is called upon.
func (p *H264Packet) Unmarshal(payload []byte) ([]byte, error) {
	if p.zeroAllocation {
		return payload, nil
	}

	return p.parseBody(payload)
}

func (p *H264Packet) parseBody(payload []byte) ([]byte, error) { //nolint:cyclop
	if len(payload) == 0 {
		return nil, fmt.Errorf("%w: %d <=0", errShortPacket, len(payload))
	}

	// NALU Types
	// https://tools.ietf.org/html/rfc6184#section-5.4
	naluType := payload[0] & naluTypeBitmask
	switch {
	case naluType > 0 && naluType < 24:
		return p.doPackaging(nil, payload), nil

	case naluType == stapaNALUType:
		currOffset := int(stapaHeaderSize)
		result := []byte{}
		for currOffset < len(payload) {
			naluSizeBytes := payload[currOffset:]
			if len(naluSizeBytes) < stapaNALULengthSize {
				break
			}
			naluSize := int(binary.BigEndian.Uint16(naluSizeBytes))
			currOffset += stapaNALULengthSize

			if len(payload) < currOffset+naluSize {
				return nil, fmt.Errorf(
					"%w STAP-A declared size(%d) is larger than buffer(%d)",
					errShortPacket,
					naluSize,
					len(payload)-currOffset,
				)
			}

			result = p.doPackaging(result, payload[currOffset:currOffset+naluSize])
			currOffset += naluSize
		}

		return result, nil

	case naluType == fuaNALUType:
		if len(payload) < fuaHeaderSize {
			return nil, errShortPacket
		}

		if p.fuaBuffer == nil {
			p.fuaBuffer = []byte{}
		}

		p.fuaBuffer = append(p.fuaBuffer, payload[fuaHeaderSize:]...)

		if payload[1]&fuEndBitmask != 0 {
			naluRefIdc := payload[0] & naluRefIdcBitmask
			fragmentedNaluType := payload[1] & naluTypeBitmask

			nalu := append([]byte{}, naluRefIdc|fragmentedNaluType)
			nalu = append(nalu, p.fuaBuffer...)
			p.fuaBuffer = nil

			return p.doPackaging(nil, nalu), nil
		}

		return []byte{}, nil
	}

	return nil, fmt.Errorf("%w: %d", errUnhandledNALUType, naluType)
}

// H264PartitionHeadChecker checks H264 partition head.
//
// Deprecated: replaced by H264Packet.IsPartitionHead().
type H264PartitionHeadChecker struct{}

// IsPartitionHead checks if this is the head of a packetized nalu stream.
//
// Deprecated: replaced by H264Packet.IsPartitionHead().
func (*H264PartitionHeadChecker) IsPartitionHead(packet []byte) bool {
	return (&H264Packet{}).IsPartitionHead(packet)
}

// IsPartitionHead checks if this is the head of a packetized nalu stream.
func (*H264Packet) IsPartitionHead(payload []byte) bool {
	if len(payload) < 2 {
		return false
	}

	if payload[0]&naluTypeBitmask == fuaNALUType ||
		payload[0]&naluTypeBitmask == fubNALUType {
		return payload[1]&fuStartBitmask != 0
	}

	return true
}

// H264Depacketizer reconstructs H.264 access units. IsAVC selects length-prefixed
// NAL units. The zero value produces Annex B.
type H264Depacketizer struct {
	IsAVC bool

	unit   accessUnit
	parser H264Packet
}

// Depacketize consumes an ordered RTP packet and emits complete H.264 access units.
func (d *H264Depacketizer) Depacketize(packet *rtp.Packet, emit func(rtp.MediaUnit) error) error {
	return d.unit.push(packet, d, emit)
}

func (d *H264Depacketizer) decodeFragment(payload []byte) ([]byte, bool, error) {
	if len(payload) >= fuaHeaderSize && payload[0]&naluTypeBitmask == fuaNALUType {
		if payload[1]&fuStartBitmask != 0 {
			d.parser.fuaBuffer = nil
		} else if d.parser.fuaBuffer == nil {
			return nil, false, errExpectFragmentationStartUnit
		}
	}
	d.parser.IsAVC = d.IsAVC
	media, err := d.parser.parseBody(payload)

	return media, d.parser.fuaBuffer != nil, err
}

// Reset discards incomplete H.264 access units and FU-A fragments.
func (d *H264Depacketizer) Reset() {
	d.unit = accessUnit{}
	d.parser.fuaBuffer = nil
}
