// SPDX-License-Identifier: GPL-2.0-or-later

package net

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"goquake/protocol"
)

// qboolean = C.int
// true = 1, false = 0
const (
	maxMessage = protocol.MaxDatagram + 8
	// make the channel buffer larger than 1 as we need to
	// consider unreliable messages as well and they should not block
	// the channel.
	chanBufLength = 4
)

type Connection struct {
	connectTime   time.Time
	lastRecv      atomic.Int64
	con           net.Conn
	reliableIn    <-chan msg
	unreliableIn  <-chan msg
	reliableOut   chan<- msg
	unreliableOut chan<- msg
	reliableReady chan struct{}
	closed        chan struct{}
	peerClosed    <-chan struct{}
	writeDone     <-chan struct{}
	addr          string
	uuid          uuid.UUID
	closeOnce     sync.Once
}

type msg struct {
	data []byte
}

var (
	netMu              sync.RWMutex
	loopAcceptChan     = make(chan *Connection, 4)
	port               = 26000
	address            string
	messageTimeout     = 300 * time.Second
	resendInterval     = time.Second
	maxReliableResends = 30
	closeFlushTimeout  = 50 * time.Millisecond
)

// MessageTimeout returns the idle read timeout applied to new UDP connections.
// A non-positive duration disables the idle timeout.
func MessageTimeout() time.Duration {
	netMu.RLock()
	defer netMu.RUnlock()
	return messageTimeout
}

// SetMessageTimeout sets the idle read timeout applied to new UDP connections.
// A duration <= 0 disables the idle timeout. Existing connections are unaffected.
func SetMessageTimeout(d time.Duration) {
	netMu.Lock()
	defer netMu.Unlock()
	messageTimeout = d
}

func reliableRetryConfig() (time.Duration, int) {
	netMu.RLock()
	defer netMu.RUnlock()
	return resendInterval, maxReliableResends
}

func getCloseFlushTimeout() time.Duration {
	netMu.RLock()
	defer netMu.RUnlock()
	return closeFlushTimeout
}

func Port() int {
	netMu.RLock()
	defer netMu.RUnlock()
	return port
}

func SetPort(p int) {
	netMu.Lock()
	defer netMu.Unlock()
	port = p
}

func localIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:9")
	if err != nil {
		conn, err = net.Dial("udp", "[2001:4860:4860::8844]:9")
	}
	if err != nil {
		return ""
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}

func Address() string {
	netMu.RLock()
	addr := address
	netMu.RUnlock()
	if len(addr) > 0 {
		return addr
	}
	addr = localIP()
	if len(addr) == 0 {
		return ""
	}
	netMu.Lock()
	address = addr
	netMu.Unlock()
	return addr
}

func ServerName() string {
	n, err := os.Hostname()
	if err != nil {
		log.Printf("Could not get hostname: %v", err)
		return ""
	}
	return n
}

func (c *Connection) ConnectTime() time.Time {
	return c.connectTime
}

func (c *Connection) Address() string {
	if c.con != nil {
		if raddr := c.con.RemoteAddr(); raddr != nil {
			if uaddr, ok := raddr.(*net.UDPAddr); ok {
				return uaddr.IP.String()
			}
			return raddr.String()
		}
	}
	// For the loopback variant
	return c.addr
}

func Connect(host string) (*Connection, error) {
	// loopback only
	if strings.ToUpper(host) != LocalAddress {
		return udpConnect(host, Port())
	}
	return localConnect()
}

var (
	resolveTimeout            = 2 * time.Second
	handshakeTimeout          = 2 * time.Second
	handshakeRetryInterval    = 500 * time.Millisecond
	staleReconnectIdleTimeout = 10 * time.Second
	lookupIPAddr              = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return net.DefaultResolver.LookupIPAddr(ctx, host)
	}
)

type rejectError struct {
	reason string
}

func (e *rejectError) Error() string {
	return fmt.Sprintf("Connection request rejected: %s", e.reason)
}

func udpNetwork(ip net.IP) string {
	if ip.To4() != nil {
		return "udp4"
	}
	return "udp6"
}

func splitHostPort(host string, defaultPort int) (string, int, error) {
	if h, p, err := net.SplitHostPort(host); err == nil {
		port, err := strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 {
			return "", 0, fmt.Errorf("invalid port %q in address %q", p, host)
		}
		return h, port, nil
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		return host[1 : len(host)-1], defaultPort, nil
	}
	return host, defaultPort, nil
}

func resolveUDPAddrs(host string, port int) ([]*net.UDPAddr, error) {
	if addr, err := netip.ParseAddr(host); err == nil {
		return []*net.UDPAddr{{
			IP:   net.IP(addr.AsSlice()),
			Port: port,
			Zone: addr.Zone(),
		}}, nil
	}

	ctx := context.Background()
	if resolveTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, resolveTimeout)
		defer cancel()
	}

	ips, err := lookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("Could not resolve address %v: %w", host, err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("Could not resolve address %v: no IP addresses found", host)
	}

	var ipv4s, ipv6s []*net.UDPAddr
	seen := make(map[string]struct{}, len(ips))
	for _, ip := range ips {
		key := ip.String()
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		u := &net.UDPAddr{
			IP:   ip.IP,
			Port: port,
			Zone: ip.Zone,
		}
		if ip.IP.To4() != nil {
			ipv4s = append(ipv4s, u)
		} else {
			ipv6s = append(ipv6s, u)
		}
	}
	return append(ipv4s, ipv6s...), nil
}

func udpAddrToAddrPort(a *net.UDPAddr) (netip.AddrPort, bool) {
	if a == nil {
		return netip.AddrPort{}, false
	}
	ap := a.AddrPort()
	if !ap.IsValid() {
		return netip.AddrPort{}, false
	}
	return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()), true
}

// udpPeerConn wraps an unconnected *net.UDPConn scoped to a single remote peer,
// allowing the client to reuse its handshake socket without closing and rebinding
// its local port.
type udpPeerConn struct {
	conn      *net.UDPConn
	raddr     *net.UDPAddr
	raddrPort netip.AddrPort
}

func (c *udpPeerConn) Read(b []byte) (int, error) {
	for {
		n, from, err := c.conn.ReadFromUDPAddrPort(b)
		if err != nil {
			return 0, err
		}
		if netip.AddrPortFrom(from.Addr().Unmap(), from.Port()) != c.raddrPort {
			continue
		}
		return n, nil
	}
}

func (c *udpPeerConn) Write(b []byte) (int, error) {
	return c.conn.WriteToUDPAddrPort(b, c.raddrPort)
}

func (c *udpPeerConn) Close() error                       { return c.conn.Close() }
func (c *udpPeerConn) LocalAddr() net.Addr                { return c.conn.LocalAddr() }
func (c *udpPeerConn) RemoteAddr() net.Addr               { return c.raddr }
func (c *udpPeerConn) SetDeadline(t time.Time) error      { return c.conn.SetDeadline(t) }
func (c *udpPeerConn) SetReadDeadline(t time.Time) error  { return c.conn.SetReadDeadline(t) }
func (c *udpPeerConn) SetWriteDeadline(t time.Time) error { return c.conn.SetWriteDeadline(t) }

func udpConnect(host string, port int) (*Connection, error) {
	h, p, err := splitHostPort(host, port)
	if err != nil {
		return nil, fmt.Errorf("Handshake failed: %w", err)
	}
	c, err := handShake(h, p)
	if err != nil {
		return nil, fmt.Errorf("Handshake failed: %w", err)
	}

	return newUDPConnection(c), nil
}

func newUDPConnection(c net.Conn) *Connection {
	outReliable := make(chan msg, 1)
	outUnreliable := make(chan msg, chanBufLength)
	inReliable := make(chan msg, chanBufLength)
	inUnreliable := make(chan msg, chanBufLength)
	reliableReady := make(chan struct{}, 1)
	reliableReady <- struct{}{}
	closed := make(chan struct{})
	transportClosed := make(chan struct{})
	writeDone := make(chan struct{})
	closeTransport := sync.OnceFunc(func() {
		close(transportClosed)
	})
	now := time.Now()
	conn := &Connection{
		connectTime:   now,
		con:           c,
		reliableIn:    inReliable,
		unreliableIn:  inUnreliable,
		reliableOut:   outReliable,
		unreliableOut: outUnreliable,
		reliableReady: reliableReady,
		closed:        closed,
		peerClosed:    transportClosed,
		writeDone:     writeDone,
		uuid:          uuid.New(),
	}
	conn.lastRecv.Store(now.UnixNano())
	acks := make(chan uint32, 1)
	go func() {
		defer func() {
			select {
			case <-closed:
				// writeUDP owns closing transportClosed after flushing on local Close().
			default:
				closeTransport()
			}
		}()
		readUDPWithActivity(c, inReliable, inUnreliable, acks, closed, transportClosed, &conn.lastRecv)
	}()
	go func() {
		defer close(writeDone)
		defer closeTransport()
		writeUDP(c, outReliable, outUnreliable, acks, reliableReady, closed, transportClosed)
	}()
	return conn
}

const (
	CCREQ_CONNECT = 0x01
	// gameName string 'QUAKE'
	// netProtocolVer byte '3'
	CCREQ_SERVER_INFO = 0x02
	// gameName string 'QUAKE'
	// netProtocolVer byte '3'
	CCREQ_PLAYER_INFO = 0x03
	// playerNum byte
	CCREQ_RULE_INFO = 0x04
	// rule string

	CCREP_ACCEPT = 0x81
	// port int32
	CCREP_REJECT = 0x82
	// reason string
	CCREP_SERVER_INFO = 0x83
	// address string
	// name string
	// level string
	// current_players byte
	// max_players byte
	// protocolVersion byte
	CCREP_PLAYER_INFO = 0x84
	// playerNum byte
	// name string
	// color int32
	// frags int32
	// connectTime int32
	// address string
	CCREP_RULE_INFO = 0x85
	// rule string
	// value string

	netProtocolVersion = 3

	NETFLAG_LENGTH_MASK = 0x0000ffff
	NETFLAG_FLAG_MASK   = 0xffff0000
	NETFLAG_DATA        = 0x00010000
	NETFLAG_ACK         = 0x00020000
	NETFLAG_NAK         = 0x00040000
	NETFLAG_EOM         = 0x00080000
	NETFLAG_UNRELIABLE  = 0x00100000
	NETFLAG_CTL         = 0x80000000

	DATAGRAM_MTU = 1400
	MAX_MSGLEN   = 64000
	quake        = "QUAKE\x00"

	// Maximum forward jump accepted for unreliable sequence numbers (with uint32 wrap-around).
	// Prevents a single corrupted or spoofed packet from stalling all future unreliable datagrams.
	maxUnreliableSeqJump = 1 << 16
)

const (
	// NETFLAG_CTL(0x80000000) | length, CCREQ_CONNECT, QUAKE\0,netProtocolVersion
	connectRequest = "\x80\x00\x00\x0c\x01QUAKE\x00\x03"
)

func handShake(host string, port int) (net.Conn, error) {
	addrs, err := resolveUDPAddrs(host, port)
	if err != nil {
		return nil, err
	}

	var errs []error
	for _, radd := range addrs {
		c, err := handShakeAddr(radd)
		if err == nil {
			return c, nil
		}
		if _, ok := errors.AsType[*rejectError](err); ok {
			return nil, err
		}
		errs = append(errs, fmt.Errorf("%s: %w", radd.String(), err))
	}
	return nil, errors.Join(errs...)
}

func handShakeAddr(radd *net.UDPAddr) (net.Conn, error) {
	target, ok := udpAddrToAddrPort(radd)
	if !ok {
		return nil, fmt.Errorf("Invalid remote address %v", radd)
	}
	c, err := net.ListenUDP(udpNetwork(radd.IP), nil)
	if err != nil {
		return nil, fmt.Errorf("Could not connect to host %v: %w", radd, err)
	}
	success := false
	defer func() {
		if !success {
			c.Close()
		}
	}()

	deadline := time.Now().Add(handshakeTimeout)
	b := make([]byte, maxMessage)
	var i int
sendLoop:
	for {
		n, err := c.WriteToUDPAddrPort([]byte(connectRequest), target)
		if err != nil {
			return nil, err
		}
		if n != len(connectRequest) {
			return nil, fmt.Errorf("Did not send full message")
		}

		readDeadline := deadline
		if handshakeRetryInterval > 0 {
			if next := time.Now().Add(handshakeRetryInterval); next.Before(readDeadline) {
				readDeadline = next
			}
		}
		if err := c.SetReadDeadline(readDeadline); err != nil {
			return nil, err
		}

		for {
			var from netip.AddrPort
			i, from, err = c.ReadFromUDPAddrPort(b)
			if err != nil {
				if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() && time.Now().Before(deadline) {
					continue sendLoop
				}
				return nil, err
			}
			if netip.AddrPortFrom(from.Addr().Unmap(), from.Port()) == target {
				break sendLoop
			}
		}
	}
	if i < 5 {
		return nil, fmt.Errorf("Return too small: %v", i)
	}
	msg := *bytes.NewBuffer(b[:i])
	var control uint32
	binary.Read(&msg, binary.BigEndian, &control)
	if control&NETFLAG_FLAG_MASK != NETFLAG_CTL ||
		control&NETFLAG_LENGTH_MASK != uint32(i) {
		return nil, fmt.Errorf("Error in reply")
	}
	ack, _ := msg.ReadByte()
	if ack == CCREP_REJECT {
		s, err := msg.ReadString(0x00)
		if err != nil {
			return nil, err
		}
		return nil, &rejectError{reason: strings.TrimSuffix(s, "\x00")}
	}
	if ack != CCREP_ACCEPT {
		return nil, fmt.Errorf("Bad Response")
	}
	if msg.Len() < 4 {
		return nil, fmt.Errorf("Return too small: %v", i)
	}

	var sockAddr uint32
	binary.Read(&msg, binary.LittleEndian, &sockAddr)
	if sockAddr < 1 || sockAddr > 65535 {
		return nil, fmt.Errorf("Invalid port in reply: %d", sockAddr)
	}
	if err := c.SetReadDeadline(time.Time{}); err != nil {
		return nil, err
	}

	peerPort := uint16(sockAddr)
	raddr := &net.UDPAddr{
		IP:   append(net.IP(nil), radd.IP...),
		Port: int(peerPort),
		Zone: radd.Zone,
	}
	success = true
	return &udpPeerConn{
		conn:      c,
		raddr:     raddr,
		raddrPort: netip.AddrPortFrom(target.Addr(), peerPort),
	}, nil
}

func isValidUnreliableSeq(seq, expected uint32) bool {
	return seq-expected <= maxUnreliableSeqJump
}

func readUDP(c net.Conn, reliableOut chan<- msg, unreliableOut chan<- msg, acks chan<- uint32, closed <-chan struct{}, peerClosed <-chan struct{}) {
	readUDPWithActivity(c, reliableOut, unreliableOut, acks, closed, peerClosed, nil)
}

func readUDPWithActivity(c net.Conn, reliableOut chan<- msg, unreliableOut chan<- msg, acks chan<- uint32, closed <-chan struct{}, peerClosed <-chan struct{}, lastRecv *atomic.Int64) {
	// Read
	defer func() {
		select {
		case <-closed:
			// Local Close() coordinates closing c after writeUDP finishes flushing.
		default:
			c.Close()
		}
	}()

	defer close(reliableOut)
	defer close(unreliableOut)
	defer close(acks)

	idleTimeout := MessageTimeout()
	resetDeadline := true
	markActive := func() {
		resetDeadline = true
		if lastRecv != nil {
			lastRecv.Store(time.Now().UnixNano())
		}
	}

	unreliableSequence := uint32(0)
	receiveSequence := uint32(0)
	var reliableBuf bytes.Buffer
	var unreliableBuf bytes.Buffer
	var ack bytes.Buffer
	sendAck := func(seq uint32) bool {
		ack.Reset()
		binary.Write(&ack, binary.BigEndian, uint32(8|NETFLAG_ACK))
		binary.Write(&ack, binary.BigEndian, seq)
		if _, err := c.Write(ack.Bytes()); err != nil {
			select {
			case <-closed:
			case <-peerClosed:
			default:
				log.Printf("ACK write failed: %v", err)
			}
			return false
		}
		return true
	}
	reliableBuf.WriteByte(1)
	b := make([]byte, maxMessage)
	for {
		if resetDeadline && idleTimeout > 0 {
			if err := c.SetReadDeadline(time.Now().Add(idleTimeout)); err != nil {
				log.Printf("SetReadDeadline failed: %v", err)
				return
			}
			resetDeadline = false
		}
		i, err := c.Read(b)
		if err != nil {
			if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
				log.Printf("Connection timed out after %v", idleTimeout)
			} else if err != io.EOF {
				log.Printf("Read failed: %v", err)
			}
			return
		}
		if i < 8 { /* net header == 2 int32 */
			continue
		}
		// first 4 byte are flag|length
		// second 4 bytes are sequence number
		// all other is data
		var length, sequence uint32
		reader := bytes.NewReader(b[:i])
		// We verified the length already. No read error possible.
		binary.Read(reader, binary.BigEndian, &length)
		binary.Read(reader, binary.BigEndian, &sequence)
		flags := length & NETFLAG_FLAG_MASK
		length = length & NETFLAG_LENGTH_MASK
		if uint32(i) != length {
			// Just ignore this message. It seems broken.
			continue
		}
		if flags&NETFLAG_CTL != 0 {
			continue
		} else if flags&NETFLAG_UNRELIABLE != 0 {
			if !isValidUnreliableSeq(sequence, unreliableSequence) {
				// Stale datagram or implausible forward sequence jump.
				continue
			}
			markActive()
			unreliableSequence = sequence + 1
			unreliableBuf.Reset()
			// we need to pass the information of unreliable forward, add the 2
			unreliableBuf.WriteByte(2)
			io.Copy(&unreliableBuf, reader)
			// make sure the data moved out is a different slice
			o := make([]byte, unreliableBuf.Len())
			copy(o, unreliableBuf.Bytes())
			m := msg{data: o}
			select {
			case <-closed:
				return
			case <-peerClosed:
				return
			default:
			}
			select {
			case unreliableOut <- m:
			case <-closed:
				return
			case <-peerClosed:
				return
			default:
				// Drop unreliable datagram when receive buffer is full
				// so incoming ACKs and reliable packets are never stalled.
			}
			continue
		} else if flags&NETFLAG_ACK != 0 {
			markActive()
			select {
			case acks <- sequence:
			case <-closed:
				return
			case <-peerClosed:
				return
			}
			continue
		} else if flags&NETFLAG_DATA != 0 {
			if sequence > receiveSequence {
				// Out-of-order future packet; drop without ACKing.
				continue
			}
			markActive()
			if sequence != receiveSequence {
				// Duplicate of an already-received packet; re-ACK without re-delivering.
				if !sendAck(sequence) {
					return
				}
				continue
			}
			if (reliableBuf.Len()-1)+reader.Len() > MAX_MSGLEN {
				log.Printf("Reliable message exceeded MAX_MSGLEN (%d)", MAX_MSGLEN)
				return
			}
			io.Copy(&reliableBuf, reader)
			if flags&NETFLAG_EOM != 0 {
				// we need to pass the information of reliable forward, add the 1
				// make sure the data moved out is a different slice
				o := make([]byte, reliableBuf.Len())
				copy(o, reliableBuf.Bytes())
				select {
				case reliableOut <- msg{data: o}:
				case <-closed:
					return
				case <-peerClosed:
					return
				}
				reliableBuf.Reset()
				reliableBuf.WriteByte(1)
			}
			receiveSequence++
			if !sendAck(sequence) {
				return
			}
			continue
		}
	}
}

func writeReliableFragment(c net.Conn, sendBuf *bytes.Buffer, reliableMsg []byte, seq uint32) error {
	chunkLen := len(reliableMsg)
	flags := uint32(NETFLAG_DATA | NETFLAG_EOM)
	if chunkLen > DATAGRAM_MTU {
		chunkLen = DATAGRAM_MTU
		flags = NETFLAG_DATA
	}
	length := uint32(chunkLen + 8)
	sendBuf.Reset()
	binary.Write(sendBuf, binary.BigEndian, length|flags)
	binary.Write(sendBuf, binary.BigEndian, seq)
	sendBuf.Write(reliableMsg[:chunkLen])
	_, err := c.Write(sendBuf.Bytes())
	return err
}

func writeUnreliableMsg(c net.Conn, sendBuf *bytes.Buffer, data []byte, seq *uint32) error {
	if len(data) < 1 {
		return nil
	}
	// first byte of msg indicates unreliable (2); do not send this byte out
	// 8 byte 'header' + data
	length := len(data) - 1 /*reliable bit*/ + 8 /*net header*/
	if length > maxMessage || length > NETFLAG_LENGTH_MASK {
		log.Printf("Unreliable message too large: %d bytes (max %d)", len(data)-1, maxMessage-8)
		return nil
	}
	sendBuf.Reset()
	binary.Write(sendBuf, binary.BigEndian, uint32(length|NETFLAG_UNRELIABLE))
	binary.Write(sendBuf, binary.BigEndian, *seq)
	*seq++
	sendBuf.Write(data[1:])
	// keep all in one write operation
	_, err := c.Write(sendBuf.Bytes())
	return err
}

func flushPendingWrites(c net.Conn, sendBuf *bytes.Buffer, reliableIn <-chan msg, unreliableIn <-chan msg, reliableInFlight bool, sendSequence *uint32, unreliableSequence *uint32) {
	deadlineSet := false
	setDeadline := func() {
		if deadlineSet {
			return
		}
		deadlineSet = true
		if timeout := getCloseFlushTimeout(); timeout > 0 {
			_ = c.SetWriteDeadline(time.Now().Add(timeout))
		}
	}

	if !reliableInFlight {
		select {
		case m, isOpen := <-reliableIn:
			if isOpen && len(m.data) >= 1 {
				setDeadline()
				if err := writeReliableFragment(c, sendBuf, m.data[1:], *sendSequence); err != nil {
					return
				}
				*sendSequence++
			}
		default:
		}
	}

	for {
		select {
		case m, isOpen := <-unreliableIn:
			if !isOpen {
				return
			}
			if len(m.data) < 1 {
				continue
			}
			setDeadline()
			if err := writeUnreliableMsg(c, sendBuf, m.data, unreliableSequence); err != nil {
				return
			}
		default:
			return
		}
	}
}

func writeUDP(c net.Conn, reliableIn <-chan msg, unreliableIn <-chan msg, acks <-chan uint32, reliableReady chan<- struct{}, closed <-chan struct{}, peerClosed <-chan struct{}) {
	retryInterval, maxResends := reliableRetryConfig()
	unreliableSequence := uint32(0)
	sendSequence := uint32(0)
	ackSequence := uint32(0)
	var reliableMsg []byte
	reliableInFlight := false
	resendCount := 0
	var sendBuf bytes.Buffer
	defer c.Close()
	resendTimer := time.NewTimer(retryInterval)
	defer resendTimer.Stop()
	resendTimer.Stop()
	for {
		var relIn <-chan msg
		if !reliableInFlight {
			relIn = reliableIn
		}
		// handle ack
		select {
		case <-closed:
			flushPendingWrites(c, &sendBuf, reliableIn, unreliableIn, reliableInFlight, &sendSequence, &unreliableSequence)
			return
		case <-peerClosed:
			select {
			case <-closed:
				flushPendingWrites(c, &sendBuf, reliableIn, unreliableIn, reliableInFlight, &sendSequence, &unreliableSequence)
			default:
			}
			return
		case sequence, ok := <-acks:
			if !ok {
				select {
				case <-closed:
					flushPendingWrites(c, &sendBuf, reliableIn, unreliableIn, reliableInFlight, &sendSequence, &unreliableSequence)
				default:
				}
				return
			}
			if sequence != sendSequence-1 {
				log.Printf("Wrong sendSequence")
				continue
			}
			if sequence != ackSequence {
				log.Printf("Wrong AckSequence")
				continue
			}
			ackSequence++
			if ackSequence != sendSequence {
				log.Printf("ack sequencing error")
			}
			// remove last message
			if len(reliableMsg) > DATAGRAM_MTU {
				reliableMsg = reliableMsg[DATAGRAM_MTU:]
			} else {
				reliableMsg = reliableMsg[:0]
			}
			resendTimer.Stop()
			resendCount = 0
			if len(reliableMsg) != 0 {
				// Previous fragment was acked; send next fragment.
				if err := writeReliableFragment(c, &sendBuf, reliableMsg, sendSequence); err != nil {
					log.Printf("Write failed: %v", err)
					return
				}
				sendSequence++
				resendTimer.Reset(retryInterval)
				continue
			}
			reliableInFlight = false
			select {
			case reliableReady <- struct{}{}:
			default:
			}

		case <-resendTimer.C:
			if !reliableInFlight {
				continue
			}
			if maxResends > 0 && resendCount >= maxResends {
				log.Printf("Reliable message timed out after %d resends", resendCount)
				return
			}
			resendCount++
			if err := writeReliableFragment(c, &sendBuf, reliableMsg, sendSequence-1); err != nil {
				log.Printf("Write failed: %v", err)
				return
			}
			resendTimer.Reset(retryInterval)

		case m, isOpen := <-relIn:
			if !isOpen {
				return
			}
			if len(m.data) < 1 {
				continue
			}
			// first byte of msg indicates reliable (1); do not send this byte out
			reliableMsg = m.data[1:]
			reliableInFlight = true
			resendCount = 0

			if err := writeReliableFragment(c, &sendBuf, reliableMsg, sendSequence); err != nil {
				log.Printf("Write failed: %v", err)
				return
			}
			sendSequence++
			resendTimer.Reset(retryInterval)

		case m, isOpen := <-unreliableIn:
			if !isOpen {
				return
			}
			if err := writeUnreliableMsg(c, &sendBuf, m.data, &unreliableSequence); err != nil {
				log.Printf("Write failed: %v", err)
				return
			}
		}
	}
}

var (
	conuuids   = make(map[uuid.UUID]*Connection)
	maxClients = 4
)

const (
	// LocalAddress is a sentinel value only used for a loopback address
	LocalAddress = "LOCAL"
)

func MaxClients() int {
	netMu.RLock()
	defer netMu.RUnlock()
	return maxClients
}

func SetMaxClients(n int) {
	netMu.Lock()
	defer netMu.Unlock()
	maxClients = n
}

func localConnect() (*Connection, error) {
	now := time.Now()
	c2sReliable := make(chan msg, chanBufLength)
	c2sUnreliable := make(chan msg, chanBufLength)
	s2cReliable := make(chan msg, chanBufLength)
	s2cUnreliable := make(chan msg, chanBufLength)
	clientClosed := make(chan struct{})
	serverClosed := make(chan struct{})
	loopClient := &Connection{
		connectTime:   now,
		addr:          "localhost",
		reliableIn:    s2cReliable,
		unreliableIn:  s2cUnreliable,
		reliableOut:   c2sReliable,
		unreliableOut: c2sUnreliable,
		closed:        clientClosed,
		peerClosed:    serverClosed,
		uuid:          uuid.New(),
	}
	// this 'server' is the connection from the server to the client
	loopServer := &Connection{
		connectTime:   now,
		addr:          LocalAddress,
		reliableIn:    c2sReliable,
		unreliableIn:  c2sUnreliable,
		reliableOut:   s2cReliable,
		unreliableOut: s2cUnreliable,
		closed:        serverClosed,
		peerClosed:    clientClosed,
		uuid:          uuid.New(),
	}
	netMu.Lock()
	if len(conuuids) >= maxClients {
		netMu.Unlock()
		return nil, fmt.Errorf("server is full")
	}
	conuuids[loopServer.uuid] = loopServer
	netMu.Unlock()
	select {
	case loopAcceptChan <- loopServer:
		return loopClient, nil
	default:
		loopServer.Close()
		loopClient.Close()
		return nil, fmt.Errorf("local connect queue full")
	}
}

func sameUDPAddr(a, b *net.UDPAddr) bool {
	if a == nil || b == nil {
		return false
	}
	return a.Port == b.Port && a.Zone == b.Zone && a.IP.Equal(b.IP)
}

func makeAcceptPacket(port int) []byte {
	buf := make([]byte, 9)
	binary.BigEndian.PutUint32(buf[:4], NETFLAG_CTL|9)
	buf[4] = CCREP_ACCEPT
	// Quake encodes the accept port as a little-endian uint32.
	binary.LittleEndian.PutUint32(buf[5:9], uint32(port))
	return buf
}

func CheckNewConnections() *Connection {
	// Drain up to cap(listenChan) pending UDP requests per call so a duplicate,
	// rejected, or failed request cannot hide subsequent UDP requests or starve
	// loopback connections, while bounding work under a UDP connect flood.
drain:
	for range cap(listenChan) {
		var req listenRequest
		select {
		case req = <-listenChan:
		default:
			break drain
		}

		log.Printf("ListenRequest from %v", req.addr.IP)
		var existing *Connection
		var tooMany bool
		netMu.RLock()
		for _, c := range conuuids {
			if c.con != nil {
				if raddr, ok := c.con.RemoteAddr().(*net.UDPAddr); ok && sameUDPAddr(raddr, req.addr) {
					existing = c
					break
				}
			}
		}
		if existing == nil && len(conuuids) >= maxClients {
			tooMany = true
		}
		netMu.RUnlock()
		if existing != nil {
			log.Printf("ListenRequest from %v already known", req.addr.IP)
			now := time.Now()
			if existing.connectTime.Add(2 * time.Second).After(now) {
				if laddr, ok := existing.con.LocalAddr().(*net.UDPAddr); ok {
					if _, err := req.conn.WriteToUDP(makeAcceptPacket(laddr.Port), req.addr); err != nil {
						log.Printf("Error resending CCREP_ACCEPT to %v: %v", req.addr, err)
					}
				}
			} else if now.Sub(time.Unix(0, existing.lastRecv.Load())) >= staleReconnectIdleTimeout {
				log.Printf("Let them retry")
				// Close stale idle connection and return nil so the server can drop
				// the closed client slot before another connection is accepted.
				existing.Close()
				return nil
			} else {
				log.Printf("Ignoring duplicate ListenRequest from active client %v", req.addr.IP)
			}
			continue
		}
		if tooMany {
			if _, err := req.conn.WriteToUDP(serverFullError, req.addr); err != nil {
				log.Printf("Error sending serverFullError to %v: %v", req.addr, err)
			}
			continue
		}

		newConn, err := net.DialUDP("udp", nil, req.addr)
		if err != nil {
			log.Printf("Error creating connection to client: %v", err)
			continue
		}
		laddr, ok := newConn.LocalAddr().(*net.UDPAddr)
		if !ok {
			log.Printf("Unexpected local address type: %T", newConn.LocalAddr())
			newConn.Close()
			continue
		}
		client := newUDPConnection(newConn)

		netMu.Lock()
		if len(conuuids) >= maxClients {
			netMu.Unlock()
			client.Close()
			if _, err := req.conn.WriteToUDP(serverFullError, req.addr); err != nil {
				log.Printf("Error sending serverFullError to %v: %v", req.addr, err)
			}
			continue
		}
		conuuids[client.uuid] = client
		netMu.Unlock()

		if _, err := req.conn.WriteToUDP(makeAcceptPacket(laddr.Port), req.addr); err != nil {
			log.Printf("Error sending CCREP_ACCEPT to %v: %v", req.addr, err)
			client.Close()
			continue
		}
		return client
	}

	// loopback only
	select {
	case conn := <-loopAcceptChan:
		return conn
	default:
		return nil
	}
}

func (c *Connection) Close() {
	c.closeOnce.Do(func() {
		if c.closed != nil {
			close(c.closed)
		}
		if c.writeDone != nil {
			if timeout := getCloseFlushTimeout(); timeout > 0 {
				timer := time.NewTimer(timeout)
				select {
				case <-c.writeDone:
				case <-timer.C:
				}
				timer.Stop()
			}
		}
		if c.con != nil {
			c.con.Close()
		}
		netMu.Lock()
		delete(conuuids, c.uuid)
		netMu.Unlock()
	})
}

func (c *Connection) readBuffered() ([]byte, bool, bool) {
	reliableClosed := false
	select {
	case m, isOpen := <-c.reliableIn:
		if isOpen {
			return m.data, true, false
		}
		reliableClosed = true
	default:
	}
	select {
	case m, isOpen := <-c.unreliableIn:
		if isOpen {
			return m.data, true, false
		}
		return nil, false, true
	default:
	}
	return nil, false, reliableClosed
}

func (c *Connection) GetMessage() ([]byte, error) {
	if c.reliableIn == nil && c.unreliableIn == nil {
		return nil, fmt.Errorf("Connection is not established")
	}
	select {
	case <-c.closed:
		return nil, fmt.Errorf("Connection is not open")
	default:
	}
	if data, ok, closed := c.readBuffered(); closed {
		c.Close()
		return nil, fmt.Errorf("Connection is not open")
	} else if ok {
		return data, nil
	}
	select {
	case <-c.closed:
		return nil, fmt.Errorf("Connection is not open")
	case <-c.peerClosed:
		// Re-check incoming channels so messages sent just before peer.Close() are not dropped.
		if data, ok, _ := c.readBuffered(); ok {
			return data, nil
		}
		c.Close()
		return nil, fmt.Errorf("Connection is not open")
	default:
		return nil, nil
	}
}

func (c *Connection) SendMessage(data []byte) int {
	if c.reliableOut == nil {
		return -1
	}

	select {
	case <-c.closed:
		return -1
	case <-c.peerClosed:
		return -1
	default:
	}

	if c.con != nil && len(data) > MAX_MSGLEN {
		log.Printf("Reliable message too large: %d bytes (max %d)", len(data), MAX_MSGLEN)
		return 0
	}

	if c.reliableReady != nil {
		select {
		case <-c.closed:
			return -1
		case <-c.peerClosed:
			return -1
		case <-c.reliableReady:
		default:
			return 0
		}
	}

	m := make([]byte, len(data)+1)
	m[0] = 1
	copy(m[1:], data)

	select {
	case c.reliableOut <- msg{data: m}:
		return 1
	case <-c.closed:
		return -1
	case <-c.peerClosed:
		return -1
	default:
		if c.reliableReady != nil {
			select {
			case c.reliableReady <- struct{}{}:
			default:
			}
		}
		return 0
	}
}

func (c *Connection) SendUnreliableMessage(data []byte) int {
	if c.unreliableOut == nil {
		return -1
	}

	select {
	case <-c.closed:
		return -1
	case <-c.peerClosed:
		return -1
	default:
	}

	if c.con != nil && len(data)+8 > maxMessage {
		log.Printf("Unreliable message too large: %d bytes (max %d)", len(data), maxMessage-8)
		return 0
	}

	m := make([]byte, len(data)+1)
	m[0] = 2
	copy(m[1:], data)

	// non-blocking send so unreliable messages never stall when buffer is full
	select {
	case c.unreliableOut <- msg{data: m}:
		return 1
	case <-c.closed:
		return -1
	case <-c.peerClosed:
		return -1
	default:
		log.Printf("Ignored sending as c.unreliableOut is full? %d, %d",
			cap(c.unreliableOut), len(c.unreliableOut))
		return 0
	}
}

func (c *Connection) CanSendMessage() bool {
	// if channel is disconnected return false
	if c.reliableOut == nil {
		log.Printf("CanSend nil false")
		return false
	}
	select {
	case <-c.closed:
		return false
	case <-c.peerClosed:
		return false
	default:
	}
	if c.reliableReady != nil {
		return len(c.reliableReady) > 0
	}
	return len(c.reliableOut) < cap(c.reliableOut)
}

func Shutdown() {
	StopListen()
	drainLoopAccept()
}

var (
	listenMu   sync.Mutex
	listenConn *net.UDPConn
	listenStop chan struct{}
	listenDone chan struct{}
	listenChan chan listenRequest
)

func init() {
	listenChan = make(chan listenRequest, 4)
}

type listenRequest struct {
	addr *net.UDPAddr
	conn *net.UDPConn
}

func Listening() bool {
	netMu.RLock()
	defer netMu.RUnlock()
	return listenConn != nil
}

func Listen(numMaxClients int) {
	listenMu.Lock()
	defer listenMu.Unlock()
	stopListenLocked()
	netMu.Lock()
	maxClients = numMaxClients
	p := port
	netMu.Unlock()
	addr, err := net.ResolveUDPAddr("udp", ":"+strconv.Itoa(p))
	if err != nil {
		log.Printf("Listen could not create addr: %v", err)
		return
	}
	con, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Printf("Listen could not create connection: %v", err)
		return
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
		defer func() {
			con.Close()
			netMu.Lock()
			if listenConn == con {
				listenConn = nil
				listenStop = nil
				listenDone = nil
				drainListenChan()
			}
			netMu.Unlock()
		}()
		listenToNewClients(con, listenChan, stop)
	}()
}

func drainLoopAccept() {
	for {
		select {
		case conn := <-loopAcceptChan:
			conn.Close()
		default:
			return
		}
	}
}

func drainListenChan() {
	for {
		select {
		case <-listenChan:
			log.Printf("draining listenChan")
		default:
			return
		}
	}
}

func StopListen() {
	listenMu.Lock()
	defer listenMu.Unlock()
	stopListenLocked()
}

func stopListenLocked() {
	netMu.Lock()
	con := listenConn
	stop := listenStop
	done := listenDone
	listenConn = nil
	listenStop = nil
	listenDone = nil
	netMu.Unlock()
	if stop != nil {
		close(stop)
	}
	if con != nil {
		con.Close()
	}
	if done != nil {
		<-done
	}
	drainListenChan()
}

func makeRejectPacket(reason string) []byte {
	length := 4 + 1 + len(reason) + 1
	buf := make([]byte, length)
	binary.BigEndian.PutUint32(buf[:4], NETFLAG_CTL|uint32(length))
	buf[4] = CCREP_REJECT
	copy(buf[5:], reason)
	buf[length-1] = 0
	return buf
}

var (
	versionError    = makeRejectPacket("Incompatible version.\n")
	serverFullError = makeRejectPacket("Server is full.\n")
)

func listenToNewClients(conn *net.UDPConn, listenChan chan<- listenRequest, stop <-chan struct{}) {
	buf := make([]byte, maxMessage)
	for {
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-stop:
				return
			default:
			}
			log.Printf("ReadFromUDP error: %v", err)
			return
		}
		if n < 5 {
			continue
		}
		reader := bytes.NewBuffer(buf[:n])
		var length uint32
		binary.Read(reader, binary.BigEndian, &length)
		flags := length & NETFLAG_FLAG_MASK
		length = length & NETFLAG_LENGTH_MASK
		if flags != NETFLAG_CTL {
			continue
		}
		if length != uint32(n) {
			continue
		}
		command, err := reader.ReadByte()
		if err != nil {
			continue
		}
		switch command {
		default:
			continue
		case CCREQ_SERVER_INFO:
			log.Printf("CCREQ_SERVER_INFO")
			// TODO
			continue
		case CCREQ_PLAYER_INFO:
			log.Printf("CCREQ_PLAYER_INFO")
			// TODO
			continue
		case CCREQ_RULE_INFO:
			log.Printf("CCREQ_RULE_INFO")
			// TODO
			continue
		case CCREQ_CONNECT:
			q, err := reader.ReadString('\x00')
			if err != nil || q != quake {
				log.Printf("ReadString: %v, %v", q, err)
				// If the client does not speak quake no aswer is ok
				continue
			}
			v, err := reader.ReadByte()
			if err != nil {
				// message is broken, ignore
				continue
			}
			if v != netProtocolVersion {
				log.Printf("ProtoVersion: %v", v)
				conn.WriteToUDP(versionError, addr)
				continue
			}
			// this is a much as we can verify from within this routine,
			// everything else must happen in the main routine
			select {
			case <-stop:
				return
			default:
			}
			select {
			case listenChan <- listenRequest{
				addr: addr,
				conn: conn,
			}:
			case <-stop:
				return
			}
		}
	}
}
