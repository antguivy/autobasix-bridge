package printer

import (
	"fmt"
	"net"
	"strings"
	"time"
)

const (
	defaultNetworkDialTimeout  = 5 * time.Second
	defaultNetworkWriteTimeout = 15 * time.Second
	defaultNetworkProbeTimeout = 2 * time.Second
)

type NetworkPrinter struct {
	DialTimeout  time.Duration
	WriteTimeout time.Duration
}

func resolveNetworkAddress(target string) (string, error) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return "", fmt.Errorf("network printer target is required")
	}
	if _, _, err := net.SplitHostPort(trimmed); err != nil {
		return net.JoinHostPort(trimmed, "9100"), nil
	}
	return trimmed, nil
}

func (n *NetworkPrinter) Print(target string, data []byte) error {
	// target should be "IP:PORT" (e.g., "192.168.1.50:9100").
	// If no port is specified, default to 9100.
	address, err := resolveNetworkAddress(target)
	if err != nil {
		return err
	}

	dialTimeout := n.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultNetworkDialTimeout
	}
	writeTimeout := n.WriteTimeout
	if writeTimeout <= 0 {
		writeTimeout = defaultNetworkWriteTimeout
	}

	// Safe transient retry: retry once ONLY when TCP dial fails (0 bytes sent).
	// Never retry after conn.Write begins, to avoid printing duplicate/corrupted receipts.
	var conn net.Conn
	for attempt := 0; attempt < 2; attempt++ {
		conn, err = net.DialTimeout("tcp", address, dialTimeout)
		if err == nil {
			break
		}
		if attempt == 0 {
			time.Sleep(250 * time.Millisecond)
		}
	}
	if err != nil {
		return fmt.Errorf("failed to connect to network printer: %w", err)
	}
	defer conn.Close()

	// Prevent a stalled TCP 9100 printer from blocking the per-printer mutex indefinitely.
	if err := conn.SetDeadline(time.Now().Add(writeTimeout)); err != nil {
		return fmt.Errorf("failed to set network printer deadline: %w", err)
	}

	_, err = conn.Write(data)
	if err != nil {
		return fmt.Errorf("failed to send data to network printer: %w", err)
	}

	return nil
}

// Probe verifies TCP 9100 reachability and optionally queries ESC/POS DLE EOT 1 status.
func (n *NetworkPrinter) Probe(target string, checkEscPos bool) (ProbeResult, error) {
	address, err := resolveNetworkAddress(target)
	if err != nil {
		return ProbeResult{}, err
	}

	start := time.Now()
	dialTimeout := n.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultNetworkProbeTimeout
	}

	conn, err := net.DialTimeout("tcp", address, dialTimeout)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return ProbeResult{
			Type:         "network",
			Target:       address,
			Reachable:    false,
			Status:       "offline",
			StatusDetail: err.Error(),
			LatencyMs:    latency,
		}, nil
	}
	defer conn.Close()

	if !checkEscPos {
		return ProbeResult{
			Type:      "network",
			Target:    address,
			Reachable: true,
			Status:    "ready",
			LatencyMs: latency,
		}, nil
	}

	// Send ESC/POS real-time status request: DLE EOT 1
	_ = conn.SetDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err := conn.Write([]byte{0x10, 0x04, 0x01}); err != nil {
		return ProbeResult{
			Type:         "network",
			Target:       address,
			Reachable:    true,
			Status:       "ready",
			StatusDetail: "tcp reachable (status query unsupported)",
			LatencyMs:    latency,
		}, nil
	}

	buf := make([]byte, 1)
	if _, err := conn.Read(buf); err != nil {
		// Many network bridges accept TCP 9100 without returning DLE EOT bytes.
		return ProbeResult{
			Type:         "network",
			Target:       address,
			Reachable:    true,
			Status:       "ready",
			StatusDetail: "tcp reachable",
			LatencyMs:    latency,
		}, nil
	}

	statusByte := buf[0]
	if statusByte&0x08 != 0 {
		return ProbeResult{
			Type:         "network",
			Target:       address,
			Reachable:    true,
			Status:       "offline",
			StatusDetail: fmt.Sprintf("escpos offline bit set (0x%02x)", statusByte),
			LatencyMs:    latency,
		}, nil
	}
	if statusByte&0x20 != 0 {
		return ProbeResult{
			Type:         "network",
			Target:       address,
			Reachable:    true,
			Status:       "error",
			StatusDetail: fmt.Sprintf("escpos error/paper bit set (0x%02x)", statusByte),
			LatencyMs:    latency,
		}, nil
	}

	return ProbeResult{
		Type:         "network",
		Target:       address,
		Reachable:    true,
		Status:       "ready",
		StatusDetail: "escpos online",
		LatencyMs:    latency,
	}, nil
}
