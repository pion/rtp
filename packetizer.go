// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package rtp

// MediaSample holds one encoded media unit in the representation expected by a
// Payloader. Metadata is nil or a value of the codec's documented metadata type.
type MediaSample struct {
	Payload  []byte
	Metadata any
}

// PayloadExtension is an RTP header extension supplied by a payload format.
// The sender maps URI to the extension ID negotiated for each stream.
// Payload contains only the extension value, excluding its header and padding.
type PayloadExtension struct {
	URI     string
	Payload []byte
}

// PayloadFragment contains the fields a payload format supplies for one RTP packet.
// TimestampOffset is relative to the caller's sample timestamp, in RTP clock ticks.
// Payload, Extensions and each extension's Payload are valid only during emit.
// Copy them to keep them after emit returns.
type PayloadFragment struct {
	Payload         []byte
	Marker          bool
	TimestampOffset uint32
	Extensions      []PayloadExtension
}

// Payloader converts a media sample into zero or more RTP payloads. Use one
// instance per encoded stream for formats that keep state across samples.
// Payloaders that emit header extensions must document the possible URIs
// and maximum value lengths per packet so callers can budget for them.
type Payloader interface {
	// PacketizeTo writes successive payloads to the start of dst and calls
	// emit synchronously for each one. Each fragment's Payload is dst[:n:n].
	// dst and sample.Payload must not overlap. The payloader retains neither
	// buffer after PacketizeTo returns.
	//
	// len(dst) is the RTP payload budget. Before calling PacketizeTo, reserve
	// space for padding and the largest possible header, including both sender
	// and payloader extensions. Use [Header.MarshalSize] with the negotiated
	// extension profile, IDs and maximum value lengths to account for alignment.
	//
	// The caller supplies each stream's SSRC, payload type, sequence numbers
	// and base timestamp. One callback can send a fragment to multiple streams.
	// In that case, use the smallest payload budget across those streams.
	//
	// If dst is too small, PacketizeTo returns io.ErrShortBuffer or an error
	// wrapping it before calling emit or advancing payloader state. The caller
	// can retry with a larger dst.
	//
	// The first emit error stops packetization and is returned unchanged,
	// even if it is io.ErrShortBuffer. Once emit has been called, payloader
	// state may have advanced and retrying the sample can duplicate packets.
	PacketizeTo(dst []byte, sample MediaSample, emit func(PayloadFragment) error) error
}
