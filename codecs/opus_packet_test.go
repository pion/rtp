// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"io"
	"testing"

	"github.com/pion/rtp/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpusPacket_Unmarshal(t *testing.T) {
	pck := OpusPacket{}

	// Nil packet
	raw, err := pck.Unmarshal(nil)
	assert.ErrorIs(t, err, errNilPacket)
	assert.Nil(t, raw, "Result should be nil in case of error")

	// Empty packet
	raw, err = pck.Unmarshal([]byte{})
	assert.ErrorIs(t, err, errShortPacket)
	assert.Nil(t, raw, "Result should be nil in case of error")

	// Normal packet
	raw, err = pck.Unmarshal([]byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x90})
	assert.NoError(t, err)
	assert.NotNil(t, raw, "Result shouldn't be nil in case of success")
}

func TestOpusIsPartitionHead(t *testing.T) {
	opus := &OpusPacket{}
	t.Run("NormalPacket", func(t *testing.T) {
		assert.True(
			t, opus.IsPartitionHead([]byte{0x00, 0x00}),
			"All OPUS RTP packet should be the head of a new partition",
		)
	})
}

func TestOpusPacketizeTo(t *testing.T) {
	opus := &OpusPayloader{}
	var collector fragmentCollector
	dst := make([]byte, 3)
	require.NoError(t, opus.PacketizeTo(dst, rtp.MediaSample{}, collector.emit))
	sample := rtp.MediaSample{Payload: []byte{0xf8, 0xff, 0xfe}, Metadata: AudioMetadata{TalkspurtStart: true}}
	for _, size := range []int{1, 2} {
		require.ErrorIs(t, opus.PacketizeTo(dst[:size], sample, collector.emit), io.ErrShortBuffer)
	}
	require.Empty(t, collector.fragments)
	require.NoError(t, opus.PacketizeTo(dst, sample, collector.emit))
	assert.Equal(t, []rtp.PayloadFragment{{Payload: sample.Payload, Marker: true}}, collector.fragments)
}
