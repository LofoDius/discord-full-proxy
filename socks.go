package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

func proxyEndpoint(ctx context.Context, s settings) (net.IP, uint16, error) {
	host, port, err := s.validate()
	if err != nil {
		return nil, 0, err
	}
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return nil, 0, fmt.Errorf("resolve SOCKS5 server IPv4: %w", err)
	}
	if len(ips) == 0 {
		return nil, 0, errors.New("SOCKS5 server has no IPv4 address")
	}
	return ips[0], port, nil
}

const (
	socksConnect   = 1
	socksAssociate = 3
)

func socksRequest(ctx context.Context, endpoint string, s settings, command byte, address []byte) (net.Conn, string, uint16, error) {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp4", endpoint)
	if err != nil {
		return nil, "", 0, err
	}
	keep := false
	defer func() {
		if !keep {
			conn.Close()
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	if until, ok := ctx.Deadline(); ok && until.Before(deadline) {
		deadline = until
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, "", 0, err
	}
	method := byte(0)
	if s.Username != "" {
		method = 2
	}
	if _, err := conn.Write([]byte{5, 1, method}); err != nil {
		return nil, "", 0, err
	}
	var response [4]byte
	if _, err := io.ReadFull(conn, response[:2]); err != nil {
		return nil, "", 0, err
	}
	if response[0] != 5 || response[1] != method {
		return nil, "", 0, errors.New("SOCKS5 server rejected the selected authentication method")
	}
	if method == 2 {
		auth := append([]byte{1, byte(len(s.Username))}, s.Username...)
		auth = append(append(auth, byte(len(s.Password))), s.Password...)
		if _, err := conn.Write(auth); err != nil {
			return nil, "", 0, err
		}
		if _, err := io.ReadFull(conn, response[:2]); err != nil {
			return nil, "", 0, err
		}
		if response[0] != 1 || response[1] != 0 {
			return nil, "", 0, errors.New("SOCKS5 authentication failed")
		}
	}
	if _, err := conn.Write(append([]byte{5, command, 0}, address...)); err != nil {
		return nil, "", 0, err
	}
	if _, err := io.ReadFull(conn, response[:]); err != nil {
		return nil, "", 0, err
	}
	if response[0] != 5 || response[2] != 0 {
		return nil, "", 0, errors.New("invalid SOCKS5 response")
	}
	if response[1] != 0 {
		return nil, "", 0, fmt.Errorf("SOCKS5 reply code 0x%02x", response[1])
	}
	if command == socksAssociate && response[3] != 1 {
		return nil, "", 0, errors.New("UDP relay must be given as an IPv4 address")
	}
	var size int
	switch response[3] {
	case 1:
		size = 4
	case 4:
		size = 16
	case 3:
		if _, err := io.ReadFull(conn, response[:1]); err != nil {
			return nil, "", 0, err
		}
		size = int(response[0])
	default:
		return nil, "", 0, errors.New("unknown SOCKS5 address type")
	}
	bound := make([]byte, size+2)
	if _, err := io.ReadFull(conn, bound); err != nil {
		return nil, "", 0, err
	}
	host := string(bound[:size])
	if response[3] != 3 {
		host = net.IP(bound[:size]).String()
	}
	keep = true
	return conn, host, binary.BigEndian.Uint16(bound[size:]), nil
}

func checkProxy(s settings, testDatagrams bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ip, port, err := proxyEndpoint(ctx, s)
	if err != nil {
		return err
	}
	endpoint := net.JoinHostPort(ip.String(), strconv.Itoa(int(port)))
	const target = "discord.com"
	tcpAddress := append(append([]byte{3, byte(len(target))}, target...), 1, 187)
	tcp, _, _, err := socksRequest(ctx, endpoint, s, socksConnect, tcpAddress)
	if err != nil {
		return fmt.Errorf("CONNECT discord.com:443: %w", err)
	}
	tcp.Close()
	fmt.Println("TCP CONNECT discord.com:443 OK")
	udp, host, relayPort, err := socksRequest(ctx, endpoint, s, socksAssociate, []byte{1, 0, 0, 0, 0, 0, 0})
	if err != nil {
		return fmt.Errorf("UDP ASSOCIATE: %w", err)
	}
	defer udp.Close()
	if relayPort == 0 || net.ParseIP(host).To4() == nil {
		return errors.New("UDP ASSOCIATE must return an IPv4 relay address and a usable port")
	}
	fmt.Println("UDP ASSOCIATE OK")
	if testDatagrams {
		if host == "0.0.0.0" {
			host = ip.String()
		}
		if err := checkUDPRelay(ctx, net.JoinHostPort(host, strconv.Itoa(int(relayPort)))); err != nil {
			return fmt.Errorf("UDP round trip to 1.1.1.1:53: %w", err)
		}
		fmt.Println("UDP round trip to 1.1.1.1:53 OK")
	}
	return nil
}

func checkUDPRelay(ctx context.Context, endpoint string) error {
	dialer := net.Dialer{Timeout: 4 * time.Second}
	conn, err := dialer.DialContext(ctx, "udp4", endpoint)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline := time.Now().Add(4 * time.Second)
	if until, ok := ctx.Deadline(); ok && until.Before(deadline) {
		deadline = until
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	// SOCKS5 UDP header, followed by a DNS A query for discord.com.
	header := []byte{0, 0, 0, 1, 1, 1, 1, 1, 0, 53}
	query := []byte{0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0,
		7, 'd', 'i', 's', 'c', 'o', 'r', 'd', 3, 'c', 'o', 'm', 0, 0, 1, 0, 1}
	if _, err := rand.Read(query[:2]); err != nil {
		return err
	}
	if _, err := conn.Write(append(header, query...)); err != nil {
		return err
	}
	var response [4096]byte
	n, err := conn.Read(response[:])
	if err != nil {
		return err
	}
	if n < len(header)+12 || !bytes.Equal(response[:len(header)], header) ||
		!bytes.Equal(response[len(header):len(header)+2], query[:2]) || response[len(header)+2]&0x80 == 0 {
		return errors.New("invalid or unexpected DNS response from the UDP relay")
	}
	return nil
}
