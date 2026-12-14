package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"syscall"

	"serverpanel/internal/checks"
)

// The ICMP echo of a Ping check, as RFC 792 lays it out.
const (
	echoRequest    = 8
	echoReply      = 0
	echoHeaderSize = 8
	echoSequence   = 1
)

// echoPayload rides in the echo so that the answer is the size a ping usually is.
var echoPayload = []byte("ServerPanel-Check")

// pingSocket opens a datagram ICMP socket, which needs no rights where the kernel's
// net.ipv4.ping_group_range holds the panel's group. A refusal is checks.ErrNoPing.
func pingSocket() (*net.UDPConn, error) {
	descriptor, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, syscall.IPPROTO_ICMP)
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EPROTONOSUPPORT) {
		return nil, checks.ErrNoPing
	}
	if err != nil {
		return nil, fmt.Errorf("open a socket for pings: %w", err)
	}
	file := os.NewFile(uintptr(descriptor), "ping")
	defer file.Close()
	connection, err := net.FilePacketConn(file)
	if err != nil {
		return nil, fmt.Errorf("open a socket for pings: %w", err)
	}
	return connection.(*net.UDPConn), nil
}

// mayPing says whether the server lets the panel open a socket for pings.
func mayPing() bool {
	connection, err := pingSocket()
	if err != nil {
		return false
	}
	connection.Close()
	return true
}

// ping sends one ICMP echo to the address and waits for its answer until ctx ends. The kernel
// gives the socket the echoes that answer its own identifier only.
func ping(ctx context.Context, address netip.Addr) error {
	connection, err := pingSocket()
	if err != nil {
		return err
	}
	defer connection.Close()
	stop := context.AfterFunc(ctx, func() { connection.Close() })
	defer stop()
	if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
		if err := connection.SetDeadline(deadline); err != nil {
			return err
		}
	}
	if _, err := connection.WriteTo(echoMessage(), &net.UDPAddr{IP: address.AsSlice()}); err != nil {
		return orContextError(ctx, err)
	}
	answer := make([]byte, echoHeaderSize+len(echoPayload)+64)
	for {
		read, _, err := connection.ReadFrom(answer)
		if err != nil {
			return orContextError(ctx, err)
		}
		if read >= echoHeaderSize && answer[0] == echoReply {
			return nil
		}
	}
}

// orContextError is the context's error once it ended, which tells a timeout from a refusal.
func orContextError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// echoMessage is an echo request; the kernel puts in the socket's own identifier.
func echoMessage() []byte {
	message := make([]byte, echoHeaderSize+len(echoPayload))
	message[0] = echoRequest
	message[7] = echoSequence
	copy(message[echoHeaderSize:], echoPayload)
	sum := internetChecksum(message)
	message[2], message[3] = byte(sum>>8), byte(sum)
	return message
}

// internetChecksum is RFC 1071's checksum of the message.
func internetChecksum(message []byte) uint16 {
	var sum uint32
	for index := 0; index+1 < len(message); index += 2 {
		sum += uint32(message[index])<<8 | uint32(message[index+1])
	}
	if len(message)%2 == 1 {
		sum += uint32(message[len(message)-1]) << 8
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	return ^uint16(sum)
}
