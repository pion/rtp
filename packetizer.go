// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package rtp

// MediaSample holds one encoded media unit in the representation expected by a
// Payloader. Metadata is nil or a value of the codec's documented metadata type.
type MediaSample struct {
	Payload  []byte
	Metadata any
}

type PayloadExtension struct {
    URI     string
    Payload []byte
}

// PayloadFragment contains the fields a payload format supplies for one RTP packet.
// TimestampOffset is relative to the caller's sample timestamp, in RTP clock ticks.
type PayloadFragment struct {
    Payload         []byte
    Marker          bool
    TimestampOffset uint32
    Extensions      []PayloadExtension
}

// Payloader converts a media sample into zero or more RTP payloads. Use one
// instance per encoded stream for formats that keep state across samples.
type Payloader interface {
	// PacketizeTo writes successive payloads to the start of dst and calls
	// emit synchronously for each one. len(dst) is the payload budget after
	// reserving headers, extensions and padding. dst and sample.Payload must
	// not overlap. A buffer too small for a payload returns io.ErrShortBuffer
	// or an error wrapping it.
	//
	// Each fragment's Payload is dst[:n:n]. Copy it to keep it after emit
	// returns. The first emit error stops packetization and is returned
	// unchanged. Earlier writes may have succeeded. The payloader retains
	// neither buffer after PacketizeTo returns.
	//
	// The caller supplies each stream's SSRC, payload type, sequence numbers
	// and base timestamp. One callback can send a fragment to multiple streams.
	PacketizeTo(dst []byte, sample MediaSample, emit func(PayloadFragment) error) error
}
