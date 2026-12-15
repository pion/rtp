// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import "github.com/pion/rtp/v3"

// G711Payloader payloads G711 packets.
type G711Payloader struct{}

// PacketizeTo sends a sample of mono PCMA or PCMU. Each octet advances the RTP clock by one tick.
func (*G711Payloader) PacketizeTo(dst []byte, sample rtp.MediaSample, emit func(rtp.PayloadFragment) error) error {
	return packetizeAudioOctets(dst, sample, emit)
}

// G711Depacketizer emits G.711 samples with the timestamp of the first sample.
type G711Depacketizer struct{ audioPayload }
