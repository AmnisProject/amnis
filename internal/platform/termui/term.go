// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package termui

import (
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// IsStdinTTY reports whether os.Stdin is attached to a real terminal device.
func IsStdinTTY() bool {
	_, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS)
	return err == nil
}

// ReadPassword reads a secret line from os.Stdin with terminal echo disabled when stdin is a TTY.
// Reading unbuffered 1 byte at a time prevents bufio from consuming subsequent lines on piped stdin.
func ReadPassword(w io.Writer, prompt string) (string, error) {
	if w != nil && prompt != "" {
		Writef(w, "%s", prompt)
	}
	fd := int(os.Stdin.Fd())
	termios, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err == nil {
		noEcho := *termios
		noEcho.Lflag &^= unix.ECHO
		noEcho.Lflag |= unix.ICANON | unix.ISIG
		if setErr := unix.IoctlSetTermios(fd, unix.TCSETS, &noEcho); setErr == nil {
			defer func() {
				_ = unix.IoctlSetTermios(fd, unix.TCSETS, termios)
				if w != nil {
					Writeln(w)
				}
			}()
		}
	}
	line, readErr := ReadLineUnbuffered(os.Stdin)
	if readErr != nil && line == "" {
		return "", readErr
	}
	return strings.TrimSpace(line), nil
}

// ReadLineUnbuffered reads a single line byte-by-byte without buffering ahead.
func ReadLineUnbuffered(r io.Reader) (string, error) {
	var buf []byte
	var b [1]byte
	for {
		n, err := r.Read(b[:])
		if n > 0 {
			if b[0] == '\n' {
				return string(buf), nil
			}
			if b[0] != '\r' {
				buf = append(buf, b[0])
			}
		}
		if err != nil {
			if len(buf) > 0 && err == io.EOF {
				return string(buf), nil
			}
			return string(buf), err
		}
	}
}
