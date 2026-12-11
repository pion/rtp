// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package codecs

import "testing"

func TestG722Payloader(t *testing.T) {
	testAudioOctetPacketization(t, &G722Payloader{})
}
