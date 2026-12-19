//go:build loopback && performance

package ui

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/capture"
	"github.com/jtrull101/tcpview/internal/store"
)

// measuredLoopback forwards real captured frames after checking fixture identity and order.
type measuredLoopback struct {
	*capture.Live
	verified chan store.Packet
}

// Packets returns only packets observed by the sequence checker.
func (m *measuredLoopback) Packets() <-chan store.Packet { return m.verified }

// TestLoopbackTargetRate confines synthetic UDP traffic to the namespace created by the Make target.
func TestLoopbackTargetRate(t *testing.T) {
	t.Parallel()
	interfaces, err := net.Interfaces()
	if err != nil || len(interfaces) != 1 || interfaces[0].Name != "lo" || interfaces[0].Flags&net.FlagLoopback == 0 {
		t.Fatalf("requires private loopback: %v", err)
	}
	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	dest := listener.LocalAddr().(*net.UDPAddr)
	sender, err := net.DialUDP("udp4", nil, dest)
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	live, err := capture.NewLive(capture.Options{Iface: "lo", Promiscuous: true})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	ctx, cancel := context.WithTimeout(t.Context(), terminalTimeout)
	defer cancel()
	source := &measuredLoopback{Live: live, verified: make(chan store.Packet, 1024)}
	// Drain the receiving socket independently of libpcap.
	go func() {
		var buf [frameBytes]byte
		for {
			if _, err := listener.Read(buf[:]); err != nil {
				return
			}
		}
	}()
	measureTerminal(t, source, func(start time.Time) <-chan error {
		result := make(chan error, 1)
		sent := make(chan error, 1)
		go func() { sent <- sendLoopback(ctx, sender, start) }()
		go func() {
			defer close(source.verified)
			result <- source.verify(ctx, dest.Port, sent)
		}()
		return result
	})
	kernel, device, available := live.CaptureDrops()
	t.Logf("libpcap drops kernel %d device %d available %t", kernel, device, available)
	if !available || kernel != 0 || device != 0 {
		t.Fatal("live loss counters unavailable or nonzero")
	}
}

// sendLoopback places each sequence number at the tail of the payload for link-independent validation.
func sendLoopback(ctx context.Context, sender *net.UDPConn, start time.Time) error {
	var payload [frameBytes]byte
	for group := range workloadFrames / frameGroup {
		release := start.Add(time.Duration(group) * groupCadence)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(release)):
		}
		for i := range frameGroup {
			binary.BigEndian.PutUint64(payload[len(payload)-8:], uint64(group*frameGroup+i))
			if _, err := sender.Write(payload[:]); err != nil {
				return err
			}
		}
	}
	return nil
}

// verify requires one frame per datagram, preserving order from the first to the last.
func (m *measuredLoopback) verify(ctx context.Context, port int, sent <-chan error) error {
	for i := 0; i < workloadFrames; {
		select {
		case <-ctx.Done():
			return fmt.Errorf("captured %d: %w", i, ctx.Err())
		case err := <-sent:
			if err != nil {
				return err
			}
			sent = nil
		case p, ok := <-m.Live.Packets():
			if !ok || p.Proto != store.ProtoUDP || int(p.DstPort) != port || len(p.Raw) < frameBytes {
				return fmt.Errorf("unexpected capture at %d", i)
			}
			seq := binary.BigEndian.Uint64(p.Raw[len(p.Raw)-8:])
			if seq != uint64(i) {
				kernel, device, available := m.CaptureDrops()
				return fmt.Errorf("expected sequence %d got %d, kernel %d device %d available %t", i, seq, kernel, device, available)
			}
			select {
			case m.verified <- p:
			case <-ctx.Done():
				return ctx.Err()
			}
			i++
		}
	}
	if sent != nil {
		return <-sent
	}
	return nil
}
