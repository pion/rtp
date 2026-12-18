// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"encoding/binary"
	"math"

	"github.com/pion/rtp/v3"
)

// VP8Metadata can be supplied as rtp.MediaSample.Metadata for one VP8 frame.
// Set NonReference when no other frame depends on this frame. This sets the
// N bit on every fragment (RFC 7741 section 4.2). By default N is clear.
type VP8Metadata struct {
	NonReference bool
}

// VP8Payloader payloads VP8 packets.
type VP8Payloader struct {
	EnablePictureID bool
	pictureID       uint16
}

const (
	vp8HeaderSize = 1
)

// PacketizeTo writes one VP8 frame, marking its last packet.
func (p *VP8Payloader) PacketizeTo(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	metadata, ok := sample.Metadata.(VP8Metadata)
	if sample.Metadata != nil && !ok {
		return errVP8Metadata
	}
	if len(sample.Payload) == 0 {
		return nil
	}

	/*
	 * https://tools.ietf.org/html/rfc7741#section-4.2
	 *
	 *       0 1 2 3 4 5 6 7
	 *      +-+-+-+-+-+-+-+-+
	 *      |X|R|N|S|R| PID | (REQUIRED)
	 *      +-+-+-+-+-+-+-+-+
	 * X:   |I|L|T|K| RSV   | (OPTIONAL)
	 *      +-+-+-+-+-+-+-+-+
	 * I:   |M| PictureID   | (OPTIONAL)
	 *      +-+-+-+-+-+-+-+-+
	 * L:   |   TL0PICIDX   | (OPTIONAL)
	 *      +-+-+-+-+-+-+-+-+
	 * T/K: |TID|Y| KEYIDX  | (OPTIONAL)
	 *      +-+-+-+-+-+-+-+-+
	 *  S: Start of VP8 partition.  SHOULD be set to 1 when the first payload
	 *     octet of the RTP packet is the beginning of a new VP8 partition,
	 *     and MUST NOT be 1 otherwise.  The S bit MUST be set to 1 for the
	 *     first packet of each encoded frame.
	 */

	// Like libwebrtc, always use the 15-bit PictureID so the descriptor size
	// does not change and SFUs can rewrite the PictureID in place.
	header := [vp8HeaderSize + 3]byte{0x10} // S
	headerSize := vp8HeaderSize
	if metadata.NonReference {
		header[0] |= 0x20 // N
	}
	if p.EnablePictureID {
		headerSize = len(header)
		header[0] |= 0x80 // X
		header[1] = 0x80  // I
		binary.BigEndian.PutUint16(header[2:], 0x8000|p.pictureID)
	}
	size := min(len(dst), math.MaxUint16)
	if size <= headerSize {
		return errPayloadBudget
	}

	p.pictureID = (p.pictureID + 1) & 0x7fff
	payload := sample.Payload
	for len(payload) > 0 {
		copy(dst, header[:headerSize])
		header[0] &^= 0x10 // Only the first fragment starts a partition.
		n := copy(dst[headerSize:size], payload)
		payload = payload[n:]
		end := headerSize + n
		if err := emit(rtp.PayloadFragment{Payload: dst[:end:end], Marker: len(payload) == 0}); err != nil {
			return err
		}
	}

	return nil
}

// VP8Packet represents the VP8 header that is stored in the payload of an RTP Packet.
type VP8Packet struct {
	// Required Header
	X   uint8 /* extended control bits present */
	N   uint8 /* when set to 1 this frame can be discarded */
	S   uint8 /* start of VP8 partition */
	PID uint8 /* partition index */

	// Extended control bits
	I uint8 /* 1 if PictureID is present */
	L uint8 /* 1 if TL0PICIDX is present */
	T uint8 /* 1 if TID is present */
	K uint8 /* 1 if KEYIDX is present */

	// Optional extension
	PictureID uint16 /* 8 or 16 bits, picture ID */
	TL0PICIDX uint8  /* 8 bits temporal level zero index */
	TID       uint8  /* 2 bits temporal layer index */
	Y         uint8  /* 1 bit layer sync bit */
	KEYIDX    uint8  /* 5 bits temporal key frame index */

	Payload []byte

	videoDepacketizer
}

// Unmarshal parses the passed byte slice and stores the result in the VP8Packet this method is called upon.
func (p *VP8Packet) Unmarshal(payload []byte) ([]byte, error) { //nolint:gocognit,cyclop
	if payload == nil {
		return nil, errNilPacket
	}

	payloadLen := len(payload)

	payloadIndex := 0

	if payloadIndex >= payloadLen {
		return nil, errShortPacket
	}
	p.X = (payload[payloadIndex] & 0x80) >> 7
	p.N = (payload[payloadIndex] & 0x20) >> 5
	p.S = (payload[payloadIndex] & 0x10) >> 4
	p.PID = payload[payloadIndex] & 0x07

	payloadIndex++

	if p.X == 1 {
		if payloadIndex >= payloadLen {
			return nil, errShortPacket
		}
		p.I = (payload[payloadIndex] & 0x80) >> 7
		p.L = (payload[payloadIndex] & 0x40) >> 6
		p.T = (payload[payloadIndex] & 0x20) >> 5
		p.K = (payload[payloadIndex] & 0x10) >> 4
		payloadIndex++
	} else {
		p.I = 0
		p.L = 0
		p.T = 0
		p.K = 0
	}

	// nolint: nestif
	if p.I == 1 { // PID present?
		if payloadIndex >= payloadLen {
			return nil, errShortPacket
		}
		//nolint:gosec // G602: payloadIndex bounds checked above
		if payload[payloadIndex]&0x80 > 0 { // M == 1, PID is 16bit
			if payloadIndex+1 >= payloadLen {
				return nil, errShortPacket
			}
			//nolint:gosec // G602: payloadIndex bounds checked above
			p.PictureID = (uint16(payload[payloadIndex]&0x7F) << 8) |
				uint16(payload[payloadIndex+1])
			payloadIndex += 2
		} else {
			p.PictureID = uint16(payload[payloadIndex]) //nolint:gosec
			payloadIndex++
		}
	} else {
		p.PictureID = 0
	}

	if p.L == 1 {
		if payloadIndex >= payloadLen {
			return nil, errShortPacket
		}
		p.TL0PICIDX = payload[payloadIndex]
		payloadIndex++
	} else {
		p.TL0PICIDX = 0
	}

	if p.T == 1 || p.K == 1 { // nolint: nestif
		if payloadIndex >= payloadLen {
			return nil, errShortPacket
		}
		if p.T == 1 {
			p.TID = payload[payloadIndex] >> 6       //nolint:gosec // guarded by first if
			p.Y = (payload[payloadIndex] >> 5) & 0x1 //nolint:gosec // guarded by first if
		} else {
			p.TID = 0
			p.Y = 0
		}
		if p.K == 1 {
			p.KEYIDX = payload[payloadIndex] & 0x1F //nolint:gosec // guarded by first if
		} else {
			p.KEYIDX = 0
		}
		payloadIndex++
	} else {
		p.TID = 0
		p.Y = 0
		p.KEYIDX = 0
	}

	p.Payload = payload[payloadIndex:]

	return p.Payload, nil
}

// VP8PartitionHeadChecker checks VP8 partition head
//
// Deprecated: replaced by VP8Packet.IsPartitionHead().
type VP8PartitionHeadChecker struct{}

// IsPartitionHead checks whether if this is a head of the VP8 partition.
//
// Deprecated: replaced by VP8Packet.IsPartitionHead().
func (*VP8PartitionHeadChecker) IsPartitionHead(packet []byte) bool {
	return (&VP8Packet{}).IsPartitionHead(packet)
}

// IsPartitionHead checks whether if this is a head of the VP8 partition.
func (*VP8Packet) IsPartitionHead(payload []byte) bool {
	if len(payload) < 1 {
		return false
	}

	return (payload[0] & 0x10) != 0
}

// VP8Depacketizer reconstructs VP8 frames.
type VP8Depacketizer struct{ videoFrame }

// Depacketize consumes an ordered VP8 RTP packet.
func (d *VP8Depacketizer) Depacketize(packet *rtp.Packet, emit func(rtp.MediaUnit) error) error {
	if packet == nil {
		return errNilPacket
	}
	if packet.Padding && len(packet.Payload) == 0 {
		return nil
	}
	var descriptor VP8Packet
	media, err := descriptor.Unmarshal(packet.Payload)
	if err != nil {
		d.Reset()

		return err
	}

	return d.append(packet.Timestamp, media, descriptor.S == 1 && descriptor.PID == 0, packet.Marker, emit)
}
