package main

import (
	"bufio"
	"context"
	"io"
	"log"
	"net"
	"time"
)

// runGateway allows the ACME HTTP challenge and HTTPS to share an ingress port.
// Caddy terminates TLS and serves ACME challenges on its original listeners.
func runGateway(ctx context.Context, address, httpAddress, tlsAddress string) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	defer listener.Close()
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	const maxConnections = 256
	slots := make(chan struct{}, maxConnections)
	log.Printf("Lanvia HTTP/TLS ingress listening on %s", address)
	for {
		client, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				forwardClient(client, httpAddress, tlsAddress)
			}()
		default:
			client.Close()
		}
	}
}

func forwardClient(client net.Conn, httpAddress, tlsAddress string) {
	defer client.Close()
	reader := bufio.NewReader(client)
	if err := client.SetReadDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return
	}
	first, err := reader.Peek(1)
	if err != nil || client.SetReadDeadline(time.Time{}) != nil {
		return
	}
	address := httpAddress
	if first[0] == 0x16 {
		address = tlsAddress
	}
	upstream, err := net.DialTimeout("tcp", address, 5*time.Second)
	if err != nil {
		return
	}
	defer upstream.Close()
	clientTCP := client.(*net.TCPConn)
	upstreamTCP := upstream.(*net.TCPConn)
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(upstreamTCP, reader)
		_ = upstreamTCP.CloseWrite()
		close(done)
	}()
	_, _ = io.Copy(clientTCP, upstreamTCP)
	_ = clientTCP.CloseWrite()
	_ = clientTCP.CloseRead()
	<-done
}
