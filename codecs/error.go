// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import (
	"errors"
	"fmt"
	"io"
)

var (
	errPayloadBudget        = fmt.Errorf("RTP payload budget too small: %w", io.ErrShortBuffer)
	errAudioMetadata        = errors.New("sample metadata must be codecs.AudioMetadata")
	errAV1Metadata          = errors.New("sample metadata must be codecs.AV1Metadata")
	errVP8Metadata          = errors.New("sample metadata must be codecs.VP8Metadata")
	errUnsupportedMetadata  = errors.New("this codec does not accept sample metadata")
	errShortPacket          = errors.New("packet is not large enough")
	errNilPacket            = errors.New("invalid nil packet")
	errTooManyPDiff         = errors.New("too many PDiff")
	errTooManySpatialLayers = errors.New("too many spatial layers")
	errUnhandledNALUType    = errors.New("NALU Type is unhandled")

	// AV1 Errors.
	errIsKeyframeAndFragment = errors.New(
		"bits Z and N are set. Not possible to have OBU be tail fragment and be keyframe",
	)
)
