package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSOCKS5Probe(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := listener.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	relay, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	if err := relay.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	port := relay.LocalAddr().(*net.UDPAddr).Port
	s := settings{Address: listener.Addr().String(), Username: "alice", Password: "secret"}
	udpResult := make(chan error, 1)
	go func() {
		var query [128]byte
		n, from, err := relay.ReadFromUDP(query[:])
		if err == nil {
			if n < 22 || !bytes.Equal(query[:10], []byte{0, 0, 0, 1, 1, 1, 1, 1, 0, 53}) {
				err = errors.New("unexpected SOCKS5 UDP query")
			} else {
				query[12] |= 0x80
				_, err = relay.WriteToUDP(query[:n], from)
			}
		}
		udpResult <- err
	}()
	tcpResult := make(chan error, 1)
	go func() {
		err := mockSOCKSExchange(listener, []byte("\x05\x01\x00\x03\x0bdiscord.com\x01\xbb"),
			[]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}, false)
		if err == nil {
			err = mockSOCKSExchange(listener, []byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0},
				[]byte{5, 0, 0, 1, 0, 0, 0, 0, byte(port >> 8), byte(port)}, true)
		}
		tcpResult <- err
	}()
	if err := checkProxy(s, true); err != nil {
		t.Fatal(err)
	}
	if err := <-tcpResult; err != nil {
		t.Fatal(err)
	}
	if err := <-udpResult; err != nil {
		t.Fatal(err)
	}
}

func mockSOCKSExchange(listener net.Listener, request, response []byte, waitForClose bool) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	exchanges := []struct{ read, reply []byte }{
		{[]byte{5, 1, 2}, []byte{5, 2}},
		{[]byte("\x01\x05alice\x06secret"), []byte{1, 0}},
		{request, response},
	}
	for _, step := range exchanges {
		got := make([]byte, len(step.read))
		if _, err := io.ReadFull(conn, got); err != nil {
			return err
		}
		if !bytes.Equal(got, step.read) {
			return fmt.Errorf("unexpected SOCKS5 request %x", got)
		}
		for _, b := range step.reply {
			if _, err := conn.Write([]byte{b}); err != nil {
				return err
			}
		}
	}
	if waitForClose {
		var data [1]byte
		if _, err := conn.Read(data[:]); err != io.EOF {
			return fmt.Errorf("expected client to close the UDP control connection: %v", err)
		}
	}
	return nil
}

func TestSettingsRejectUnsupportedEndpoint(t *testing.T) {
	for _, addr := range []string{"socks5://127.0.0.1:1080", "[::1]:1080", "127.0.0.1:0"} {
		if _, _, err := (settings{Address: addr}).validate(); err == nil {
			t.Errorf("accepted %q", addr)
		}
	}
	s := settings{Address: "127.0.0.1:1080", Username: strings.Repeat("x", 256), Password: "test"}
	if _, _, err := s.validate(); err == nil {
		t.Error("accepted a username too long for SOCKS5")
	}
}
