// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

// send-h264 sends one H.264 access unit to a local RTP receiver.
package main

import (
	"fmt"
	"log"
	"net"
	"os"
	"time"

	"github.com/pion/randutil"
	"github.com/pion/rtp/v3"
	"github.com/pion/rtp/v3/codecs"
)

const maxPacketSize = 1200

func startReceiver() (net.Addr, <-chan struct{}) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		panic(err)
	}
	if err = conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		panic(err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = conn.Close() }()
		buf := make([]byte, maxPacketSize)
		var pkt rtp.Packet

		for {
			n, remoteAddr, err := conn.ReadFromUDP(buf)
			if err != nil {
				panic(err)
			}

			if err = pkt.Unmarshal(buf[:n]); err != nil {
				panic(err)
			}

			fmt.Printf("Received seq=%d timestamp=%d marker=%t from %s\n", pkt.SequenceNumber, pkt.Timestamp, pkt.Marker, remoteAddr)
			if pkt.Marker {
				return
			}
		}
	}()

	return conn.LocalAddr(), done
}

func main() {
	data, err := os.ReadFile("output.h264")
	if err != nil {
		log.Fatal(err)
	}

	addr, done := startReceiver()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		panic(err)
	}
	defer func() { _ = conn.Close() }()

	random := randutil.NewMathRandomGenerator()
	header := rtp.Header{
		Version: 2, PayloadType: 98, SSRC: random.Uint32(),
		SequenceNumber: uint16(random.Uint32() & 0xffff),
		Timestamp:      random.Uint32(),
	}
	var buf [maxPacketSize]byte
	var payloader codecs.H264Payloader
	dst := buf[header.MarshalSize():]
	err = payloader.PacketizeTo(dst, rtp.MediaSample{Payload: data}, func(fragment rtp.PayloadFragment) error {
		header.Marker = fragment.Marker
		n, marshalErr := header.MarshalTo(buf[:])
		if marshalErr != nil {
			return marshalErr
		}
		if _, writeErr := conn.WriteTo(buf[:n+len(fragment.Payload)], addr); writeErr != nil {
			return writeErr
		}
		header.SequenceNumber++

		return nil
	})
	if err != nil {
		panic(err)
	}
	<-done
}
