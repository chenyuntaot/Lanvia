package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"syscall"
	"time"
)

var containerHost = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)

func runContainer(life context.Context) error {
	host := os.Getenv("ABILO_DOMAIN")
	if !containerHost.MatchString(host) {
		return errors.New("ABILO_DOMAIN must be a hostname or public IPv4 address")
	}
	port := os.Getenv("ABILO_URL_PORT")
	mode := port == ":80"
	if port != "" && port != ":443" && !mode {
		return errors.New("ABILO_URL_PORT must be empty, :443, or :80")
	}
	publicURL := "https://" + host + port

	ctx, cancel := context.WithCancel(life)
	defer cancel()
	results := make(chan error, 3)
	workers := 0
	start := func(name string, run func() error) {
		workers++
		go func() {
			err := run()
			if err == nil && ctx.Err() == nil {
				err = errors.New("exited unexpectedly")
			}
			if err != nil {
				err = fmt.Errorf("%s: %w", name, err)
			}
			results <- err
		}()
	}
	start("Lanvia", func() error {
		return runServer(ctx, nil, "127.0.0.1:8080", publicURL)
	})
	start("Caddy", func() error {
		cmd := exec.CommandContext(ctx, "/usr/bin/caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
		cmd.WaitDelay = 8 * time.Second
		err := cmd.Run()
		if ctx.Err() != nil {
			return nil
		}
		return err
	})
	if mode {
		start("HTTP/TLS ingress", func() error {
			return runGateway(ctx, ":8082", "127.0.0.1:8081", "127.0.0.1:8443")
		})
	}

	var result error
	for range workers {
		result = errors.Join(result, <-results)
		cancel()
	}
	return result
}
