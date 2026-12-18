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

func TestVP8Packet_Unmarshal(t *testing.T) {
	pck := VP8Packet{}

	// Nil packet
	raw, err := pck.Unmarshal(nil)
	assert.ErrorIs(t, err, errNilPacket)
	assert.Nil(t, raw, "Result should be nil in case of error")

	// Nil payload
	raw, err = pck.Unmarshal([]byte{})
	assert.ErrorIs(t, err, errShortPacket)
	assert.Nil(t, raw, "Result should be nil in case of error")

	// Normal payload
	raw, err = pck.Unmarshal([]byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x90})
	assert.NoError(t, err)
	assert.NotNil(t, raw, "Result shouldn't be nil in case of success")

	// Header size, only X
	raw, err = pck.Unmarshal([]byte{0x80, 0x00, 0x00, 0x00})
	assert.NoError(t, err)
	assert.NotNil(t, raw, "Result shouldn't be nil in case of success")

	// Header size, X and I
	raw, err = pck.Unmarshal([]byte{0x80, 0x80, 0x00, 0x00})
	assert.NoError(t, err)
	assert.NotNil(t, raw, "Result shouldn't be nil in case of success")

	// Header size, X and I, PID 16bits
	raw, err = pck.Unmarshal([]byte{0x80, 0x80, 0x81, 0x00})
	assert.NoError(t, err)
	assert.NotNil(t, raw, "Result shouldn't be nil in case of success")

	// Header size, X and L
	raw, err = pck.Unmarshal([]byte{0x80, 0x40, 0x00, 0x00})
	assert.NoError(t, err)
	assert.NotNil(t, raw, "Result shouldn't be nil in case of success")

	// Header size, X and T
	raw, err = pck.Unmarshal([]byte{0x80, 0x20, 0x00, 0x00})
	assert.NoError(t, err)
	assert.NotNil(t, raw, "Result shouldn't be nil in case of success")

	// Header size, X and K
	raw, err = pck.Unmarshal([]byte{0x80, 0x10, 0x00, 0x00})
	assert.NoError(t, err)
	assert.NotNil(t, raw, "Result shouldn't be nil in case of success")

	// Header size, all flags
	raw, err = pck.Unmarshal([]byte{0xff, 0xff, 0x00, 0x00})
	assert.ErrorIs(t, err, errShortPacket)
	assert.Nil(t, raw, "Result should be nil in case of error")

	// According to RFC 7741 Section 4.4, the packetizer need not pay
	// attention to partition boundaries.  In that case, it may
	// produce packets with minimal headers.

	// The next three have been witnessed in nature.
	_, err = pck.Unmarshal([]byte{0x00})
	assert.NoError(t, err, "Empty packet with trivial header")
	_, err = pck.Unmarshal([]byte{0x00, 0x2a, 0x94})
	assert.NoError(t, err, "Non-empty packet with trivial header")

	raw, err = pck.Unmarshal([]byte{0x81, 0x81, 0x94})
	assert.ErrorIs(t, err, errShortPacket)
	assert.Nil(t, raw, "Result should be nil in case of error")

	// The following two were invented.
	_, err = pck.Unmarshal([]byte{0x80, 0x00})
	assert.NoError(t, err, "Empty packet with trivial extension")

	_, err = pck.Unmarshal([]byte{0x80, 0x80, 42})
	assert.NoError(t, err, "Header with PictureID")
}

func TestVP8Payloader_PacketizeTo(t *testing.T) {
	testCases := map[string]struct {
		payloader VP8Payloader
		mtu       int
		payload   [][]byte
		expected  [][][]byte
	}{
		"WithoutPictureID": {
			payloader: VP8Payloader{},
			mtu:       2,
			payload: [][]byte{
				{0x90, 0x90, 0x90},
				{0x91, 0x91},
			},
			expected: [][][]byte{
				{{0x10, 0x90}, {0x00, 0x90}, {0x00, 0x90}},
				{{0x10, 0x91}, {0x00, 0x91}},
			},
		},
		"WithPictureID_small": {
			payloader: VP8Payloader{
				EnablePictureID: true,
				pictureID:       0x20,
			},
			mtu: 6,
			payload: [][]byte{
				{0x90, 0x90, 0x90},
				{0x91, 0x91},
			},
			expected: [][][]byte{
				{
					{0x90, 0x80, 0x80, 0x20, 0x90, 0x90},
					{0x80, 0x80, 0x80, 0x20, 0x90},
				},
				{
					{0x90, 0x80, 0x80, 0x21, 0x91, 0x91},
				},
			},
		},
		"WithPictureID_large": {
			payloader: VP8Payloader{
				EnablePictureID: true,
				pictureID:       0x120,
			},
			mtu: 6,
			payload: [][]byte{
				{0x90, 0x90, 0x90},
				{0x91, 0x91},
			},
			expected: [][][]byte{
				{
					{0x90, 0x80, 0x81, 0x20, 0x90, 0x90},
					{0x80, 0x80, 0x81, 0x20, 0x90},
				},
				{
					{0x90, 0x80, 0x81, 0x21, 0x91, 0x91},
				},
			},
		},
		"WithPictureID_wrap": {
			payloader: VP8Payloader{
				EnablePictureID: true,
				pictureID:       0x7FFF,
			},
			mtu: 6,
			payload: [][]byte{
				{0x90, 0x90},
				{0x91, 0x91},
				{0x92, 0x92},
			},
			expected: [][][]byte{
				{
					{0x90, 0x80, 0xFF, 0xFF, 0x90, 0x90},
				},
				{
					{0x90, 0x80, 0x80, 0x00, 0x91, 0x91},
				},
				{
					{0x90, 0x80, 0x80, 0x01, 0x92, 0x92},
				},
			},
		},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			pck := testCase.payloader

			for i := range testCase.payload {
				res := packetizePayloads(t, &pck, testCase.mtu, testCase.payload[i])
				assert.Equal(t, testCase.expected[i], res, "Generated packet differs")
			}
		})
	}

	t.Run("ShortBuffer", func(t *testing.T) {
		pck := VP8Payloader{}
		dst := make([]byte, 1)
		var collector fragmentCollector
		require.NoError(t, pck.PacketizeTo(dst, rtp.MediaSample{}, collector.emit))
		sample := rtp.MediaSample{Payload: []byte{0x90, 0x90, 0x90}}
		require.ErrorIs(t, pck.PacketizeTo(dst, sample, collector.emit), io.ErrShortBuffer)
		assert.Empty(t, collector.fragments)
	})
}

func TestVP8PacketizeToNonReference(t *testing.T) {
	for _, tc := range []struct {
		name            string
		enablePictureID bool
		budget          int
		want            []rtp.PayloadFragment
	}{
		{
			name:   "WithoutPictureID",
			budget: 2,
			want: []rtp.PayloadFragment{
				{Payload: []byte{0x30, 1}},
				{Payload: []byte{0x20, 2}, Marker: true},
				{Payload: []byte{0x10, 3}, Marker: true},
			},
		},
		{
			name:            "WithPictureID",
			enablePictureID: true,
			budget:          5,
			want: []rtp.PayloadFragment{
				{Payload: []byte{0xb0, 0x80, 0x80, 0, 1}},
				{Payload: []byte{0xa0, 0x80, 0x80, 0, 2}, Marker: true},
				{Payload: []byte{0x90, 0x80, 0x80, 1, 3}, Marker: true},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payloader := VP8Payloader{EnablePictureID: tc.enablePictureID}
			dst := make([]byte, tc.budget)
			var collector fragmentCollector
			sample := rtp.MediaSample{Payload: []byte{1, 2}, Metadata: VP8Metadata{NonReference: true}}
			require.NoError(t, payloader.PacketizeTo(dst, sample, collector.emit))
			require.NoError(t, payloader.PacketizeTo(dst, rtp.MediaSample{Payload: []byte{3}}, collector.emit))
			assert.Equal(t, tc.want, collector.fragments)
		})
	}
}

func TestVP8PacketizeToInvalidMetadata(t *testing.T) {
	payloader := VP8Payloader{EnablePictureID: true}
	var collector fragmentCollector
	dst := make([]byte, 5)
	sample := rtp.MediaSample{Payload: []byte{1}, Metadata: AudioMetadata{}}
	require.ErrorIs(t, payloader.PacketizeTo(dst, sample, collector.emit), errVP8Metadata)
	require.Empty(t, collector.fragments)

	// Invalid metadata must not consume a picture ID.
	sample.Metadata = VP8Metadata{}
	require.NoError(t, payloader.PacketizeTo(dst, sample, collector.emit))
	require.Len(t, collector.fragments, 1)
	assert.Equal(t, []byte{0x90, 0x80, 0x80, 0, 1}, collector.fragments[0].Payload)
}

func TestVP8IsPartitionHead(t *testing.T) {
	vp8 := &VP8Packet{}
	t.Run("SmallPacket", func(t *testing.T) {
		assert.False(t, vp8.IsPartitionHead([]byte{0x00}), "Small packet should not be the head of a new partition")
	})
	t.Run("SFlagON", func(t *testing.T) {
		assert.True(
			t, vp8.IsPartitionHead([]byte{0x10, 0x00, 0x00, 0x00}),
			"Packet with S flag should be the head of a new partition",
		)
	})
	t.Run("SFlagOFF", func(t *testing.T) {
		assert.False(
			t, vp8.IsPartitionHead([]byte{0x00, 0x00, 0x00, 0x00}),
			"Packet without S flag should not be the head of a new partition",
		)
	})
}

func TestVP8PacketizeToWriteError(t *testing.T) {
	var payloader VP8Payloader
	collector := fragmentCollector{failOn: 2}
	err := payloader.PacketizeTo(make([]byte, 2), rtp.MediaSample{Payload: []byte{1, 2, 3}}, collector.emit)
	require.ErrorIs(t, err, io.ErrClosedPipe)
	require.Len(t, collector.fragments, 1)
	assert.Equal(t, rtp.PayloadFragment{Payload: []byte{0x10, 1}}, collector.fragments[0])
}
