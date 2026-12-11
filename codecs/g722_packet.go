// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import "github.com/pion/rtp/v3"

// G722Payloader payloads G722 packets.
type G722Payloader struct{}

// PacketizeTo sends a sample of mono G.722. Each encoded octet advances the 8 kHz RTP clock by one tick.
func (*G722Payloader) PacketizeTo(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	return packetizeAudioOctets(dst, sample, emit)
}

// G722Depacketizer emits G.722 samples with the timestamp of the first sample.
type G722Depacketizer struct{ audioPayload }
