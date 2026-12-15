// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"encoding/binary"
	"math"

	"github.com/pion/rtp/v3"
)

func minInt(a, b int) int {
	if a < b {
		return a
	}

	return b
}

// audioDepacketizer is a mixin for audio codec depacketizers.
type audioDepacketizer struct{}

func (d *audioDepacketizer) IsPartitionTail(_ bool, _ []byte) bool {
	return true
}

func (d *audioDepacketizer) IsPartitionHead(_ []byte) bool {
	return true
}

// videoDepacketizer is a mixin for video codec depacketizers.
type videoDepacketizer struct {
	zeroAllocation bool
}

func (d *videoDepacketizer) IsPartitionTail(marker bool, _ []byte) bool {
	return marker
}

// SetZeroAllocation enables Zero Allocation mode for the depacketizer
// By default the Depacketizers will allocate as they parse. These allocations
// are needed for Metadata and other optional values. If you don't need this information
// enabling SetZeroAllocation gives you higher performance at a reduced feature set.
func (d *videoDepacketizer) SetZeroAllocation(zeroAllocation bool) {
	d.zeroAllocation = zeroAllocation
}

// resizeUint16Slice resizes the provided slice to the desired size, or
// allocates a new slice if needed. The contents are unspecified; the
// caller must overwrite every element.
func resizeUint16Slice(s []uint16, desiredSize int) []uint16 {
	if cap(s) >= desiredSize {
		return s[:desiredSize]
	}

	return make([]uint16, desiredSize)
}

// accessUnit groups decoded NAL units or OBUs sharing an RTP timestamp.
// Each format reconstructs its own fragments and reports whether one is open.
type accessUnit struct {
	rtp.MediaUnit
	fragmentPending bool
}

type accessUnitCodec interface {
	decodeFragment(payload []byte) (media []byte, fragmentPending bool, err error)
	Reset()
}

func (u *accessUnit) finish(codec accessUnitCodec, emit func(rtp.MediaUnit) error) error {
	unit := u.MediaUnit
	complete := !u.fragmentPending && len(unit.Payload) > 0
	codec.Reset()
	if complete {
		return emit(unit)
	}

	return nil
}

func (u *accessUnit) push(packet *rtp.Packet, codec accessUnitCodec, emit func(rtp.MediaUnit) error) error {
	if packet == nil {
		return errNilPacket
	}
	if packet.Padding && len(packet.Payload) == 0 {
		return nil
	}

	// A contiguous timestamp transition also ends an unmarked temporal unit
	// (AV1 RTP payload format, section 4.2).
	if packet.Timestamp != u.Timestamp {
		if err := u.finish(codec, emit); err != nil {
			return err
		}
	}

	media, pending, err := codec.decodeFragment(packet.Payload)
	if err != nil {
		codec.Reset()

		return err
	}
	u.Timestamp = packet.Timestamp
	u.fragmentPending = pending
	if len(u.Payload) == 0 {
		u.Payload = media
	} else {
		u.Payload = append(u.Payload, media...)
	}

	if packet.Marker {
		return u.finish(codec, emit)
	}

	return nil
}

// videoFrame assembles formats whose payload descriptor identifies frame starts.
type videoFrame struct {
	unit rtp.MediaUnit
	open bool
}

func (f *videoFrame) append(timestamp uint32, payload []byte, start, end bool, emit func(rtp.MediaUnit) error) error {
	if start {
		f.unit = rtp.MediaUnit{Timestamp: timestamp}
		f.open = true
	}
	if !f.open || timestamp != f.unit.Timestamp {
		f.Reset()

		return nil
	}
	if end && len(f.unit.Payload) == 0 {
		f.unit.Payload = payload // borrowed for this callback
	} else {
		f.unit.Payload = append(f.unit.Payload, payload...)
	}
	if end {
		unit := f.unit
		f.Reset()

		return emit(unit)
	}

	return nil
}

// Reset discards the incomplete frame.
func (f *videoFrame) Reset() {
	*f = videoFrame{}
}

type audioPayload struct{}

// Depacketize emits the encoded audio at its RTP timestamp.
func (*audioPayload) Depacketize(packet *rtp.Packet, emit func(rtp.MediaUnit) error) error {
	if packet == nil {
		return errNilPacket
	}
	if len(packet.Payload) == 0 {
		if packet.Padding {
			return nil
		}

		return errShortPacket
	}

	return emit(rtp.MediaUnit{Payload: packet.Payload, Timestamp: packet.Timestamp})
}

// Reset starts a new stream. These payload formats buffer no partial packets.
func (*audioPayload) Reset() {}

// AudioMetadata can be supplied as rtp.MediaSample.Metadata for G.711, G.722
// and Opus. Set TalkspurtStart on the first sample after suppressed silence
// (RFC 3551 section 4.1). Without metadata the marker remains clear.
type AudioMetadata struct {
	TalkspurtStart bool
}

func packetizeAudioOctets(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	if len(dst) == 0 && len(sample.Payload) > 0 {
		return errPayloadBudget
	}
	metadata, ok := sample.Metadata.(AudioMetadata)
	if sample.Metadata != nil && !ok {
		return errAudioMetadata
	}
	var offset uint32
	for len(sample.Payload) > 0 {
		size := copy(dst, sample.Payload)
		err := emit(rtp.PayloadFragment{
			Payload:         dst[:size:size],
			Marker:          metadata.TalkspurtStart,
			TimestampOffset: offset,
		})
		if err != nil {
			return err
		}
		sample.Payload = sample.Payload[size:]
		offset += uint32(size) //nolint:gosec // RTP timestamps wrap modulo 2^32.
		metadata.TalkspurtStart = false
	}

	return nil
}

// Bound packet sizes so NAL unit lengths fit in the 16-bit aggregation fields.
func videoPayloadSize(dst []byte, sample rtp.MediaSample) (int, error) {
	if sample.Metadata != nil {
		return 0, errUnsupportedMetadata
	}
	if len(dst) == 0 && len(sample.Payload) > 0 {
		return 0, errPayloadBudget
	}

	return min(len(dst), math.MaxUint16), nil
}

// videoWriter keeps one pending payload in dst until the next payload starts
// or the access unit ends. Only the final payload gets the marker bit.
type videoWriter struct {
	dst  []byte
	emit func(rtp.PayloadFragment) error
	n    int
}

func (w *videoWriter) next(n int) ([]byte, error) {
	if n < 0 || n > len(w.dst) {
		return nil, errPayloadBudget
	}
	if w.n > 0 {
		if err := w.emit(rtp.PayloadFragment{Payload: w.dst[:w.n:w.n]}); err != nil {
			return nil, err
		}
	}
	w.n = n

	return w.dst[:n:n], nil
}

// flush sends a known non-final payload and leaves no payload pending.
func (w *videoWriter) flush() error {
	_, err := w.next(0)

	return err
}

func (w *videoWriter) finish() error {
	if w.n == 0 {
		return nil
	}

	return w.emit(rtp.PayloadFragment{Payload: w.dst[:w.n:w.n], Marker: true})
}

// appendAggregationUnit extends the pending H.265 or H.266 packet in place.
// Both formats use a two-byte header and two-byte NAL unit lengths. The
// caller supplies the codec-specific aggregation header on success.
func (w *videoWriter) appendAggregationUnit(header uint16, payload []byte, alreadyAggregated bool) bool {
	const headerSize, lengthSize = 2, 2
	size := headerSize + len(payload)
	needed := lengthSize + size
	if !alreadyAggregated {
		needed += headerSize + lengthSize
	}
	if needed > len(w.dst)-w.n {
		return false
	}

	if !alreadyAggregated {
		// Convert the single NAL unit to the first length-prefixed entry.
		copy(w.dst[headerSize+lengthSize:], w.dst[:w.n])
		binary.BigEndian.PutUint16(w.dst[headerSize:], uint16(w.n)) //nolint:gosec // Fits in dst.
		w.n += headerSize + lengthSize
	}
	unit := w.dst[w.n:]
	binary.BigEndian.PutUint16(unit, uint16(size)) //nolint:gosec // Fits in dst.
	binary.BigEndian.PutUint16(unit[lengthSize:], header)
	copy(unit[lengthSize+headerSize:], payload)
	w.n += lengthSize + size

	return true
}
