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

func nalus(data []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		_, rest, found := bytes.Cut(data, naluStartCode)
		if !found {
			yield(data)

			return
		}

		for {
			nalu, next, found := bytes.Cut(rest, naluStartCode)
			if !found {
				yield(nalu)

				return
			}
			if !yield(bytes.TrimSuffix(nalu, []byte{0})) {
				return
			}
			rest = next
		}
	}
}

// PacketizeTo sends one H.264 access unit, marking its last packet.
// Cached parameter sets are retried in full until accepted or replaced.
func (p *H264Payloader) PacketizeTo(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	size, err := videoPayloadSize(dst, sample)
	if err != nil {
		return err
	}
	// If a FU-A cannot fit, check the entire access unit before emitting.
	if size <= fuaHeaderSize {
		probe := *p
		if err = probe.packetize(dst, sample.Payload, func(rtp.PayloadFragment) error { return nil }); err != nil {
			return err
		}
	}

	pending := *p
	err = pending.packetize(dst[:size:size], sample.Payload, emit)
	if !bytes.Equal(p.spsNalu, pending.spsNalu) {
		p.spsNalu = bytes.Clone(pending.spsNalu)
	}
	if !bytes.Equal(p.ppsNalu, pending.ppsNalu) {
		p.ppsNalu = bytes.Clone(pending.ppsNalu)
	}

	return err
}

func (p *H264Payloader) packetize(dst, payload []byte, emit func(rtp.PayloadFragment) error) error {
	writer := videoWriter{dst: dst, emit: emit}
	for nalu := range nalus(payload) {
		if len(nalu) == 0 {
			continue
		}

		switch nalu[0] & naluTypeBitmask {
		case audNALUType, fillerNALUType:
			continue
		case spsNALUType:
			if !p.DisableStapA {
				p.spsNalu = nalu

				continue
			}
		case ppsNALUType:
			if !p.DisableStapA {
				p.ppsNalu = nalu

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
		if _, err := writer.next(0); err != nil {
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
	if _, err = writer.next(0); err == nil {
		p.spsNalu, p.ppsNalu = nil, nil
	}

	return err
}

func writeH264NALU(writer *videoWriter, nalu []byte) error {
	if len(nalu) <= len(writer.dst) {
		out, err := writer.next(len(nalu))
		if err != nil {
			return err
		}
		copy(out, nalu)

		return nil
	}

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
		// FUs of a NAL unit are sent back to back (RFC 6184 5.8),
		// so any other packet means the pending NAL unit lost its end.
		p.fuaBuffer = nil

		return p.doPackaging(nil, payload), nil

	case naluType == stapaNALUType:
		p.fuaBuffer = nil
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

		// Discard lost partial fragments, and drop fragments whose
		// start was never received (RFC 6184 5.8).
		if payload[1]&fuStartBitmask != 0 {
			p.fuaBuffer = []byte{}
		} else if p.fuaBuffer == nil {
			return []byte{}, nil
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

// H264Depacketizer emits Annex B access units, or length-prefixed NAL units with IsAVC.
type H264Depacketizer struct {
	IsAVC bool

	unit     accessUnit
	parser   H264Packet
	fuHeader byte
}

// Depacketize consumes an ordered RTP packet and emits complete H.264 access units.
func (d *H264Depacketizer) Depacketize(packet *rtp.Packet, emit func(rtp.MediaUnit) error) error {
	return d.unit.push(packet, d, emit)
}

func (d *H264Depacketizer) decodeFragment(payload []byte) ([]byte, bool, error) {
	if d.unit.discard {
		return nil, true, nil
	}
	if !d.validFragment(payload) {
		d.unit.discard = true
		if !d.unit.fragmentPending && len(d.unit.Payload) == 0 {
			return nil, false, errExpectFragmentationStartUnit
		}

		return nil, true, nil
	}
	d.parser.IsAVC = d.IsAVC
	media, err := d.parser.parseBody(payload)
	d.unit.discard = err != nil

	return media, d.parser.fuaBuffer != nil, err
}

func (d *H264Depacketizer) validFragment(payload []byte) bool {
	if len(payload) < fuaHeaderSize || payload[0]&naluTypeBitmask != fuaNALUType {
		return !d.unit.fragmentPending
	}
	header := (payload[0] & naluRefIdcBitmask) | (payload[1] & naluTypeBitmask)
	if payload[1]&fuStartBitmask != 0 {
		d.fuHeader = header

		return !d.unit.fragmentPending && payload[1]&fuEndBitmask == 0
	}

	return d.unit.fragmentPending && header == d.fuHeader
}

// Reset discards incomplete H.264 access units and FU-A fragments.
func (d *H264Depacketizer) Reset() {
	*d = H264Depacketizer{IsAVC: d.IsAVC}
}
