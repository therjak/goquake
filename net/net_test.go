// SPDX-License-Identifier: GPL-2.0-or-later

package net

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReadAck(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	out := make(chan msg, 1)
	unrel := make(chan msg, 1)
	acks := make(chan uint32, 1)
	go readUDP(c1, out, unrel, acks, nil, nil)

	var buf bytes.Buffer
	binary.Write(&buf, binary.BigEndian, uint32(8|NETFLAG_ACK))
	binary.Write(&buf, binary.BigEndian, uint32(42))
	c2.Write(buf.Bytes())

	got := <-acks
	if got != 42 {
		t.Errorf("Got wrong ack sequence")
	}
}

func TestUDPReadUnreliable(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	c1.SetDeadline(time.Time{})
	c2.SetDeadline(time.Time{})
	rel := make(chan msg, 1)
	out := make(chan msg, 1)
	acks := make(chan uint32, 1)
	go readUDP(c1, rel, out, acks, nil, nil)

	var buf bytes.Buffer
	binary.Write(&buf, binary.BigEndian, uint32(12|NETFLAG_UNRELIABLE))
	// With unreliable we can start with an arbitrary sequence number
	// as we might have missed the previous ones
	binary.Write(&buf, binary.BigEndian, uint32(42))
	buf.Write([]byte{1, 2, 45, 5})
	c2.Write(buf.Bytes())
	buf.Reset()

	got := <-out
	want := []byte{2, 1, 2, 45, 5}
	if !bytes.Equal(got.data, want) {
		t.Fatalf("Got wrong unreliable sequence. want %v, got %v", want, got.data)
	}

	// A packet we already know of should not cause a signal
	binary.Write(&buf, binary.BigEndian, uint32(12|NETFLAG_UNRELIABLE))
	binary.Write(&buf, binary.BigEndian, uint32(42))
	buf.Write([]byte{1, 2, 45, 5})
	c2.Write(buf.Bytes())
	buf.Reset()

	binary.Write(&buf, binary.BigEndian, uint32(11|NETFLAG_UNRELIABLE))
	binary.Write(&buf, binary.BigEndian, uint32(44))
	buf.Write([]byte{83, 212, 43})
	c2.Write(buf.Bytes())
	buf.Reset()

	got = <-out
	want = []byte{2, 83, 212, 43}
	if !bytes.Equal(got.data, want) {
		t.Fatalf("Got wrong unreliable sequence. want %v, got %v", want, got.data)
	}

	// An old packet should not cause a signal
	binary.Write(&buf, binary.BigEndian, uint32(14|NETFLAG_UNRELIABLE))
	binary.Write(&buf, binary.BigEndian, uint32(30))
	buf.Write([]byte{11, 21, 3, 23, 23, 23})
	c2.Write(buf.Bytes())
	buf.Reset()

	binary.Write(&buf, binary.BigEndian, uint32(16|NETFLAG_UNRELIABLE))
	binary.Write(&buf, binary.BigEndian, uint32(45))
	buf.Write([]byte{25, 11, 53, 62, 62, 66, 67, 68})
	c2.Write(buf.Bytes())
	buf.Reset()

	got = <-out
	want = []byte{2, 25, 11, 53, 62, 62, 66, 67, 68}
	if !bytes.Equal(got.data, want) {
		t.Fatalf("Got wrong unreliable sequence. want %v, got %v", want, got.data)
	}
}

func TestUDPReadReliableSinglePacket(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	c1.SetDeadline(time.Time{})
	c2.SetDeadline(time.Time{})
	out := make(chan msg, 1)
	unrel := make(chan msg, 1)
	acks := make(chan uint32, 1)
	ret := make([]byte, 8) // For the ACK
	go readUDP(c1, out, unrel, acks, nil, nil)

	var buf bytes.Buffer
	binary.Write(&buf, binary.BigEndian, uint32(12|NETFLAG_DATA|NETFLAG_EOM))
	// With reliable we have to start with sequence number 0
	binary.Write(&buf, binary.BigEndian, uint32(0))
	buf.Write([]byte{1, 2, 45, 5})
	c2.Write(buf.Bytes())
	buf.Reset()
	if i, err := c2.Read(ret); err != nil || i != 8 {
		t.Fatalf("Could not read ACK")
	}
	wantRet := []byte{0, 2, 0, 8, 0, 0, 0, 0} // ACK(2), len(8), seq(0)
	if !bytes.Equal(ret, wantRet) {
		t.Errorf("wrong Ack. want %v got %v", wantRet, ret)
	}

	got := <-out
	want := []byte{1, 1, 2, 45, 5}
	if !bytes.Equal(got.data, want) {
		t.Fatalf("Got wrong unreliable sequence. want %v, got %v", want, got.data)
	}

	// A packet we already know of should not cause a signal but still cause an ACK
	binary.Write(&buf, binary.BigEndian, uint32(12|NETFLAG_DATA|NETFLAG_EOM))
	binary.Write(&buf, binary.BigEndian, uint32(0))
	buf.Write([]byte{1, 2, 45, 5})
	c2.Write(buf.Bytes())
	buf.Reset()
	if _, err := c2.Read(ret); err != nil {
		t.Fatalf("Could not read ACK")
	}
	wantRet = []byte{0, 2, 0, 8, 0, 0, 0, 0}
	if !bytes.Equal(ret, wantRet) {
		t.Errorf("wrong Ack. want %v got %v", wantRet, ret)
	}

	// A new message should still count
	binary.Write(&buf, binary.BigEndian, uint32(11|NETFLAG_DATA|NETFLAG_EOM))
	binary.Write(&buf, binary.BigEndian, uint32(1)) // increment sequence
	buf.Write([]byte{83, 212, 43})
	c2.Write(buf.Bytes())
	buf.Reset()
	if _, err := c2.Read(ret); err != nil {
		t.Fatalf("Could not read ACK")
	}
	wantRet = []byte{0, 2, 0, 8, 0, 0, 0, 1}
	if !bytes.Equal(ret, wantRet) {
		t.Errorf("wrong Ack. want %v got %v", wantRet, ret)
	}

	got = <-out
	want = []byte{1, 83, 212, 43}
	if !bytes.Equal(got.data, want) {
		t.Fatalf("Got wrong unreliable sequence. want %v, got %v", want, got.data)
	}
}

func TestUDPReadDualMessage(t *testing.T) {
	// Verify that we do not reuse the memory of the outgoing message in an invalid way
	c1, c2 := net.Pipe()
	defer c2.Close()
	c1.SetDeadline(time.Time{})
	c2.SetDeadline(time.Time{})
	rel := make(chan msg, 1)
	out := make(chan msg, 4)
	acks := make(chan uint32, 1)
	go readUDP(c1, rel, out, acks, nil, nil)

	go func() {
		// For this bug to happen we need to send from a different go routine.
		var buf bytes.Buffer
		binary.Write(&buf, binary.BigEndian, uint32(57|NETFLAG_UNRELIABLE))
		binary.Write(&buf, binary.BigEndian, uint32(0))
		// I am not sure about the slice internals but this is a real message and
		// it produced this error.
		buf.Write([]byte{2, 7, 180, 232, 18, 67, 15, 34, 70, 12, 20, 1, 17, 0, 0,
			65, 100, 0, 25, 25, 0, 0, 0, 1, 207, 1, 2, 7, 167, 4, 253, 0, 54, 64, 3,
			128, 46, 128, 47, 128, 59, 128, 65, 128, 81, 128, 82, 128, 83})
		c2.Write(buf.Bytes())
		buf.Reset()

		binary.Write(&buf, binary.BigEndian, uint32(58|NETFLAG_UNRELIABLE))
		binary.Write(&buf, binary.BigEndian, uint32(1))
		buf.Write([]byte{2, 7, 80, 237, 18, 67, 15, 162, 66, 12, 20, 0, 1, 17, 0,
			0, 65, 100, 0, 25, 25, 0, 0, 0, 1, 207, 1, 2, 7, 213, 4, 253, 0, 54, 62,
			3, 128, 46, 128, 47, 128, 59, 128, 65, 128, 81, 128, 82, 128, 83})
		c2.Write(buf.Bytes())
		buf.Reset()
	}()

	got := <-out
	want := []byte{2, 2, 7, 180, 232, 18, 67, 15, 34, 70, 12, 20, 1, 17, 0, 0,
		65, 100, 0, 25, 25, 0, 0, 0, 1, 207, 1, 2, 7, 167, 4, 253, 0, 54, 64, 3,
		128, 46, 128, 47, 128, 59, 128, 65, 128, 81, 128, 82, 128, 83}
	if !bytes.Equal(got.data, want) {
		t.Fatalf("Got wrong unreliable message 1. want %v, got %v", want, got.data)
	}
	got = <-out
	want = []byte{2, 2, 7, 80, 237, 18, 67, 15, 162, 66, 12, 20, 0, 1, 17, 0,
		0, 65, 100, 0, 25, 25, 0, 0, 0, 1, 207, 1, 2, 7, 213, 4, 253, 0, 54, 62,
		3, 128, 46, 128, 47, 128, 59, 128, 65, 128, 81, 128, 82, 128, 83}
	if !bytes.Equal(got.data, want) {
		t.Fatalf("Got wrong unreliable message 2. want %v, got %v", want, got.data)
	}
}

func TestUDPReadReliableMultiPacket(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	c1.SetDeadline(time.Time{})
	c2.SetDeadline(time.Time{})
	out := make(chan msg, 1)
	unrel := make(chan msg, 1)
	acks := make(chan uint32, 1)
	ret := make([]byte, 8) // For the ACK
	go readUDP(c1, out, unrel, acks, nil, nil)

	var buf bytes.Buffer
	binary.Write(&buf, binary.BigEndian, uint32(12|NETFLAG_DATA))
	// With reliable we have to start with sequence number 0
	binary.Write(&buf, binary.BigEndian, uint32(0))
	buf.Write([]byte{1, 2, 45, 5})
	c2.Write(buf.Bytes())
	buf.Reset()
	if i, err := c2.Read(ret); err != nil || i != 8 {
		t.Fatalf("Could not read ACK")
	}
	wantRet := []byte{0, 2, 0, 8, 0, 0, 0, 0} // ACK(2), len(8), seq(0)
	if !bytes.Equal(ret, wantRet) {
		t.Errorf("wrong Ack. want %v got %v", wantRet, ret)
	}

	binary.Write(&buf, binary.BigEndian, uint32(11|NETFLAG_DATA|NETFLAG_EOM))
	binary.Write(&buf, binary.BigEndian, uint32(1)) // increment sequence
	buf.Write([]byte{83, 212, 43})
	c2.Write(buf.Bytes())
	buf.Reset()
	if _, err := c2.Read(ret); err != nil {
		t.Fatalf("Could not read ACK")
	}
	wantRet = []byte{0, 2, 0, 8, 0, 0, 0, 1}
	if !bytes.Equal(ret, wantRet) {
		t.Errorf("wrong Ack. want %v got %v", wantRet, ret)
	}

	got := <-out
	want := []byte{1, 1, 2, 45, 5, 83, 212, 43} // 1 + msg1 + msg2
	if !bytes.Equal(got.data, want) {
		t.Fatalf("Got wrong unreliable sequence. want %v, got %v", want, got.data)
	}
}

func TestUDPWriteUnreliable(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	c1.SetDeadline(time.Time{})
	c2.SetDeadline(time.Time{})
	reliableIn := make(chan msg, 1)
	unreliableIn := make(chan msg, 1)
	acks := make(chan uint32, 1)
	defer close(acks)
	go writeUDP(c1, reliableIn, unreliableIn, acks, nil, nil, nil)

	unreliableIn <- msg{data: []byte{2, 1, 2, 45, 5}}
	got := make([]byte, 50)
	i, err := c2.Read(got)
	if err != nil {
		t.Fatalf("Could not read from connection: %v", err)
	}
	if i != 4+8 {
		t.Errorf("Got wrong number of bytes: want %v got %v", 4+8, i)
	}
	want := []byte{0, 0x10, 0, 12, 0, 0, 0, 0, 1, 2, 45, 5}
	if !bytes.Equal(want, got[:i]) {
		t.Errorf("Got wrong message: want %v, got %v", want, got[:i])
	}

	unreliableIn <- msg{data: []byte{2, 84, 212, 43}}
	i, err = c2.Read(got)
	if err != nil {
		t.Fatalf("Could not read from connection: %v", err)
	}
	if i != 3+8 {
		t.Errorf("Got wrong number of bytes: want %v got %v", 3+8, i)
	}
	want = []byte{0, 0x10, 0, 11, 0, 0, 0, 1, 84, 212, 43}
	if !bytes.Equal(want, got[:i]) {
		t.Errorf("Got wrong message: want %v, got %v", want, got[:i])
	}
}

func TestUDPWriteReliable(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	c1.SetDeadline(time.Time{})
	c2.SetDeadline(time.Time{})
	reliableIn := make(chan msg, 1)
	unreliableIn := make(chan msg, 1)
	acks := make(chan uint32, 1)
	defer close(acks)
	go writeUDP(c1, reliableIn, unreliableIn, acks, nil, nil, nil)

	reliableIn <- msg{data: []byte{1, 1, 2, 45, 5}}
	got := make([]byte, 50)
	i, err := c2.Read(got)
	if err != nil {
		t.Fatalf("Could not read from connection: %v", err)
	}
	if i != 4+8 {
		t.Errorf("Got wrong number of bytes: want %v got %v", 4+8, i)
	}
	// 0x00 0x09 == NETFLAG_DATA + NETFLAG_EOM
	want := []byte{0, 0x09, 0, 12, 0, 0, 0, 0, 1, 2, 45, 5}
	if !bytes.Equal(want, got[:i]) {
		t.Errorf("Got wrong message: want %v, got %v", want, got[:i])
	}
	// Queue next reliable message while first is still unacked; it must wait for ACK.
	reliableIn <- msg{data: []byte{1, 84, 212, 43}}
	acks <- 0 // ack the sequence 0,0,0,0

	i, err = c2.Read(got)
	if err != nil {
		t.Fatalf("Could not read from connection: %v", err)
	}
	if i != 3+8 {
		t.Errorf("Got wrong number of bytes: want %v got %v", 3+8, i)
	}
	want = []byte{0, 0x09, 0, 11, 0, 0, 0, 1, 84, 212, 43}
	if !bytes.Equal(want, got[:i]) {
		t.Errorf("Got wrong message: want %v, got %v", want, got[:i])
	}
	acks <- 1 // ack the 0,0,0,1
}

func TestUDPWriteReliableSplitAtMTU(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	reliableIn := make(chan msg, 1)
	unreliableIn := make(chan msg, 1)
	acks := make(chan uint32, 1)
	reliableReady := make(chan struct{}, 1)
	defer close(acks)
	go writeUDP(c1, reliableIn, unreliableIn, acks, reliableReady, nil, nil)

	payload := make([]byte, DATAGRAM_MTU*2+5)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	m := make([]byte, len(payload)+1)
	m[0] = 1
	copy(m[1:], payload)
	reliableIn <- msg{data: m}

	wantChunks := []struct {
		seq   uint32
		flags uint32
		data  []byte
	}{
		{seq: 0, flags: NETFLAG_DATA, data: payload[:DATAGRAM_MTU]},
		{seq: 1, flags: NETFLAG_DATA, data: payload[DATAGRAM_MTU : DATAGRAM_MTU*2]},
		{seq: 2, flags: NETFLAG_DATA | NETFLAG_EOM, data: payload[DATAGRAM_MTU*2:]},
	}

	got := make([]byte, DATAGRAM_MTU+64)
	for i, wc := range wantChunks {
		n, err := c2.Read(got)
		if err != nil {
			t.Fatalf("fragment %d read failed: %v", i, err)
		}
		if n != len(wc.data)+8 {
			t.Fatalf("fragment %d len = %d, want %d", i, n, len(wc.data)+8)
		}
		header := binary.BigEndian.Uint32(got[:4])
		seq := binary.BigEndian.Uint32(got[4:8])
		if header != uint32(n)|wc.flags {
			t.Fatalf("fragment %d header = %#x, want %#x", i, header, uint32(n)|wc.flags)
		}
		if seq != wc.seq {
			t.Fatalf("fragment %d seq = %d, want %d", i, seq, wc.seq)
		}
		if !bytes.Equal(got[8:n], wc.data) {
			t.Fatalf("fragment %d payload mismatch", i)
		}
		acks <- wc.seq
		if i < len(wantChunks)-1 {
			select {
			case <-reliableReady:
				t.Fatalf("reliableReady signaled early after fragment %d", i)
			default:
			}
		}
	}

	select {
	case <-reliableReady:
	case <-time.After(time.Second):
		t.Fatal("reliableReady not signaled after final fragment ACK")
	}
}

func TestUDPWriteUnreliableRejectsOversized(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	conn := newUDPConnection(c1)
	defer conn.Close()

	oversized := make([]byte, maxMessage-8+1)
	if got := conn.SendUnreliableMessage(oversized); got != 0 {
		t.Fatalf("SendUnreliableMessage(oversized) = %d, want 0", got)
	}

	// A normal unreliable message afterwards must still be sent cleanly with seq 0.
	if got := conn.SendUnreliableMessage([]byte{0x12, 0x34}); got != 1 {
		t.Fatalf("SendUnreliableMessage(small) = %d, want 1", got)
	}
	buf := make([]byte, 64)
	n, err := c2.Read(buf)
	if err != nil {
		t.Fatalf("c2.Read failed: %v", err)
	}
	want := []byte{0, 0x10, 0, 10, 0, 0, 0, 0, 0x12, 0x34}
	if !bytes.Equal(buf[:n], want) {
		t.Fatalf("got %x, want %x", buf[:n], want)
	}
}

// Missing tests:
// Resend case if no ack for UDPWriteReliable (find good way to mock the timer)

func TestLoopbackConcurrentSendReceiveClose(t *testing.T) {
	clientConn, err := Connect(LocalAddress)
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	serverConn := CheckNewConnections()
	if serverConn == nil {
		t.Fatalf("CheckNewConnections returned nil")
	}

	var wg sync.WaitGroup
	wg.Add(2)

	// Client goroutine sending reliable + unreliable messages and closing
	go func() {
		defer wg.Done()
		for i := range 50 {
			clientConn.SendUnreliableMessage([]byte{byte(i)})
			if i%5 == 0 {
				clientConn.SendMessage([]byte{byte(i), 0xaa})
			}
			_, _ = clientConn.GetMessage()
		}
		clientConn.Close()
		// Double-close must be safe
		clientConn.Close()
	}()

	// Server goroutine reading, replying, and closing concurrently
	go func() {
		defer wg.Done()
		for i := range 50 {
			_, _ = serverConn.GetMessage()
			serverConn.SendUnreliableMessage([]byte{byte(i), 0xbb})
			if i%7 == 0 {
				serverConn.SendMessage([]byte{byte(i), 0xcc})
			}
		}
		serverConn.Close()
	}()

	wg.Wait()
}

func TestLoopbackGetMessageAfterClose(t *testing.T) {
	t.Run("peer close drains buffered messages", func(t *testing.T) {
		clientConn, err := Connect(LocalAddress)
		if err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		serverConn := CheckNewConnections()
		if serverConn == nil {
			t.Fatalf("CheckNewConnections returned nil")
		}
		defer serverConn.Close()

		if got := clientConn.SendMessage([]byte{0x42}); got != 1 {
			t.Fatalf("SendMessage = %d, want 1", got)
		}
		clientConn.Close()

		// Send/CanSend after peer close must report closed without dropping buffered incoming messages.
		if serverConn.CanSendMessage() {
			t.Fatal("CanSendMessage = true after peer close")
		}
		if got := serverConn.SendMessage([]byte{0x01}); got != -1 {
			t.Fatalf("SendMessage = %d, want -1", got)
		}
		if got := serverConn.SendUnreliableMessage([]byte{0x01}); got != -1 {
			t.Fatalf("SendUnreliableMessage = %d, want -1", got)
		}

		data, err := serverConn.GetMessage()
		if err != nil {
			t.Fatalf("GetMessage returned unexpected error before draining: %v", err)
		}
		if !bytes.Equal(data, []byte{1, 0x42}) {
			t.Fatalf("GetMessage = %x, want 0142", data)
		}

		data, err = serverConn.GetMessage()
		if err == nil {
			t.Fatalf("GetMessage after drain returned nil error, data=%x", data)
		}
	})

	t.Run("self close fails immediately", func(t *testing.T) {
		clientConn, err := Connect(LocalAddress)
		if err != nil {
			t.Fatalf("Connect failed: %v", err)
		}
		serverConn := CheckNewConnections()
		if serverConn == nil {
			t.Fatalf("CheckNewConnections returned nil")
		}
		defer clientConn.Close()

		if got := clientConn.SendMessage([]byte{0x42}); got != 1 {
			t.Fatalf("SendMessage = %d, want 1", got)
		}
		serverConn.Close()

		data, err := serverConn.GetMessage()
		if err == nil {
			t.Fatalf("GetMessage after self Close returned nil error, data=%x", data)
		}
	})
}

func TestLocalConnectQueueFullAndDrain(t *testing.T) {
	Shutdown()
	defer Shutdown()

	var clients []*Connection
	for i := range cap(loopAcceptChan) {
		c, err := Connect(LocalAddress)
		if err != nil {
			t.Fatalf("Connect %d failed: %v", i, err)
		}
		clients = append(clients, c)
	}

	// Next connect must return an error instead of blocking forever.
	if c, err := Connect(LocalAddress); err == nil {
		c.Close()
		t.Fatalf("expected error when local connect queue is full, got nil")
	}

	netMu.RLock()
	numTracked := len(conuuids)
	netMu.RUnlock()
	if numTracked != cap(loopAcceptChan) {
		t.Fatalf("conuuids len = %d, want %d", numTracked, cap(loopAcceptChan))
	}

	// Shutdown must drain pending loopback connections and clean up conuuids.
	Shutdown()

	if conn := CheckNewConnections(); conn != nil {
		conn.Close()
		t.Fatalf("expected nil from CheckNewConnections after Shutdown")
	}

	netMu.RLock()
	numTracked = len(conuuids)
	netMu.RUnlock()
	if numTracked != 0 {
		t.Fatalf("conuuids len after Shutdown = %d, want 0", numTracked)
	}

	// Unaccepted clients should observe their peer as closed.
	for i, c := range clients {
		if _, err := c.GetMessage(); err == nil {
			t.Fatalf("client %d GetMessage returned nil error after Shutdown", i)
		}
	}
}

func TestListenAndStopListenPreservePendingLoopback(t *testing.T) {
	Shutdown()
	defer Shutdown()

	origPort := Port()
	SetPort(0)
	defer SetPort(origPort)

	clientConn, err := Connect(LocalAddress)
	if err != nil {
		t.Fatalf("Connect(LOCAL) failed: %v", err)
	}
	defer clientConn.Close()

	// Starting or stopping UDP listening must not close pending loopback connections.
	Listen(4)
	if !Listening() {
		t.Fatalf("expected Listening() to be true after Listen(4)")
	}
	StopListen()

	if res := clientConn.SendMessage([]byte("hello")); res != 1 {
		t.Fatalf("SendMessage after Listen/StopListen = %d, want 1", res)
	}

	serverConn := CheckNewConnections()
	if serverConn == nil {
		t.Fatalf("expected pending loopback connection from CheckNewConnections")
	}
	defer serverConn.Close()

	data, err := serverConn.GetMessage()
	if err != nil {
		t.Fatalf("server GetMessage failed: %v", err)
	}
	if string(data) != "\x01hello" {
		t.Fatalf("got %q, want %q", data, "\x01hello")
	}
}

func TestLoopbackReliableUnreliableIsolationAndNonBlocking(t *testing.T) {
	clientConn, err := Connect(LocalAddress)
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer clientConn.Close()
	serverConn := CheckNewConnections()
	if serverConn == nil {
		t.Fatalf("CheckNewConnections returned nil")
	}
	defer serverConn.Close()

	// Fill unreliable channel completely; reliable sends must still succeed.
	for i := range chanBufLength {
		if got := clientConn.SendUnreliableMessage([]byte{byte(i)}); got != 1 {
			t.Fatalf("SendUnreliableMessage %d = %d, want 1", i, got)
		}
	}
	if got := clientConn.SendUnreliableMessage([]byte{0xff}); got != 0 {
		t.Fatalf("SendUnreliableMessage when full = %d, want 0", got)
	}

	// Fill reliable channel completely; next SendMessage must return 0 (not block).
	for i := range chanBufLength {
		if got := clientConn.SendMessage([]byte{byte(i)}); got != 1 {
			t.Fatalf("SendMessage %d = %d, want 1", i, got)
		}
	}
	if clientConn.CanSendMessage() {
		t.Fatalf("CanSendMessage = true when reliable buffer is full")
	}
	if got := clientConn.SendMessage([]byte{0xee}); got != 0 {
		t.Fatalf("SendMessage when full = %d, want 0", got)
	}

	// GetMessage prioritizes reliable messages before unreliable ones.
	data, err := serverConn.GetMessage()
	if err != nil {
		t.Fatalf("GetMessage failed: %v", err)
	}
	if !bytes.Equal(data, []byte{1, 0}) {
		t.Fatalf("first GetMessage = %x, want 0100", data)
	}
	if !clientConn.CanSendMessage() {
		t.Fatalf("CanSendMessage = false after draining one reliable message")
	}
}

func TestUDPReadUnblocksOnCloseWhenBufferFull(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()

	rel := make(chan msg, 1)
	unrel := make(chan msg, 1)
	acks := make(chan uint32, 1)
	closed := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		readUDP(c1, rel, unrel, acks, closed, nil)
	}()

	ackBuf := make([]byte, 8)
	writeReliable := func(seq uint32, readAck bool) {
		var buf bytes.Buffer
		binary.Write(&buf, binary.BigEndian, uint32(9|NETFLAG_DATA|NETFLAG_EOM))
		binary.Write(&buf, binary.BigEndian, seq)
		buf.WriteByte(byte(seq))
		if _, err := c2.Write(buf.Bytes()); err != nil {
			t.Fatalf("c2.Write(%d) failed: %v", seq, err)
		}
		if readAck {
			if _, err := c2.Read(ackBuf); err != nil {
				t.Fatalf("c2.Read(ack %d) failed: %v", seq, err)
			}
		}
	}

	// First packet fills rel and is ACKed; second packet blocks readUDP on rel <- m before ACKing.
	writeReliable(0, true)
	writeReliable(1, false)

	close(closed)
	c1.Close()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("readUDP did not exit after closed channel was closed")
	}
}

func TestUDPReadUnreliableOverflowDoesNotBlockAcksOrReliable(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	conn := newUDPConnection(c1)
	defer conn.Close()

	// Send a reliable message so writeUDP is waiting for ACK 0.
	if got := conn.SendMessage([]byte{0xaa}); got != 1 {
		t.Fatalf("SendMessage = %d, want 1", got)
	}
	pktBuf := make([]byte, 64)
	if _, err := c2.Read(pktBuf); err != nil {
		t.Fatalf("c2.Read failed: %v", err)
	}
	if conn.CanSendMessage() {
		t.Fatal("CanSendMessage = true while unacked")
	}

	// Flood unreliable packets well past chanBufLength without calling GetMessage().
	var buf bytes.Buffer
	for seq := range uint32(chanBufLength + 4) {
		buf.Reset()
		binary.Write(&buf, binary.BigEndian, uint32(9|NETFLAG_UNRELIABLE))
		binary.Write(&buf, binary.BigEndian, seq)
		buf.WriteByte(byte(seq))
		if _, err := c2.Write(buf.Bytes()); err != nil {
			t.Fatalf("c2.Write(unreliable %d) failed: %v", seq, err)
		}
	}

	// ACK 0 must still be processed immediately despite full unreliableIn.
	buf.Reset()
	binary.Write(&buf, binary.BigEndian, uint32(8|NETFLAG_ACK))
	binary.Write(&buf, binary.BigEndian, uint32(0))
	if _, err := c2.Write(buf.Bytes()); err != nil {
		t.Fatalf("c2.Write(ack) failed: %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for !conn.CanSendMessage() {
		if time.Now().After(deadline) {
			t.Fatal("ACK was starved while unreliableIn was full")
		}
		time.Sleep(time.Millisecond)
	}

	// An incoming reliable packet must also still be accepted and prioritized over unreliable.
	buf.Reset()
	binary.Write(&buf, binary.BigEndian, uint32(9|NETFLAG_DATA|NETFLAG_EOM))
	binary.Write(&buf, binary.BigEndian, uint32(0))
	buf.WriteByte(0x77)
	if _, err := c2.Write(buf.Bytes()); err != nil {
		t.Fatalf("c2.Write(reliable) failed: %v", err)
	}
	ackBuf := make([]byte, 8)
	if _, err := c2.Read(ackBuf); err != nil {
		t.Fatalf("c2.Read(reliable ack) failed: %v", err)
	}

	deadline = time.Now().Add(time.Second)
	for len(conn.reliableIn) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("reliable message was not buffered in reliableIn")
		}
		time.Sleep(time.Millisecond)
	}

	data, err := conn.GetMessage()
	if err != nil {
		t.Fatalf("GetMessage failed: %v", err)
	}
	if !bytes.Equal(data, []byte{1, 0x77}) {
		t.Fatalf("GetMessage = %x, want 0177", data)
	}
}

func TestUDPConnectionTransportErrorMarksSendClosed(t *testing.T) {
	c1, c2 := net.Pipe()
	conn := newUDPConnection(c1)
	defer conn.Close()

	// Send one unreliable packet from peer so it is buffered in conn.unreliableIn,
	// then close the peer side of the pipe.
	var buf bytes.Buffer
	binary.Write(&buf, binary.BigEndian, uint32(9|NETFLAG_UNRELIABLE))
	binary.Write(&buf, binary.BigEndian, uint32(0))
	buf.WriteByte(0x55)
	if _, err := c2.Write(buf.Bytes()); err != nil {
		t.Fatalf("c2.Write failed: %v", err)
	}
	c2.Close()

	select {
	case <-conn.peerClosed:
	case <-time.After(time.Second):
		t.Fatal("peerClosed was not closed after transport error")
	}

	// Send/CanSend must immediately observe the dead transport without waiting for GetMessage
	// and without dropping buffered incoming messages.
	if conn.CanSendMessage() {
		t.Fatal("CanSendMessage = true after transport closed")
	}
	if got := conn.SendMessage([]byte{0x01}); got != -1 {
		t.Fatalf("SendMessage = %d, want -1", got)
	}
	if got := conn.SendUnreliableMessage([]byte{0x01}); got != -1 {
		t.Fatalf("SendUnreliableMessage = %d, want -1", got)
	}

	// Buffered message should still be drained before GetMessage reports closure.
	data, err := conn.GetMessage()
	if err != nil {
		t.Fatalf("GetMessage returned unexpected error before draining: %v", err)
	}
	if !bytes.Equal(data, []byte{2, 0x55}) {
		t.Fatalf("GetMessage = %x, want 0255", data)
	}
	if _, err := conn.GetMessage(); err == nil {
		t.Fatal("GetMessage after drain returned nil error")
	}
}

func TestUDPConnectionReliableWaitsForAck(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	conn := newUDPConnection(c1)
	defer conn.Close()

	if !conn.CanSendMessage() {
		t.Fatal("CanSendMessage = false initially, want true")
	}
	if got := conn.SendMessage([]byte{1, 2, 3}); got != 1 {
		t.Fatalf("first SendMessage = %d, want 1", got)
	}

	// Read the first reliable packet so we know writeUDP has drained reliableOut.
	got := make([]byte, 64)
	n, err := c2.Read(got)
	if err != nil {
		t.Fatalf("c2.Read(1) failed: %v", err)
	}
	want1 := []byte{0, 0x09, 0, 11, 0, 0, 0, 0, 1, 2, 3}
	if !bytes.Equal(got[:n], want1) {
		t.Fatalf("first packet = %x, want %x", got[:n], want1)
	}

	// While unacked, CanSendMessage must be false and a second SendMessage must return 0.
	if conn.CanSendMessage() {
		t.Fatal("CanSendMessage = true while first reliable message is unacked")
	}
	if got := conn.SendMessage([]byte{4, 5}); got != 0 {
		t.Fatalf("second SendMessage while unacked = %d, want 0", got)
	}

	// Send ACK for sequence 0.
	var ack bytes.Buffer
	binary.Write(&ack, binary.BigEndian, uint32(8|NETFLAG_ACK))
	binary.Write(&ack, binary.BigEndian, uint32(0))
	if _, err := c2.Write(ack.Bytes()); err != nil {
		t.Fatalf("c2.Write(ack) failed: %v", err)
	}

	// Wait until ACK is processed and reliableReady becomes available.
	deadline := time.Now().Add(time.Second)
	for !conn.CanSendMessage() {
		if time.Now().After(deadline) {
			t.Fatal("CanSendMessage stayed false after ACK")
		}
		time.Sleep(time.Millisecond)
	}

	if got := conn.SendMessage([]byte{4, 5}); got != 1 {
		t.Fatalf("SendMessage after ACK = %d, want 1", got)
	}
	n, err = c2.Read(got)
	if err != nil {
		t.Fatalf("c2.Read(2) failed: %v", err)
	}
	want2 := []byte{0, 0x09, 0, 10, 0, 0, 0, 1, 4, 5}
	if !bytes.Equal(got[:n], want2) {
		t.Fatalf("second packet = %x, want %x", got[:n], want2)
	}
}

func TestStopListenUnblocksFullListenChan(t *testing.T) {
	StopListen()
	defer StopListen()

	con, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP failed: %v", err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})

	netMu.Lock()
	listenConn = con
	listenStop = stop
	listenDone = done
	netMu.Unlock()

	go func() {
		defer close(done)
		listenToNewClients(con, listenChan, stop)
	}()

	sender, err := net.DialUDP("udp", nil, con.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("DialUDP failed: %v", err)
	}
	defer sender.Close()

	// Fill listenChan and send an extra request so listenToNewClients blocks on listenChan <- ...
	for range cap(listenChan) + 2 {
		if _, err := sender.Write([]byte(connectRequest)); err != nil {
			t.Fatalf("sender.Write failed: %v", err)
		}
	}

	deadline := time.Now().Add(time.Second)
	for len(listenChan) < cap(listenChan) {
		if time.Now().After(deadline) {
			t.Fatalf("listenChan len = %d, want %d", len(listenChan), cap(listenChan))
		}
		time.Sleep(time.Millisecond)
	}

	stopped := make(chan struct{})
	go func() {
		StopListen()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("StopListen did not return while listenChan was full")
	}

	select {
	case <-done:
	default:
		t.Fatal("listenToNewClients goroutine did not exit before StopListen returned")
	}

	if got := len(listenChan); got != 0 {
		t.Fatalf("listenChan len after StopListen = %d, want 0", got)
	}
}

func TestCheckNewConnectionsDuplicateUDPAddr(t *testing.T) {
	StopListen()
	defer StopListen()

	listener, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP failed: %v", err)
	}
	defer listener.Close()

	clientSock, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("client ListenUDP failed: %v", err)
	}
	defer clientSock.Close()

	clientAddr := clientSock.LocalAddr().(*net.UDPAddr)

	// First request creates a new connection and sends CCREP_ACCEPT.
	listenChan <- listenRequest{
		addr: &net.UDPAddr{IP: append(net.IP(nil), clientAddr.IP...), Port: clientAddr.Port, Zone: clientAddr.Zone},
		conn: listener,
	}
	conn := CheckNewConnections()
	if conn == nil {
		t.Fatal("first CheckNewConnections returned nil, want connection")
	}
	defer conn.Close()

	wantPort := conn.con.LocalAddr().(*net.UDPAddr).Port
	readAcceptPort := func(label string) int {
		t.Helper()
		if err := clientSock.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("%s SetReadDeadline failed: %v", label, err)
		}
		buf := make([]byte, 32)
		n, _, err := clientSock.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("%s ReadFromUDP failed: %v", label, err)
		}
		if n != 9 || binary.BigEndian.Uint32(buf[:4]) != NETFLAG_CTL|9 || buf[4] != CCREP_ACCEPT {
			t.Fatalf("%s got unexpected packet: %x", label, buf[:n])
		}
		return int(binary.LittleEndian.Uint32(buf[5:9]))
	}
	if gotPort := readAcceptPort("initial accept"); gotPort != wantPort {
		t.Fatalf("initial CCREP_ACCEPT port = %d, want %d", gotPort, wantPort)
	}

	// Second request within 2s with a distinct *net.UDPAddr having the same IP/port
	// must be detected as existing and resend CCREP_ACCEPT with the same port.
	listenChan <- listenRequest{
		addr: &net.UDPAddr{IP: append(net.IP(nil), clientAddr.IP...), Port: clientAddr.Port, Zone: clientAddr.Zone},
		conn: listener,
	}
	if dup := CheckNewConnections(); dup != nil {
		dup.Close()
		t.Fatal("duplicate CheckNewConnections returned a new connection, want nil")
	}
	if gotPort := readAcceptPort("resent accept"); gotPort != wantPort {
		t.Fatalf("resent CCREP_ACCEPT port = %d, want %d", gotPort, wantPort)
	}

	// Third request after 2s while connection is still active must NOT kick it.
	conn.connectTime = time.Now().Add(-3 * time.Second)
	conn.lastRecv.Store(time.Now().Add(-staleReconnectIdleTimeout - time.Second).UnixNano())
	// Send a valid unreliable packet from clientSock to the dedicated server port to refresh lastRecv.
	var pkt bytes.Buffer
	binary.Write(&pkt, binary.BigEndian, uint32(9|NETFLAG_UNRELIABLE))
	binary.Write(&pkt, binary.BigEndian, uint32(0))
	pkt.WriteByte(0x42)
	if _, err := clientSock.WriteToUDP(pkt.Bytes(), conn.con.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatalf("clientSock.WriteToUDP failed: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		data, err := conn.GetMessage()
		if err != nil {
			t.Fatalf("conn.GetMessage failed: %v", err)
		}
		if data != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for valid packet to refresh lastRecv")
		}
		time.Sleep(time.Millisecond)
	}

	listenChan <- listenRequest{
		addr: &net.UDPAddr{IP: append(net.IP(nil), clientAddr.IP...), Port: clientAddr.Port, Zone: clientAddr.Zone},
		conn: listener,
	}
	if active := CheckNewConnections(); active != nil {
		active.Close()
		t.Fatal("active duplicate CheckNewConnections returned a new connection, want nil")
	}
	select {
	case <-conn.closed:
		t.Fatal("active existing connection was closed by duplicate CCREQ_CONNECT")
	default:
	}

	// Fourth request after 2s when connection has been idle past staleReconnectIdleTimeout must close it.
	conn.lastRecv.Store(time.Now().Add(-staleReconnectIdleTimeout - time.Second).UnixNano())
	listenChan <- listenRequest{
		addr: &net.UDPAddr{IP: append(net.IP(nil), clientAddr.IP...), Port: clientAddr.Port, Zone: clientAddr.Zone},
		conn: listener,
	}
	if stale := CheckNewConnections(); stale != nil {
		stale.Close()
		t.Fatal("stale duplicate CheckNewConnections returned a new connection, want nil")
	}
	select {
	case <-conn.closed:
	default:
		t.Fatal("stale existing connection was not closed")
	}
}

func TestConcurrentListenAndStopListen(t *testing.T) {
	StopListen()
	defer StopListen()

	oldPort := Port()
	SetPort(0)
	defer SetPort(oldPort)

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 20 {
				Listen(4)
				_ = Listening()
				StopListen()
			}
		})
	}
	wg.Wait()

	StopListen()
	if Listening() {
		t.Fatal("Listening() = true after final StopListen()")
	}
}

func TestSplitHostPort(t *testing.T) {
	tests := []struct {
		in          string
		defaultPort int
		wantHost    string
		wantPort    int
		wantErr     bool
	}{
		{in: "127.0.0.1", defaultPort: 26000, wantHost: "127.0.0.1", wantPort: 26000},
		{in: "127.0.0.1:26001", defaultPort: 26000, wantHost: "127.0.0.1", wantPort: 26001},
		{in: "::1", defaultPort: 26000, wantHost: "::1", wantPort: 26000},
		{in: "[::1]", defaultPort: 26000, wantHost: "::1", wantPort: 26000},
		{in: "[::1]:26001", defaultPort: 26000, wantHost: "::1", wantPort: 26001},
		{in: "localhost", defaultPort: 26000, wantHost: "localhost", wantPort: 26000},
		{in: "localhost:26002", defaultPort: 26000, wantHost: "localhost", wantPort: 26002},
		{in: "localhost:notaport", defaultPort: 26000, wantErr: true},
		{in: "localhost:70000", defaultPort: 26000, wantErr: true},
	}

	for _, tc := range tests {
		h, p, err := splitHostPort(tc.in, tc.defaultPort)
		if tc.wantErr {
			if err == nil {
				t.Errorf("splitHostPort(%q, %d) = (%q, %d, nil), want error", tc.in, tc.defaultPort, h, p)
			}
			continue
		}
		if err != nil {
			t.Errorf("splitHostPort(%q, %d) unexpected error: %v", tc.in, tc.defaultPort, err)
			continue
		}
		if h != tc.wantHost || p != tc.wantPort {
			t.Errorf("splitHostPort(%q, %d) = (%q, %d), want (%q, %d)", tc.in, tc.defaultPort, h, p, tc.wantHost, tc.wantPort)
		}
	}
}

func TestResolveUDPAddrsOrdersIPv4First(t *testing.T) {
	origLookup := lookupIPAddr
	defer func() { lookupIPAddr = origLookup }()

	lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return []net.IPAddr{
			{IP: net.ParseIP("::1")},
			{IP: net.ParseIP("127.0.0.1")},
			{IP: net.ParseIP("::1")},
			{IP: net.ParseIP("127.0.0.2")},
		}, nil
	}

	addrs, err := resolveUDPAddrs("dualstack.example", 26000)
	if err != nil {
		t.Fatalf("resolveUDPAddrs failed: %v", err)
	}
	if len(addrs) != 3 {
		t.Fatalf("got %d addrs, want 3: %v", len(addrs), addrs)
	}
	want := []string{"127.0.0.1:26000", "127.0.0.2:26000", "[::1]:26000"}
	for i, w := range want {
		if got := addrs[i].String(); got != w {
			t.Errorf("addrs[%d] = %q, want %q", i, got, w)
		}
	}
}

func startMockHandshakeServer(t *testing.T, network, addr string, reply func(serverPort int) []byte) (*net.UDPConn, int) {
	t.Helper()
	udpAddr, err := net.ResolveUDPAddr(network, addr)
	if err != nil {
		t.Fatalf("ResolveUDPAddr(%q, %q): %v", network, addr, err)
	}
	conn, err := net.ListenUDP(network, udpAddr)
	if err != nil {
		t.Skipf("ListenUDP(%q, %q) unavailable: %v", network, addr, err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	go func() {
		buf := make([]byte, maxMessage)
		n, raddr, err := conn.ReadFromUDP(buf)
		if err != nil || n == 0 {
			return
		}
		if payload := reply(port); payload != nil {
			_, _ = conn.WriteToUDP(payload, raddr)
		}
	}()
	return conn, port
}

func makeAcceptReply(port int) []byte {
	out := bytes.NewBuffer([]byte{0x80, 0x00, 0x00, 0x09, CCREP_ACCEPT})
	binary.Write(out, binary.LittleEndian, uint32(port))
	return out.Bytes()
}

func TestHandShakeFallbackIPv4AndIPv6(t *testing.T) {
	origLookup := lookupIPAddr
	origTimeout := handshakeTimeout
	defer func() {
		lookupIPAddr = origLookup
		handshakeTimeout = origTimeout
	}()
	handshakeTimeout = 150 * time.Millisecond

	t.Run("ipv4_server_when_lookup_returns_ipv6_first", func(t *testing.T) {
		srv, port := startMockHandshakeServer(t, "udp4", "127.0.0.1:0", func(p int) []byte {
			return makeAcceptReply(p + 1)
		})
		defer srv.Close()

		lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
			return []net.IPAddr{
				{IP: net.ParseIP("::1")},
				{IP: net.ParseIP("127.0.0.1")},
			}, nil
		}

		conn, err := handShake("mockhost", port)
		if err != nil {
			t.Fatalf("handShake failed: %v", err)
		}
		defer conn.Close()
		raddr := conn.RemoteAddr().(*net.UDPAddr)
		if raddr.IP.To4() == nil || raddr.Port != port+1 {
			t.Fatalf("unexpected raddr: %v, want 127.0.0.1:%d", raddr, port+1)
		}
	})

	t.Run("fallback_to_ipv6_when_ipv4_fails", func(t *testing.T) {
		srv, port := startMockHandshakeServer(t, "udp6", "[::1]:0", func(p int) []byte {
			return makeAcceptReply(p + 2)
		})
		defer srv.Close()

		lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
			return []net.IPAddr{
				{IP: net.ParseIP("127.0.0.1")},
				{IP: net.ParseIP("::1")},
			}, nil
		}

		conn, err := handShake("mockhost", port)
		if err != nil {
			t.Fatalf("handShake failed: %v", err)
		}
		defer conn.Close()
		raddr := conn.RemoteAddr().(*net.UDPAddr)
		if raddr.IP.To4() != nil || !raddr.IP.Equal(net.ParseIP("::1")) || raddr.Port != port+2 {
			t.Fatalf("unexpected raddr: %v, want [::1]:%d", raddr, port+2)
		}
	})

	t.Run("short_reject_stops_immediately", func(t *testing.T) {
		// 4-byte header + 1-byte CCREP_REJECT + "no\x00" = 8 bytes (< 9).
		srv, port := startMockHandshakeServer(t, "udp4", "127.0.0.1:0", func(int) []byte {
			return []byte{0x80, 0x00, 0x00, 0x08, CCREP_REJECT, 'n', 'o', 0x00}
		})
		defer srv.Close()

		_, err := handShake("127.0.0.1", port)
		var rej *rejectError
		if !errors.As(err, &rej) || rej.reason != "no" {
			t.Fatalf("handShake err = %v, want rejectError(\"no\")", err)
		}
	})

	t.Run("invalid_accept_port_returns_error", func(t *testing.T) {
		srv, port := startMockHandshakeServer(t, "udp4", "127.0.0.1:0", func(int) []byte {
			return makeAcceptReply(0)
		})
		defer srv.Close()

		conn, err := handShake("127.0.0.1", port)
		if err == nil {
			conn.Close()
			t.Fatal("handShake accepted invalid port 0, want error")
		}
	})

	t.Run("timeout_returns_error", func(t *testing.T) {
		srv, port := startMockHandshakeServer(t, "udp4", "127.0.0.1:0", func(int) []byte {
			return nil // silent drop
		})
		defer srv.Close()

		_, err := handShake("127.0.0.1", port)
		if err == nil || !strings.Contains(err.Error(), "timeout") {
			t.Fatalf("handShake err = %v, want timeout error", err)
		}
	})
}

func TestRejectPackets(t *testing.T) {
	tests := []struct {
		name   string
		packet []byte
		want   string
	}{
		{name: "versionError", packet: versionError, want: "Incompatible version.\n"},
		{name: "serverFullError", packet: serverFullError, want: "Server is full.\n"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, port := startMockHandshakeServer(t, "udp4", "127.0.0.1:0", func(int) []byte {
				return tc.packet
			})
			defer srv.Close()

			_, err := handShake("127.0.0.1", port)
			var rej *rejectError
			if !errors.As(err, &rej) {
				t.Fatalf("handShake err = %v, want *rejectError", err)
			}
			if rej.reason != tc.want {
				t.Fatalf("rejectError.reason = %q, want %q", rej.reason, tc.want)
			}
		})
	}
}

func TestUDPReadReliableMaxMsgLen(t *testing.T) {
	t.Run("exact_limit_succeeds", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer c2.Close()
		out := make(chan msg, 1)
		unrel := make(chan msg, 1)
		acks := make(chan uint32, 1)
		go readUDP(c1, out, unrel, acks, nil, nil)

		const chunkSize = 16000
		payload := bytes.Repeat([]byte{0xab}, chunkSize)
		ackBuf := make([]byte, 8)
		var pkt bytes.Buffer
		for seq := range uint32(MAX_MSGLEN / chunkSize) {
			flags := uint32(NETFLAG_DATA)
			if seq == uint32(MAX_MSGLEN/chunkSize)-1 {
				flags |= NETFLAG_EOM
			}
			pkt.Reset()
			binary.Write(&pkt, binary.BigEndian, uint32(len(payload)+8)|flags)
			binary.Write(&pkt, binary.BigEndian, seq)
			pkt.Write(payload)
			if _, err := c2.Write(pkt.Bytes()); err != nil {
				t.Fatalf("c2.Write(seq=%d) failed: %v", seq, err)
			}
			if _, err := c2.Read(ackBuf); err != nil {
				t.Fatalf("c2.Read(ack seq=%d) failed: %v", seq, err)
			}
		}

		got, ok := <-out
		if !ok {
			t.Fatal("out closed unexpectedly")
		}
		if len(got.data) != MAX_MSGLEN+1 {
			t.Fatalf("got len %d, want %d", len(got.data), MAX_MSGLEN+1)
		}
	})

	t.Run("exceeding_limit_closes_connection", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer c2.Close()
		out := make(chan msg, 1)
		unrel := make(chan msg, 1)
		acks := make(chan uint32, 1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			readUDP(c1, out, unrel, acks, nil, nil)
		}()

		const chunkSize = 16000
		payload := bytes.Repeat([]byte{0xcd}, chunkSize)
		ackBuf := make([]byte, 8)
		var pkt bytes.Buffer
		// Fill up to MAX_MSGLEN without EOM.
		for seq := range uint32(MAX_MSGLEN / chunkSize) {
			pkt.Reset()
			binary.Write(&pkt, binary.BigEndian, uint32(len(payload)+8)|NETFLAG_DATA)
			binary.Write(&pkt, binary.BigEndian, seq)
			pkt.Write(payload)
			if _, err := c2.Write(pkt.Bytes()); err != nil {
				t.Fatalf("c2.Write(seq=%d) failed: %v", seq, err)
			}
			if _, err := c2.Read(ackBuf); err != nil {
				t.Fatalf("c2.Read(ack seq=%d) failed: %v", seq, err)
			}
		}

		// One more byte pushes total over MAX_MSGLEN and must terminate readUDP.
		pkt.Reset()
		binary.Write(&pkt, binary.BigEndian, uint32(9|NETFLAG_DATA))
		binary.Write(&pkt, binary.BigEndian, uint32(MAX_MSGLEN/chunkSize))
		pkt.WriteByte(0x01)
		if _, err := c2.Write(pkt.Bytes()); err != nil {
			t.Fatalf("c2.Write(overflow) failed: %v", err)
		}

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("readUDP did not exit after reliable message exceeded MAX_MSGLEN")
		}
		if _, ok := <-out; ok {
			t.Fatal("expected out channel to be closed without delivering oversized message")
		}
	})
}

func TestUDPPeerConnIgnoresUnrelatedSender(t *testing.T) {
	peer, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP(peer) failed: %v", err)
	}
	defer peer.Close()

	stranger, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP(stranger) failed: %v", err)
	}
	defer stranger.Close()

	sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP(sock) failed: %v", err)
	}
	raddr := peer.LocalAddr().(*net.UDPAddr)
	ap, ok := udpAddrToAddrPort(raddr)
	if !ok {
		t.Fatal("udpAddrToAddrPort failed")
	}
	pc := &udpPeerConn{conn: sock, raddr: raddr, raddrPort: ap}
	defer pc.Close()

	localAddr := pc.LocalAddr().(*net.UDPAddr)
	if _, err := stranger.WriteToUDP([]byte("spoofed"), localAddr); err != nil {
		t.Fatalf("stranger write failed: %v", err)
	}
	if _, err := peer.WriteToUDP([]byte("legit"), localAddr); err != nil {
		t.Fatalf("peer write failed: %v", err)
	}

	if err := pc.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	buf := make([]byte, 32)
	n, err := pc.Read(buf)
	if err != nil {
		t.Fatalf("pc.Read failed: %v", err)
	}
	if string(buf[:n]) != "legit" {
		t.Fatalf("pc.Read = %q, want %q", buf[:n], "legit")
	}
}

func TestUDPEndToEndListenConnectExchange(t *testing.T) {
	Shutdown()
	defer Shutdown()

	origPort := Port()
	SetPort(0)
	defer SetPort(origPort)

	Listen(4)
	if !Listening() {
		t.Fatal("Listening() = false after Listen(4)")
	}

	netMu.RLock()
	listenPort := listenConn.LocalAddr().(*net.UDPAddr).Port
	netMu.RUnlock()

	type acceptResult struct {
		conn *Connection
	}
	accepted := make(chan acceptResult, 1)
	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if c := CheckNewConnections(); c != nil {
				// Immediately send a reliable message on accept to verify the
				// client socket never closed its local port (no ICMP Port Unreachable).
				c.SendMessage([]byte("welcome"))
				accepted <- acceptResult{conn: c}
				return
			}
			time.Sleep(time.Millisecond)
		}
		accepted <- acceptResult{}
	}()

	clientConn, err := Connect(net.JoinHostPort("127.0.0.1", strconv.Itoa(listenPort)))
	if err != nil {
		t.Fatalf("Connect failed: %v", err)
	}
	defer clientConn.Close()

	res := <-accepted
	if res.conn == nil {
		t.Fatal("server did not accept UDP connection")
	}
	serverConn := res.conn
	defer serverConn.Close()

	readMsg := func(c *Connection, label string) []byte {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			data, err := c.GetMessage()
			if err != nil {
				t.Fatalf("%s GetMessage failed: %v", label, err)
			}
			if data != nil {
				return data
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("%s timed out waiting for message", label)
		return nil
	}

	if got := readMsg(clientConn, "client reliable"); string(got) != "\x01welcome" {
		t.Fatalf("client got %q, want %q", got, "\x01welcome")
	}

	if got := serverConn.SendUnreliableMessage([]byte("tick")); got != 1 {
		t.Fatalf("server SendUnreliableMessage = %d, want 1", got)
	}
	if got := readMsg(clientConn, "client unreliable"); string(got) != "\x02tick" {
		t.Fatalf("client got %q, want %q", got, "\x02tick")
	}

	if got := clientConn.SendMessage([]byte("ready")); got != 1 {
		t.Fatalf("client SendMessage = %d, want 1", got)
	}
	if got := readMsg(serverConn, "server reliable"); string(got) != "\x01ready" {
		t.Fatalf("server got %q, want %q", got, "\x01ready")
	}
}

func TestUDPReadIdleTimeout(t *testing.T) {
	origTimeout := MessageTimeout()
	SetMessageTimeout(150 * time.Millisecond)
	defer SetMessageTimeout(origTimeout)

	t.Run("valid_packet_extends_deadline", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer c2.Close()
		conn := newUDPConnection(c1)
		defer conn.Close()

		// Valid activity before the deadline must keep the connection alive.
		time.Sleep(75 * time.Millisecond)
		var pkt bytes.Buffer
		binary.Write(&pkt, binary.BigEndian, uint32(9|NETFLAG_UNRELIABLE))
		binary.Write(&pkt, binary.BigEndian, uint32(0))
		pkt.WriteByte(0x42)
		if _, err := c2.Write(pkt.Bytes()); err != nil {
			t.Fatalf("c2.Write failed: %v", err)
		}

		// Wait past the original 150ms mark (total ~170ms from start, ~95ms since last packet):
		// connection should still be open because the packet extended the deadline.
		time.Sleep(95 * time.Millisecond)
		select {
		case <-conn.peerClosed:
			t.Fatal("connection timed out despite recent valid packet")
		default:
		}

		// Now remain idle past the extended deadline; connection must close.
		select {
		case <-conn.peerClosed:
		case <-time.After(time.Second):
			t.Fatal("connection did not close after idle timeout")
		}

		if conn.CanSendMessage() {
			t.Fatal("CanSendMessage = true after idle timeout")
		}
		if got := conn.SendMessage([]byte{1}); got != -1 {
			t.Fatalf("SendMessage = %d, want -1", got)
		}

		// Buffered message before timeout is drained, then GetMessage returns error.
		data, err := conn.GetMessage()
		if err != nil {
			t.Fatalf("GetMessage(buffered) unexpected err: %v", err)
		}
		if !bytes.Equal(data, []byte{2, 0x42}) {
			t.Fatalf("GetMessage(buffered) = %x, want 0242", data)
		}
		if _, err := conn.GetMessage(); err == nil {
			t.Fatal("GetMessage after idle timeout returned nil error")
		}
	})

	t.Run("invalid_and_ctl_packets_do_not_extend_deadline", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer c2.Close()
		conn := newUDPConnection(c1)
		defer conn.Close()

		var ctlPkt bytes.Buffer
		binary.Write(&ctlPkt, binary.BigEndian, uint32(8|NETFLAG_CTL))
		binary.Write(&ctlPkt, binary.BigEndian, uint32(0))

		var badLenPkt bytes.Buffer
		binary.Write(&badLenPkt, binary.BigEndian, uint32(99|NETFLAG_UNRELIABLE))
		binary.Write(&badLenPkt, binary.BigEndian, uint32(0))

		packets := [][]byte{
			{0x01, 0x02, 0x03}, // too short (< 8 bytes)
			badLenPkt.Bytes(),  // length mismatch
			ctlPkt.Bytes(),     // control packet
		}

		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(30 * time.Millisecond)
			defer ticker.Stop()
			for i := 0; ; i++ {
				select {
				case <-conn.peerClosed:
					return
				case <-ticker.C:
					_ = c2.SetWriteDeadline(time.Now().Add(50 * time.Millisecond))
					if _, err := c2.Write(packets[i%len(packets)]); err != nil {
						return
					}
				}
			}
		}()

		select {
		case <-conn.peerClosed:
		case <-time.After(500 * time.Millisecond):
			t.Fatal("connection stayed alive despite receiving only invalid/CTL packets")
		}
		<-done
	})
}

func TestUDPWriteReliableResendAndTimeout(t *testing.T) {
	netMu.Lock()
	origInterval := resendInterval
	origMaxResends := maxReliableResends
	resendInterval = 50 * time.Millisecond
	maxReliableResends = 2
	netMu.Unlock()
	defer func() {
		netMu.Lock()
		resendInterval = origInterval
		maxReliableResends = origMaxResends
		netMu.Unlock()
	}()

	t.Run("resends_until_acked", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer c2.Close()
		conn := newUDPConnection(c1)
		defer conn.Close()

		if got := conn.SendMessage([]byte{0xde, 0xad}); got != 1 {
			t.Fatalf("SendMessage = %d, want 1", got)
		}

		want := []byte{0, 0x09, 0, 10, 0, 0, 0, 0, 0xde, 0xad}
		buf := make([]byte, 64)
		// Initial send + 2 resends = 3 identical packets.
		for attempt := range 3 {
			if err := c2.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatalf("SetReadDeadline failed: %v", err)
			}
			n, err := c2.Read(buf)
			if err != nil {
				t.Fatalf("attempt %d read failed: %v", attempt, err)
			}
			if !bytes.Equal(buf[:n], want) {
				t.Fatalf("attempt %d got %x, want %x", attempt, buf[:n], want)
			}
		}

		// ACK after the final allowed resend; connection stays alive and becomes ready.
		var ack bytes.Buffer
		binary.Write(&ack, binary.BigEndian, uint32(8|NETFLAG_ACK))
		binary.Write(&ack, binary.BigEndian, uint32(0))
		if _, err := c2.Write(ack.Bytes()); err != nil {
			t.Fatalf("c2.Write(ack) failed: %v", err)
		}

		deadline := time.Now().Add(time.Second)
		for !conn.CanSendMessage() {
			if time.Now().After(deadline) {
				t.Fatal("CanSendMessage stayed false after ACK on resend")
			}
			time.Sleep(time.Millisecond)
		}
	})

	t.Run("times_out_after_max_resends", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer c2.Close()
		conn := newUDPConnection(c1)
		defer conn.Close()

		if got := conn.SendMessage([]byte{0xbe, 0xef}); got != 1 {
			t.Fatalf("SendMessage = %d, want 1", got)
		}

		buf := make([]byte, 64)
		// Drain initial send + maxReliableResends (2) resends without ACKing.
		for attempt := range 3 {
			if err := c2.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatalf("SetReadDeadline failed: %v", err)
			}
			if _, err := c2.Read(buf); err != nil {
				t.Fatalf("attempt %d read failed: %v", attempt, err)
			}
		}

		// Next resend timer expiry exceeds maxReliableResends and closes transport.
		select {
		case <-conn.peerClosed:
		case <-time.After(time.Second):
			t.Fatal("connection did not close after exceeding maxReliableResends")
		}

		if conn.CanSendMessage() {
			t.Fatal("CanSendMessage = true after reliable timeout")
		}
		if got := conn.SendMessage([]byte{1}); got != -1 {
			t.Fatalf("SendMessage = %d, want -1", got)
		}
		if _, err := conn.GetMessage(); err == nil {
			t.Fatal("GetMessage after reliable timeout returned nil error")
		}
	})
}

func TestUDPReadReliableFuturePacketNotAcked(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	out := make(chan msg, 2)
	unrel := make(chan msg, 1)
	acks := make(chan uint32, 1)
	go readUDP(c1, out, unrel, acks, nil, nil)

	writeReliable := func(seq uint32, payload byte) {
		t.Helper()
		var buf bytes.Buffer
		binary.Write(&buf, binary.BigEndian, uint32(9|NETFLAG_DATA|NETFLAG_EOM))
		binary.Write(&buf, binary.BigEndian, seq)
		buf.WriteByte(payload)
		if err := c2.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("SetWriteDeadline failed: %v", err)
		}
		if _, err := c2.Write(buf.Bytes()); err != nil {
			t.Fatalf("c2.Write(seq=%d) failed: %v", seq, err)
		}
	}

	// Send future seq=1 while receiver expects seq=0: must be dropped without ACKing.
	// Because net.Pipe is synchronous, writing seq=0 next would time out if readUDP tried to ACK seq=1.
	writeReliable(1, 0xbb)
	writeReliable(0, 0xaa)

	if err := c2.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	ackBuf := make([]byte, 8)
	if n, err := c2.Read(ackBuf); err != nil || n != 8 {
		t.Fatalf("c2.Read(ack 0) failed: n=%d err=%v", n, err)
	}
	wantAck0 := []byte{0, 2, 0, 8, 0, 0, 0, 0}
	if !bytes.Equal(ackBuf, wantAck0) {
		t.Fatalf("ack = %x, want %x", ackBuf, wantAck0)
	}

	got := <-out
	if !bytes.Equal(got.data, []byte{1, 0xaa}) {
		t.Fatalf("delivered = %x, want 01aa", got.data)
	}

	// Duplicate seq=0 (< receiveSequence) must still be ACKed without re-delivering.
	writeReliable(0, 0xaa)
	if n, err := c2.Read(ackBuf); err != nil || n != 8 {
		t.Fatalf("c2.Read(dup ack 0) failed: n=%d err=%v", n, err)
	}
	if !bytes.Equal(ackBuf, wantAck0) {
		t.Fatalf("dup ack = %x, want %x", ackBuf, wantAck0)
	}
	select {
	case extra := <-out:
		t.Fatalf("unexpected duplicate delivery: %x", extra.data)
	default:
	}
}

func TestMaxClientsEnforcedAcrossLocalAndUDP(t *testing.T) {
	Shutdown()
	defer Shutdown()

	origMax := MaxClients()
	SetMaxClients(2)
	defer SetMaxClients(origMax)

	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP failed: %v", err)
	}
	defer listener.Close()

	acceptUDP := func() (*Connection, *net.UDPConn) {
		t.Helper()
		sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
		if err != nil {
			t.Fatalf("client ListenUDP failed: %v", err)
		}
		addr := sock.LocalAddr().(*net.UDPAddr)
		listenChan <- listenRequest{
			addr: &net.UDPAddr{IP: append(net.IP(nil), addr.IP...), Port: addr.Port, Zone: addr.Zone},
			conn: listener,
		}
		return CheckNewConnections(), sock
	}

	udp1, sock1 := acceptUDP()
	defer sock1.Close()
	if udp1 == nil {
		t.Fatal("first UDP connection returned nil")
	}
	defer udp1.Close()

	udp2, sock2 := acceptUDP()
	defer sock2.Close()
	if udp2 == nil {
		t.Fatal("second UDP connection returned nil")
	}
	defer udp2.Close()

	// All 2 slots are occupied by UDP clients; localConnect must be rejected.
	if lc, err := Connect(LocalAddress); err == nil {
		lc.Close()
		t.Fatal("Connect(LOCAL) succeeded when server is full, want error")
	}

	// Free one slot; localConnect must now succeed.
	udp1.Close()
	localClient, err := Connect(LocalAddress)
	if err != nil {
		t.Fatalf("Connect(LOCAL) failed after freeing a slot: %v", err)
	}
	defer localClient.Close()
	localServer := CheckNewConnections()
	if localServer == nil {
		t.Fatal("CheckNewConnections returned nil for local client")
	}
	defer localServer.Close()

	// Both slots are now full (1 UDP + 1 local); a new UDP request must be rejected with serverFullError.
	udp3, sock3 := acceptUDP()
	defer sock3.Close()
	if udp3 != nil {
		udp3.Close()
		t.Fatal("third UDP connection succeeded when server is full, want nil")
	}
	if err := sock3.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	buf := make([]byte, 64)
	n, _, err := sock3.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("expected serverFullError reject packet, got read err: %v", err)
	}
	if !bytes.Equal(buf[:n], serverFullError) {
		t.Fatalf("reject packet = %x, want %x", buf[:n], serverFullError)
	}
}

func TestUDPReadUnreliableWrapAndJump(t *testing.T) {
	t.Run("sequence_window_and_wraparound", func(t *testing.T) {
		tests := []struct {
			name     string
			seq      uint32
			expected uint32
			want     bool
		}{
			{name: "exact_match", seq: 10, expected: 10, want: true},
			{name: "small_skip", seq: 15, expected: 10, want: true},
			{name: "max_jump_allowed", seq: 10 + maxUnreliableSeqJump, expected: 10, want: true},
			{name: "jump_too_large", seq: 10 + maxUnreliableSeqJump + 1, expected: 10, want: false},
			{name: "spoofed_half_space", seq: 0x7fffffff, expected: 1, want: false},
			{name: "stale_packet", seq: 9, expected: 10, want: false},
			{name: "wrap_exact_zero", seq: 0, expected: 0, want: true},
			{name: "wrap_across_max", seq: 1, expected: 0xfffffffe, want: true},
			{name: "stale_across_wrap", seq: 0xffffffff, expected: 2, want: false},
			{name: "stale_before_max", seq: 0xfffffffd, expected: 0xfffffffe, want: false},
		}
		for _, tc := range tests {
			if got := isValidUnreliableSeq(tc.seq, tc.expected); got != tc.want {
				t.Errorf("%s: isValidUnreliableSeq(%#x, %#x) = %v, want %v", tc.name, tc.seq, tc.expected, got, tc.want)
			}
		}
	})

	t.Run("readUDP_drops_huge_jump_without_stalling", func(t *testing.T) {
		c1, c2 := net.Pipe()
		defer c2.Close()
		rel := make(chan msg, 1)
		out := make(chan msg, 4)
		acks := make(chan uint32, 1)
		go readUDP(c1, rel, out, acks, nil, nil)

		sendUnrel := func(seq uint32, payload byte) {
			t.Helper()
			var buf bytes.Buffer
			binary.Write(&buf, binary.BigEndian, uint32(9|NETFLAG_UNRELIABLE))
			binary.Write(&buf, binary.BigEndian, seq)
			buf.WriteByte(payload)
			if _, err := c2.Write(buf.Bytes()); err != nil {
				t.Fatalf("c2.Write(seq=%d) failed: %v", seq, err)
			}
		}

		sendUnrel(0, 0x10)
		if got := <-out; !bytes.Equal(got.data, []byte{2, 0x10}) {
			t.Fatalf("seq 0 got %x, want 0210", got.data)
		}

		// Huge forward jumps must be ignored without stalling seq=1.
		sendUnrel(0x7fffffff, 0xee)
		sendUnrel(0xffffffff, 0xff)
		sendUnrel(1, 0x11)
		if got := <-out; !bytes.Equal(got.data, []byte{2, 0x11}) {
			t.Fatalf("seq 1 got %x, want 0211", got.data)
		}
	})
}

func TestCheckNewConnectionsDoesNotStarveOnDuplicateRequests(t *testing.T) {
	Shutdown()
	defer Shutdown()

	origMax := MaxClients()
	SetMaxClients(4)
	defer SetMaxClients(origMax)

	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP(listener) failed: %v", err)
	}
	defer listener.Close()

	sock1, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP(sock1) failed: %v", err)
	}
	defer sock1.Close()

	sock2, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP(sock2) failed: %v", err)
	}
	defer sock2.Close()

	enqueue := func(s *net.UDPConn) {
		a := s.LocalAddr().(*net.UDPAddr)
		listenChan <- listenRequest{
			addr: &net.UDPAddr{IP: append(net.IP(nil), a.IP...), Port: a.Port, Zone: a.Zone},
			conn: listener,
		}
	}

	// Accept initial UDP client 1.
	enqueue(sock1)
	conn1 := CheckNewConnections()
	if conn1 == nil {
		t.Fatal("initial UDP CheckNewConnections returned nil")
	}
	defer conn1.Close()

	// Drain initial accept packet on sock1.
	buf := make([]byte, 32)
	if err := sock1.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("sock1.SetReadDeadline failed: %v", err)
	}
	if _, _, err := sock1.ReadFromUDP(buf); err != nil {
		t.Fatalf("sock1 initial accept read failed: %v", err)
	}

	t.Run("duplicate_before_valid_udp", func(t *testing.T) {
		enqueue(sock1) // duplicate
		enqueue(sock2) // new valid client

		conn2 := CheckNewConnections()
		if conn2 == nil {
			t.Fatal("CheckNewConnections returned nil despite valid UDP request behind duplicate")
		}
		defer conn2.Close()

		if raddr := conn2.con.RemoteAddr().(*net.UDPAddr); !sameUDPAddr(raddr, sock2.LocalAddr().(*net.UDPAddr)) {
			t.Fatalf("accepted remote addr = %v, want %v", raddr, sock2.LocalAddr())
		}

		// Duplicate should still have received resent CCREP_ACCEPT.
		if err := sock1.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("sock1.SetReadDeadline failed: %v", err)
		}
		if _, _, err := sock1.ReadFromUDP(buf); err != nil {
			t.Fatalf("sock1 duplicate accept read failed: %v", err)
		}
	})

	t.Run("duplicates_do_not_starve_loopback", func(t *testing.T) {
		localClient, err := Connect(LocalAddress)
		if err != nil {
			t.Fatalf("Connect(LOCAL) failed: %v", err)
		}
		defer localClient.Close()

		// Fill listenChan completely with duplicate requests.
		for range cap(listenChan) {
			enqueue(sock1)
		}

		localServer := CheckNewConnections()
		if localServer == nil {
			t.Fatal("CheckNewConnections returned nil; loopback connection was starved by duplicate UDP requests")
		}
		defer localServer.Close()

		if localServer.Address() != LocalAddress {
			t.Fatalf("accepted address = %q, want %q", localServer.Address(), LocalAddress)
		}
	})

	t.Run("stale_duplicate_returns_nil_before_next_request", func(t *testing.T) {
		conn1.connectTime = time.Now().Add(-3 * time.Second)
		conn1.lastRecv.Store(time.Now().Add(-staleReconnectIdleTimeout - time.Second).UnixNano())
		enqueue(sock1) // stale duplicate -> closes conn1 and yields to server
		enqueue(sock2) // queued behind stale duplicate

		if got := CheckNewConnections(); got != nil {
			got.Close()
			t.Fatalf("CheckNewConnections returned %v after closing stale connection, want nil", got)
		}

		conn2 := CheckNewConnections()
		if conn2 == nil {
			t.Fatal("subsequent CheckNewConnections returned nil, want queued sock2 connection")
		}
		defer conn2.Close()

		if raddr := conn2.con.RemoteAddr().(*net.UDPAddr); !sameUDPAddr(raddr, sock2.LocalAddr().(*net.UDPAddr)) {
			t.Fatalf("accepted remote addr = %v, want %v", raddr, sock2.LocalAddr())
		}
	})
}

func TestListenClearsStateOnFatalReadError(t *testing.T) {
	StopListen()
	defer StopListen()

	origPort := Port()
	SetPort(0)
	defer SetPort(origPort)

	Listen(4)
	if !Listening() {
		t.Fatal("Listening() = false after Listen(4)")
	}

	netMu.RLock()
	con := listenConn
	done := listenDone
	netMu.RUnlock()

	// Queue a pending request before the socket fails to verify it is drained.
	listenChan <- listenRequest{
		addr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345},
		conn: con,
	}

	// Simulate an unexpected socket failure without calling StopListen.
	con.Close()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("listenToNewClients did not exit after socket close")
	}

	if Listening() {
		t.Fatal("Listening() = true after listener goroutine exited on error")
	}

	select {
	case req := <-listenChan:
		t.Fatalf("expected listenChan to be drained after fatal read error, got request from %v", req.addr)
	default:
	}

	// StopListen and a subsequent Listen must still work cleanly.
	StopListen()
	Listen(4)
	if !Listening() {
		t.Fatal("Listening() = false after restarting Listen(4)")
	}
}

func TestUDPWriteReliableRejectsOversized(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	conn := newUDPConnection(c1)
	defer conn.Close()

	oversized := make([]byte, MAX_MSGLEN+1)
	if got := conn.SendMessage(oversized); got != 0 {
		t.Fatalf("SendMessage(oversized) = %d, want 0", got)
	}
	if !conn.CanSendMessage() {
		t.Fatal("CanSendMessage() = false after rejecting oversized reliable message")
	}

	// A normal reliable message afterwards must still be sent cleanly with seq 0.
	if got := conn.SendMessage([]byte{0x12, 0x34}); got != 1 {
		t.Fatalf("SendMessage(small) = %d, want 1", got)
	}
	buf := make([]byte, 64)
	n, err := c2.Read(buf)
	if err != nil {
		t.Fatalf("c2.Read failed: %v", err)
	}
	want := []byte{0, 0x09, 0, 10, 0, 0, 0, 0, 0x12, 0x34}
	if !bytes.Equal(buf[:n], want) {
		t.Fatalf("got %x, want %x", buf[:n], want)
	}
}

func TestListenToNewClientsShortControlPackets(t *testing.T) {
	con, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP failed: %v", err)
	}
	defer con.Close()

	reqCh := make(chan listenRequest, 4)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		listenToNewClients(con, reqCh, stop)
	}()
	defer func() {
		close(stop)
		con.Close()
		<-done
	}()

	sender, err := net.DialUDP("udp4", nil, con.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("DialUDP failed: %v", err)
	}
	defer sender.Close()

	// Too short (< 5 bytes): ignored.
	if _, err := sender.Write([]byte{0x80, 0x00, 0x00, 0x04}); err != nil {
		t.Fatalf("write <5 packet failed: %v", err)
	}
	// 5-byte CCREQ_CONNECT with truncated payload: ignored without panicking.
	if _, err := sender.Write([]byte{0x80, 0x00, 0x00, 0x05, CCREQ_CONNECT}); err != nil {
		t.Fatalf("write 5-byte connect packet failed: %v", err)
	}
	// 6-byte CCREQ_PLAYER_INFO (playerNum=0) and CCREQ_RULE_INFO (""): valid length (>= 5), handled cleanly.
	if _, err := sender.Write([]byte{0x80, 0x00, 0x00, 0x06, CCREQ_PLAYER_INFO, 0x00}); err != nil {
		t.Fatalf("write CCREQ_PLAYER_INFO failed: %v", err)
	}
	if _, err := sender.Write([]byte{0x80, 0x00, 0x00, 0x06, CCREQ_RULE_INFO, 0x00}); err != nil {
		t.Fatalf("write CCREQ_RULE_INFO failed: %v", err)
	}
	// Valid CCREQ_CONNECT afterwards must still be queued.
	if _, err := sender.Write([]byte(connectRequest)); err != nil {
		t.Fatalf("write connectRequest failed: %v", err)
	}

	select {
	case req := <-reqCh:
		if !sameUDPAddr(req.addr, sender.LocalAddr().(*net.UDPAddr)) {
			t.Fatalf("got addr %v, want %v", req.addr, sender.LocalAddr())
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for valid CCREQ_CONNECT after short control packets")
	}
}

func TestResolveUDPAddrsUsesTimeoutContext(t *testing.T) {
	origLookup := lookupIPAddr
	origTimeout := resolveTimeout
	defer func() {
		lookupIPAddr = origLookup
		resolveTimeout = origTimeout
	}()
	resolveTimeout = 200 * time.Millisecond

	var hasDeadline bool
	lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		_, hasDeadline = ctx.Deadline()
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}

	addrs, err := resolveUDPAddrs("example.invalid", 26000)
	if err != nil {
		t.Fatalf("resolveUDPAddrs failed: %v", err)
	}
	if !hasDeadline {
		t.Fatal("lookupIPAddr did not receive a context with a deadline")
	}
	if len(addrs) != 1 || addrs[0].String() != "127.0.0.1:26000" {
		t.Fatalf("got addrs %v, want [127.0.0.1:26000]", addrs)
	}
}

func TestHandShakeRetriesOnDroppedConnect(t *testing.T) {
	origTimeout := handshakeTimeout
	origRetry := handshakeRetryInterval
	defer func() {
		handshakeTimeout = origTimeout
		handshakeRetryInterval = origRetry
	}()
	handshakeTimeout = 500 * time.Millisecond
	handshakeRetryInterval = 50 * time.Millisecond

	srv, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP failed: %v", err)
	}
	defer srv.Close()
	port := srv.LocalAddr().(*net.UDPAddr).Port

	received := make(chan int, 1)
	go func() {
		buf := make([]byte, maxMessage)
		count := 0
		for count < 2 {
			if err := srv.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				break
			}
			n, raddr, err := srv.ReadFromUDP(buf)
			if err != nil || n == 0 {
				break
			}
			count++
			if count == 2 {
				_, _ = srv.WriteToUDP(makeAcceptReply(port+1), raddr)
			}
		}
		received <- count
	}()

	conn, err := handShake("127.0.0.1", port)
	if err != nil {
		t.Fatalf("handShake failed after retry: %v", err)
	}
	defer conn.Close()

	if count := <-received; count != 2 {
		t.Fatalf("server received %d connect packets, want 2", count)
	}
	if raddr := conn.RemoteAddr().(*net.UDPAddr); raddr.Port != port+1 {
		t.Fatalf("raddr.Port = %d, want %d", raddr.Port, port+1)
	}
}

func TestConnectionAddressNonUDPConn(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()
	conn := newUDPConnection(c1)
	defer conn.Close()

	if got := conn.Address(); got != "pipe" {
		t.Fatalf("conn.Address() = %q, want %q", got, "pipe")
	}
}

func TestUDPReadReliableAckWaitsForQueueSpace(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()

	rel := make(chan msg, 1)
	unrel := make(chan msg, 1)
	acks := make(chan uint32, 1)
	closed := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		readUDP(c1, rel, unrel, acks, closed, nil)
	}()
	defer func() {
		close(closed)
		c1.Close()
		<-done
	}()

	sendReliable := func(seq uint32, payload byte) {
		t.Helper()
		var buf bytes.Buffer
		binary.Write(&buf, binary.BigEndian, uint32(9|NETFLAG_DATA|NETFLAG_EOM))
		binary.Write(&buf, binary.BigEndian, seq)
		buf.WriteByte(payload)
		if err := c2.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatalf("SetWriteDeadline failed: %v", err)
		}
		if _, err := c2.Write(buf.Bytes()); err != nil {
			t.Fatalf("c2.Write(%d) failed: %v", seq, err)
		}
	}

	ackBuf := make([]byte, 8)
	// Packet 0 fills rel and is immediately ACKed.
	sendReliable(0, 0xaa)
	if err := c2.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	if _, err := c2.Read(ackBuf); err != nil {
		t.Fatalf("c2.Read(ack 0) failed: %v", err)
	}
	wantAck0 := []byte{0, 2, 0, 8, 0, 0, 0, 0}
	if !bytes.Equal(ackBuf, wantAck0) {
		t.Fatalf("ack 0 = %x, want %x", ackBuf, wantAck0)
	}

	// Packet 1 cannot be queued while rel is full, so its ACK must be withheld.
	sendReliable(1, 0xbb)
	if err := c2.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	if n, err := c2.Read(ackBuf); err == nil {
		t.Fatalf("received premature ACK for seq 1 while rel was full: %x", ackBuf[:n])
	}

	// Draining packet 0 frees space; packet 1 is queued and then ACKed.
	if got := <-rel; !bytes.Equal(got.data, []byte{1, 0xaa}) {
		t.Fatalf("first message = %x, want 01aa", got.data)
	}
	if err := c2.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	if _, err := c2.Read(ackBuf); err != nil {
		t.Fatalf("c2.Read(ack 1) failed: %v", err)
	}
	wantAck1 := []byte{0, 2, 0, 8, 0, 0, 0, 1}
	if !bytes.Equal(ackBuf, wantAck1) {
		t.Fatalf("ack 1 = %x, want %x", ackBuf, wantAck1)
	}
	if got := <-rel; !bytes.Equal(got.data, []byte{1, 0xbb}) {
		t.Fatalf("second message = %x, want 01bb", got.data)
	}
}

type writeFailConn struct {
	net.Conn
	writeErr error
}

func (c *writeFailConn) Write([]byte) (int, error) {
	return 0, c.writeErr
}

func TestUDPReadExitsOnAckWriteError(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c2.Close()

	rel := make(chan msg, 1)
	unrel := make(chan msg, 1)
	acks := make(chan uint32, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		readUDP(&writeFailConn{Conn: c1, writeErr: errors.New("write boom")}, rel, unrel, acks, nil, nil)
	}()

	var buf bytes.Buffer
	binary.Write(&buf, binary.BigEndian, uint32(9|NETFLAG_DATA|NETFLAG_EOM))
	binary.Write(&buf, binary.BigEndian, uint32(0))
	buf.WriteByte(0x42)
	if _, err := c2.Write(buf.Bytes()); err != nil {
		t.Fatalf("c2.Write failed: %v", err)
	}

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("readUDP did not exit after ACK write error")
	}
}

func TestUDPCloseFlushesQueuedUnreliable(t *testing.T) {
	recvConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP failed: %v", err)
	}
	defer recvConn.Close()

	sendConn, err := net.DialUDP("udp4", nil, recvConn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("DialUDP failed: %v", err)
	}

	conn := newUDPConnection(sendConn)
	payload := []byte{0x02} // clc_disconnect
	for i := range 3 {
		if got := conn.SendUnreliableMessage(payload); got != 1 {
			t.Fatalf("SendUnreliableMessage(%d) = %d, want 1", i, got)
		}
	}
	conn.Close()

	if err := recvConn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	buf := make([]byte, 64)
	for seq := range uint32(3) {
		n, err := recvConn.Read(buf)
		if err != nil {
			t.Fatalf("Read packet %d failed: %v", seq, err)
		}
		want := []byte{0x00, 0x10, 0x00, 0x09, 0x00, 0x00, 0x00, byte(seq), 0x02}
		if !bytes.Equal(buf[:n], want) {
			t.Fatalf("packet %d = %x, want %x", seq, buf[:n], want)
		}
	}
}

func TestUDPCloseFlushesQueuedReliable(t *testing.T) {
	recvConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP failed: %v", err)
	}
	defer recvConn.Close()

	sendConn, err := net.DialUDP("udp4", nil, recvConn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatalf("DialUDP failed: %v", err)
	}

	conn := newUDPConnection(sendConn)
	payload := []byte{0x02} // svc_disconnect
	if got := conn.SendMessage(payload); got != 1 {
		t.Fatalf("SendMessage = %d, want 1", got)
	}
	conn.Close()

	if err := recvConn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline failed: %v", err)
	}
	buf := make([]byte, 64)
	n, err := recvConn.Read(buf)
	if err != nil {
		t.Fatalf("Read reliable packet failed: %v", err)
	}
	// NETFLAG_DATA | NETFLAG_EOM = 0x00090000, len = 9, seq = 0, payload = 0x02
	want := []byte{0x00, 0x09, 0x00, 0x09, 0x00, 0x00, 0x00, 0x00, 0x02}
	if !bytes.Equal(buf[:n], want) {
		t.Fatalf("packet = %x, want %x", buf[:n], want)
	}
}

func TestUDPCloseBoundedOnBlockedWrite(t *testing.T) {
	netMu.Lock()
	origTimeout := closeFlushTimeout
	closeFlushTimeout = 20 * time.Millisecond
	netMu.Unlock()
	t.Cleanup(func() {
		netMu.Lock()
		closeFlushTimeout = origTimeout
		netMu.Unlock()
	})

	c1, c2 := net.Pipe()
	defer c2.Close()

	conn := newUDPConnection(c1)
	if got := conn.SendUnreliableMessage([]byte{0x02}); got != 1 {
		t.Fatalf("SendUnreliableMessage = %d, want 1", got)
	}

	start := time.Now()
	conn.Close()
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("Close() took %v, expected bounded flush timeout", elapsed)
	}
}

func TestUDPCloseFlushesWithIncomingTraffic(t *testing.T) {
	for iter := range 20 {
		recvConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
		if err != nil {
			t.Fatalf("iter %d: ListenUDP failed: %v", iter, err)
		}

		sendConn, err := net.DialUDP("udp4", nil, recvConn.LocalAddr().(*net.UDPAddr))
		if err != nil {
			recvConn.Close()
			t.Fatalf("iter %d: DialUDP failed: %v", iter, err)
		}

		conn := newUDPConnection(sendConn)
		clientAddr := sendConn.LocalAddr().(*net.UDPAddr)

		// Continuously send incoming unreliable packets so readUDPWithActivity is
		// active and likely to observe <-closed concurrently with Close().
		stopFlood := make(chan struct{})
		floodDone := make(chan struct{})
		go func() {
			defer close(floodDone)
			var pkt [9]byte
			binary.BigEndian.PutUint32(pkt[0:4], uint32(9|NETFLAG_UNRELIABLE))
			pkt[8] = 0x01
			for seq := uint32(0); ; seq++ {
				select {
				case <-stopFlood:
					return
				default:
				}
				binary.BigEndian.PutUint32(pkt[4:8], seq)
				if _, err := recvConn.WriteToUDP(pkt[:], clientAddr); err != nil {
					return
				}
			}
		}()

		payload := []byte{0x02} // clc_disconnect
		for i := range 3 {
			if got := conn.SendUnreliableMessage(payload); got != 1 {
				close(stopFlood)
				<-floodDone
				conn.Close()
				recvConn.Close()
				t.Fatalf("iter %d: SendUnreliableMessage(%d) = %d, want 1", iter, i, got)
			}
		}
		conn.Close()
		close(stopFlood)
		<-floodDone

		if err := recvConn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			recvConn.Close()
			t.Fatalf("iter %d: SetReadDeadline failed: %v", iter, err)
		}
		buf := make([]byte, 64)
		for seq := range uint32(3) {
			n, err := recvConn.Read(buf)
			if err != nil {
				recvConn.Close()
				t.Fatalf("iter %d: Read packet %d failed: %v", iter, seq, err)
			}
			want := []byte{0x00, 0x10, 0x00, 0x09, 0x00, 0x00, 0x00, byte(seq), 0x02}
			if !bytes.Equal(buf[:n], want) {
				recvConn.Close()
				t.Fatalf("iter %d: packet %d = %x, want %x", iter, seq, buf[:n], want)
			}
		}
		recvConn.Close()
	}
}

func TestUDPCloseZeroTimeoutDoesNotDeadlockOnBlockedWrite(t *testing.T) {
	netMu.Lock()
	origTimeout := closeFlushTimeout
	closeFlushTimeout = 0
	netMu.Unlock()
	t.Cleanup(func() {
		netMu.Lock()
		closeFlushTimeout = origTimeout
		netMu.Unlock()
	})

	c1, c2 := net.Pipe()
	defer c2.Close()

	conn := newUDPConnection(c1)
	if got := conn.SendUnreliableMessage([]byte{0x02}); got != 1 {
		t.Fatalf("SendUnreliableMessage = %d, want 1", got)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn.Close()
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Close() deadlocked when closeFlushTimeout <= 0")
	}
}
