package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
	"rsc.io/qr"
)

func colorsEnabled() bool {
	return os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

func colorize(code, s string) string {
	if !colorsEnabled() {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func badgeOK(msg string) string   { return colorize("1;32", "[OK]") + " " + msg }
func badgeWarn(msg string) string { return colorize("1;33", "[WARN]") + " " + msg }
func badgeErr(msg string) string  { return colorize("1;31", "[ERR]") + " " + msg }
func boldCyan(msg string) string  { return colorize("1;36", msg) }
func boldAmber(msg string) string { return colorize("1;33", msg) }
func dimGray(msg string) string   { return colorize("90", msg) }

func kvLine(k, v string) string {
	return fmt.Sprintf("  %-20s %s", k+":", v)
}

func renderQR(text string) (string, error) {
	code, err := qr.Encode(strings.TrimSpace(text), qr.L)
	if err != nil {
		return "", err
	}
	const quiet = 2
	total := code.Size + quiet*2
	isBlack := func(x, y int) bool {
		qx, qy := x-quiet, y-quiet
		if qx < 0 || qy < 0 || qx >= code.Size || qy >= code.Size {
			return false
		}
		return code.Black(qx, qy)
	}
	useColor := colorsEnabled()
	var b strings.Builder
	for y := 0; y < total; y += 2 {
		b.WriteString("  ")
		if useColor {
			b.WriteString("\033[30;47m")
		}
		for x := 0; x < total; x++ {
			top := isBlack(x, y)
			bot := y+1 < total && isBlack(x, y+1)
			switch {
			case top && bot:
				b.WriteRune('█')
			case top && !bot:
				b.WriteRune('▀')
			case !top && bot:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		if useColor {
			b.WriteString("\033[0m")
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func readPassword(w io.Writer, prompt string) (string, error) {
	if w != nil && prompt != "" {
		_, _ = fmt.Fprint(w, prompt)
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
					_, _ = fmt.Fprintln(w)
				}
			}()
		}
	}
	line, readErr := readLineUnbuffered(os.Stdin)
	if readErr != nil && line == "" {
		return "", readErr
	}
	return strings.TrimSpace(line), nil
}

func readLineUnbuffered(r io.Reader) (string, error) {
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

func hasFlag(args []string, names ...string) bool {
	for _, a := range args {
		for _, n := range names {
			if a == n {
				return true
			}
		}
	}
	return false
}

func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "--help" || arg == "help"
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func renderLines(lines ...string) {
	for _, line := range lines {
		_, _ = fmt.Fprintln(os.Stdout, line)
	}
}
