package printer

import (
	"bytes"
	"encoding/base64"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestResolveNetworkAddress(t *testing.T) {
	tests := []struct {
		name    string
		target  string
		want    string
		wantErr bool
	}{
		{name: "ip without port defaults to 9100", target: "192.168.1.50", want: "192.168.1.50:9100"},
		{name: "ip with explicit port", target: "192.168.1.50:9101", want: "192.168.1.50:9101"},
		{name: "trimmed ip", target: "  10.0.0.15  ", want: "10.0.0.15:9100"},
		{name: "ipv6 without port", target: "::1", want: "[::1]:9100"},
		{name: "empty target fails", target: "   ", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveNetworkAddress(tc.target)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for target %q, got nil", tc.target)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, got)
			}
		})
	}
}

func TestNetworkPrinterPrintSuccess(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start test TCP listener: %v", err)
	}
	defer ln.Close()

	received := make(chan []byte, 1)
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		data, _ := io.ReadAll(conn)
		received <- data
	}()

	payload := []byte{0x1b, 0x40, 'O', 'K', 0x0a}
	p := &NetworkPrinter{
		DialTimeout:  time.Second,
		WriteTimeout: time.Second,
	}
	if err := p.Print(ln.Addr().String(), payload); err != nil {
		t.Fatalf("expected Print to succeed, got: %v", err)
	}

	select {
	case got := <-received:
		if !bytes.Equal(got, payload) {
			t.Fatalf("expected %v, got %v", payload, got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for TCP listener to receive payload")
	}
}

func TestNetworkPrinterRejectsEmptyTarget(t *testing.T) {
	p := &NetworkPrinter{}
	err := p.Print("", []byte("hello"))
	if err == nil || !strings.Contains(err.Error(), "target is required") {
		t.Fatalf("expected target required error, got: %v", err)
	}
}

func TestPrintNetworkCopiesOverTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start test TCP listener: %v", err)
	}
	defer ln.Close()

	done := make(chan int, 1)
	go func() {
		count := 0
		for i := 0; i < 2; i++ {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				break
			}
			_, _ = io.ReadAll(conn)
			conn.Close()
			count++
		}
		done <- count
	}()

	err = Print(PrintRequest{
		Type:   "network",
		Target: ln.Addr().String(),
		Format: "raw",
		Data:   base64.StdEncoding.EncodeToString([]byte("TICKET")),
		Options: &PrintOptions{
			Copies: 2,
		},
	})
	if err != nil {
		t.Fatalf("expected Print over network to succeed, got: %v", err)
	}

	if got := <-done; got != 2 {
		t.Fatalf("expected 2 copies received over TCP, got %d", got)
	}
}

func TestNetworkPrinterProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start test TCP listener: %v", err)
	}
	defer ln.Close()

	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 3)
		_, _ = conn.Read(buf)
		_, _ = conn.Write([]byte{0x12}) // online status byte (bits 0x08 & 0x20 clear)
	}()

	p := &NetworkPrinter{DialTimeout: time.Second}
	res, err := p.Probe(ln.Addr().String(), true)
	if err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	if !res.Reachable || res.Status != "ready" {
		t.Fatalf("expected reachable ready printer, got %+v", res)
	}
}

