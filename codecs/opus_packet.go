// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import "github.com/pion/rtp/v3"

// OpusPayloader payloads Opus packets.
type OpusPayloader struct{}

// PacketizeTo sends one complete Opus packet (RFC 7587 section 4.1).
func (*OpusPayloader) PacketizeTo(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	metadata, ok := sample.Metadata.(AudioMetadata)
	if sample.Metadata != nil && !ok {
		return errAudioMetadata
	}
	if len(sample.Payload) > len(dst) {
		return errPayloadBudget
	}
	if len(sample.Payload) == 0 {
		return nil
	}

	n := copy(dst, sample.Payload)

	return emit(rtp.PayloadFragment{Payload: dst[:n:n], Marker: metadata.TalkspurtStart})
}

// OpusPacket represents the Opus header that is stored in the payload of an RTP Packet.
type OpusPacket struct {
	Payload []byte

	audioDepacketizer
}

// Unmarshal parses the passed byte slice and stores the result in the OpusPacket this method is called upon.
func (p *OpusPacket) Unmarshal(packet []byte) ([]byte, error) {
	if packet == nil {
		return nil, errNilPacket
	} else if len(packet) == 0 {
		return nil, errShortPacket
	}

	p.Payload = packet

	return packet, nil
}

// OpusPartitionHeadChecker checks Opus partition head.
//
// Deprecated: replaced by OpusPacket.IsPartitionHead().
type OpusPartitionHeadChecker struct{}

// IsPartitionHead checks whether if this is a head of the Opus partition.
//
// Deprecated: replaced by OpusPacket.IsPartitionHead().
func (*OpusPartitionHeadChecker) IsPartitionHead(packet []byte) bool {
	return (&OpusPacket{}).IsPartitionHead(packet)
}

// OpusDepacketizer emits one encoded Opus packet per RTP payload.
type OpusDepacketizer struct{ audioPayload }
