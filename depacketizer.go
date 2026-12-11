// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package rtp

// MediaUnit is one complete unit of encoded media in the payload format's
// output representation. Timestamp is in the stream's RTP clock units.
type MediaUnit struct {
	Payload   []byte
	Timestamp uint32
}

// Depacketizer reconstructs media from ordered RTP packets of one stream.
// The caller delivers each packet once and calls Reset after a gap or source
// change to discard incomplete media. When the format cannot identify the
// start of a unit after loss, the caller resumes at a known unit boundary.
// Packet storage may be reused after the call. Depacketize calls emit
// synchronously zero or more times. Copy a unit's payload to keep it after
// emit returns. An emit error stops processing and is returned to the caller.
// Units already emitted remain consumed.
type Depacketizer interface {
	Depacketize(packet *Packet, emit func(MediaUnit) error) error
	Reset()
}
