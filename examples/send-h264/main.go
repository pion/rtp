// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

// send-h264 sends one H.264 access unit to a local RTP receiver.
package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"os"
	"time"

	"github.com/pion/rtp/v3"
	"github.com/pion/rtp/v3/codecs"
)

const maxPacketSize = 1200

type sender struct {
	conn   net.Conn
	header rtp.Header
	buf    [maxPacketSize]byte
}

func (s *sender) writePayload(fragment rtp.PayloadFragment) error {
	header := s.header
	header.Marker = fragment.Marker
	header.Timestamp += fragment.TimestampOffset

	// PacketizeTo already wrote the payload immediately after the header.
	n, err := header.MarshalTo(s.buf[:])
	if err != nil {
		return err
	}
	if _, err = s.conn.Write(s.buf[:n+len(fragment.Payload)]); err != nil {
		return err
	}
	s.header.SequenceNumber++

	return nil
}

func receiveFrame(conn *net.UDPConn) error {
	var buf [maxPacketSize]byte
	var packet rtp.Packet
	for {
		n, addr, err := conn.ReadFromUDP(buf[:])
		if err != nil {
			return err
		}
		if err := packet.Unmarshal(buf[:n]); err != nil {
			return err
		}
		fmt.Printf("Received seq=%d timestamp=%d marker=%t from %s\n", packet.SequenceNumber, packet.Timestamp, packet.Marker, addr)
		if packet.Marker {
			return nil
		}
	}
}

func run() error {
	data, err := os.ReadFile("output.h264")
	if err != nil {
		return err
	}

	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return err
	}
	defer func() { _ = receiver.Close() }()

	var dialer net.Dialer
	conn, err := dialer.DialContext(context.Background(), "udp4", receiver.LocalAddr().String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	var seed [10]byte
	if _, err = rand.Read(seed[:]); err != nil {
		return err
	}
	stream := &sender{conn: conn, header: rtp.Header{
		Version:        2,
		PayloadType:    98,
		SequenceNumber: binary.BigEndian.Uint16(seed[:2]),
		Timestamp:      binary.BigEndian.Uint32(seed[2:6]),
		SSRC:           binary.BigEndian.Uint32(seed[6:]),
	}}

	if err = receiver.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	received := make(chan error, 1)
	go func() { received <- receiveFrame(receiver) }()

	payloader := &codecs.H264Payloader{}
	// Reserve the same header space for every fragment of the access unit.
	dst := stream.buf[stream.header.MarshalSize():]
	if err = payloader.PacketizeTo(dst, rtp.MediaSample{Payload: data}, stream.writePayload); err != nil {
		return err
	}

	return <-received
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
