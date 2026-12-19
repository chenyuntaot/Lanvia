package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/term"

	"lanvia/internal/client"
)

func (a app) joinCommand(args []string) error {
	server, err := client.ServerURL(args[1])
	if err != nil {
		return err
	}
	port := 22
	if len(args) == 4 {
		port, err = strconv.Atoi(args[3])
		if err != nil || !client.ValidPort(port) {
			return errors.New("SSH 端口必须在 1 到 65535 之间")
		}
	}
	var code string
	interactive := args[2] == "-" && term.IsTerminal(int(os.Stdin.Fd()))
	switch {
	case interactive:
		code, err = promptPairingCode()
	case args[2] == "-":
		var data []byte
		data, err = io.ReadAll(io.LimitReader(os.Stdin, 4096))
		code = string(data)
	default:
		var data []byte
		data, err = os.ReadFile(args[2])
		code = string(data)
	}
	if err != nil {
		return err
	}

	life, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(life, 45*time.Second)
	defer cancel()
	if err := a.join(ctx, server, code, port); err != nil {
		return err
	}
	if interactive {
		fmt.Println("Pairing completed.")
	}
	return nil
}

func promptPairingCode() (code string, err error) {
	fd := int(os.Stdin.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, term.Restore(fd, state)) }()

	// ReadPassword handles Enter and Ctrl+C directly and keeps the code hidden.
	console := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{os.Stdin, os.Stderr}, "")
	code, err = console.ReadPassword("Paste pairing code and press Enter to submit (Ctrl+C to cancel): ")
	if errors.Is(err, io.EOF) {
		fmt.Fprint(os.Stderr, "\r\n")
		return "", errors.New("pairing canceled")
	}
	if errors.Is(err, term.ErrPasteIndicator) {
		err = nil
	}
	return code, err
}
