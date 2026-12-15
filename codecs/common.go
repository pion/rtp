// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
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

// videoFrame assembles formats whose payload descriptor identifies frame starts.
type videoFrame struct {
	unit rtp.MediaUnit
	open bool
}

func (f *videoFrame) append(timestamp uint32, payload []byte, start, end bool, emit func(rtp.MediaUnit) error) error {
	if len(payload) == 0 {
		f.Reset()

		return errShortPacket
	}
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
