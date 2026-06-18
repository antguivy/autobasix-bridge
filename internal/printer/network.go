package printer

import (
	"fmt"
	"net"
	"time"
)

type NetworkPrinter struct{}

func (n *NetworkPrinter) Print(target string, data []byte) error {
	// target should be "IP:PORT" (e.g., "192.168.1.50:9100")
	// If no port is specified, default to 9100
	address := target
	if _, _, err := net.SplitHostPort(target); err != nil {
		address = net.JoinHostPort(target, "9100")
	}

	conn, err := net.DialTimeout("tcp", address, 5*time.Second)
	if err != nil {
		return fmt.Errorf("failed to connect to network printer: %w", err)
	}
	defer conn.Close()

	_, err = conn.Write(data)
	if err != nil {
		return fmt.Errorf("failed to send data to network printer: %w", err)
	}

	return nil
}
