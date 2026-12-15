// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package rtp

import (
	"time"
)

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

// legacyPayloader payloads a byte array for use as rtp.Packet payloads.
type legacyPayloader interface {
	Payload(mtu uint16, payload []byte) [][]byte
}

// Packetizer packetizes a payload.
type Packetizer interface {
	Packetize(payload []byte, samples uint32) []*Packet
	GeneratePadding(samples uint32) []*Packet
	EnableAbsSendTime(value int)
	SkipSamples(skippedSamples uint32)
}

type packetizer struct {
	MTU         uint16
	PayloadType uint8
	SSRC        uint32
	Payloader   legacyPayloader
	Sequencer   Sequencer
	Timestamp   uint32

	// Deprecated: will be removed in a future version.
	ClockRate uint32

	// put extension numbers in here. If they're 0, the extension is disabled (0 is not a legal extension number)
	extensionNumbers struct {
		AbsSendTime int // http://www.webrtc.org/experiments/rtp-hdrext/abs-send-time
	}
	timegen func() time.Time
}

// NewPacketizer returns a new instance of a Packetizer for a specific payloader.
func NewPacketizer(
	mtu uint16,
	pt uint8,
	ssrc uint32,
	payloader legacyPayloader,
	sequencer Sequencer,
	clockRate uint32,
) Packetizer {
	return &packetizer{
		MTU:         mtu,
		PayloadType: pt,
		SSRC:        ssrc,
		Payloader:   payloader,
		Sequencer:   sequencer,
		Timestamp:   globalMathRandomGenerator.Uint32(),
		ClockRate:   clockRate,
		timegen:     time.Now,
	}
}

// WithSSRC sets the SSRC for the Packetizer.
func WithSSRC(ssrc uint32) func(*packetizer) {
	return func(p *packetizer) {
		p.SSRC = ssrc
	}
}

// WithPayloadType sets the PayloadType for the Packetizer.
func WithPayloadType(pt uint8) func(*packetizer) {
	return func(p *packetizer) {
		p.PayloadType = pt
	}
}

// WithTimestamp sets the initial Timestamp for the Packetizer.
func WithTimestamp(timestamp uint32) func(*packetizer) {
	return func(p *packetizer) {
		p.Timestamp = timestamp
	}
}

// PacketizerOption is a function that configures a RTP Packetizer.
type PacketizerOption func(*packetizer)

// NewPacketizerWithOptions returns a new instance of a Packetizer with the given options.
func NewPacketizerWithOptions(
	mtu uint16,
	payloader legacyPayloader,
	sequencer Sequencer,
	clockRate uint32,
	options ...PacketizerOption,
) Packetizer {
	packetizerInstance := &packetizer{
		MTU:       mtu,
		Payloader: payloader,
		Sequencer: sequencer,
		Timestamp: globalMathRandomGenerator.Uint32(),
		ClockRate: clockRate,
		timegen:   time.Now,
	}

	for _, option := range options {
		option(packetizerInstance)
	}

	return packetizerInstance
}

func (p *packetizer) EnableAbsSendTime(value int) {
	p.extensionNumbers.AbsSendTime = value
}

// Packetize packetizes the payload of an RTP packet and returns one or more RTP packets.
func (p *packetizer) Packetize(payload []byte, samples uint32) []*Packet {
	// Guard against an empty payload
	if len(payload) == 0 {
		p.SkipSamples(samples)

		return nil
	}

	payloads := p.Payloader.Payload(p.MTU-12, payload)
	packets := make([]*Packet, len(payloads))

	for i, pp := range payloads {
		packets[i] = &Packet{
			Header: Header{
				Version:        2,
				Padding:        false,
				Extension:      false,
				Marker:         i == len(payloads)-1,
				PayloadType:    p.PayloadType,
				SequenceNumber: p.Sequencer.NextSequenceNumber(),
				Timestamp:      p.Timestamp, // Figure out how to do timestamps
				SSRC:           p.SSRC,
			},
			Payload: pp,
		}
	}
	p.Timestamp += samples

	if len(packets) != 0 && p.extensionNumbers.AbsSendTime != 0 {
		sendTime := NewAbsSendTimeExtension(p.timegen())
		// apply http://www.webrtc.org/experiments/rtp-hdrext/abs-send-time
		b, err := sendTime.Marshal()
		if err != nil {
			return nil // never happens
		}
		err = packets[len(packets)-1].SetExtension(uint8(p.extensionNumbers.AbsSendTime), b) // nolint: gosec // G115
		if err != nil {
			return nil // never happens
		}
	}

	return packets
}

// GeneratePadding returns required padding-only packages.
func (p *packetizer) GeneratePadding(samples uint32) []*Packet {
	// Guard against an empty payload
	if samples == 0 {
		return nil
	}

	packets := make([]*Packet, samples)

	for i := 0; i < int(samples); i++ {
		packets[i] = &Packet{
			Header: Header{
				Version:        2,
				Padding:        true,
				Extension:      false,
				Marker:         false,
				PayloadType:    p.PayloadType,
				SequenceNumber: p.Sequencer.NextSequenceNumber(),
				Timestamp:      p.Timestamp, // Use latest timestamp
				SSRC:           p.SSRC,
				PaddingSize:    255,
			},
		}
	}

	return packets
}

// SkipSamples causes a gap in sample count between Packetize requests so the
// RTP payloads produced have a gap in timestamps.
func (p *packetizer) SkipSamples(skippedSamples uint32) {
	p.Timestamp += skippedSamples
}
