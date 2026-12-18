// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"bytes"
	"io"
	"testing"

	"github.com/pion/rtp/v3"
	"github.com/stretchr/testify/require"
)

func TestG711Payloader(t *testing.T) {
	testAudioOctetPacketization(t, &G711Payloader{})
}

func testAudioOctetPacketization(t *testing.T, payloader rtp.Payloader) {
	t.Helper()

	input := bytes.Repeat([]byte{0, 1, 2, 3, 4, 5, 6, 7}, 1250)
	sample := rtp.MediaSample{Payload: bytes.Clone(input), Metadata: AudioMetadata{TalkspurtStart: true}}
	dst := make([]byte, 1500)
	offset := 0
	err := payloader.PacketizeTo(dst, sample, func(fragment rtp.PayloadFragment) error {
		end := min(offset+len(dst), len(input))
		require.Equal(t, input[offset:end], fragment.Payload)
		require.Equal(t, offset == 0, fragment.Marker)
		require.Equal(t, offset, int(fragment.TimestampOffset))
		require.Same(t, &dst[0], &fragment.Payload[0])
		require.Equal(t, len(fragment.Payload), cap(fragment.Payload))
		offset = end

		return nil
	})
	require.NoError(t, err)
	require.Equal(t, len(input), offset)
	require.Equal(t, input, sample.Payload)

	sample.Payload = []byte{1, 2, 3}
	var collector fragmentCollector
	require.ErrorIs(t, payloader.PacketizeTo(dst[:0], sample, collector.emit), io.ErrShortBuffer)
	require.Empty(t, collector.fragments)
	require.Equal(t, [][]byte{{1}, {2}, {3}}, packetizePayloads(t, payloader, 1, sample.Payload))
	require.Equal(t, [][]byte{{1, 2}, {3}}, packetizePayloads(t, payloader, 2, sample.Payload))
	require.Equal(t, [][]byte{{1, 2, 3}}, packetizePayloads(t, payloader, 10, sample.Payload))
}
