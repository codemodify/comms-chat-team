// Package prompt asks the person at the command line: a secret not shown
// as it is typed, or a line. From a terminal it writes the question to
// standard error; from a pipe (a script) it reads a line each time.
package prompt

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"goframework.io/terminal"
)

var (
	lock  sync.Mutex
	piped *bufio.Reader // standard input when it is not a terminal, read a line at a time
)

// Secret asks for a secret: a password, not shown as it is typed.
func Secret(question string) (string, error) {
	lock.Lock()
	defer lock.Unlock()
	if !terminal.IsTerminal(os.Stdin) {
		return pipedLine()
	}
	fmt.Fprint(os.Stderr, question)
	secret, err := terminal.ReadPassword(os.Stdin)
	fmt.Fprintln(os.Stderr)
	return string(secret), err
}

// NewSecret asks for a new secret twice, and that both are the same.
func NewSecret(question string) (string, error) {
	first, err := Secret(question)
	if err != nil {
		return "", err
	}
	if !terminal.IsTerminal(os.Stdin) {
		return first, nil
	}
	again, err := Secret("Again: ")
	if err != nil {
		return "", err
	}
	if first != again {
		return "", errors.New("the two were not the same")
	}
	return first, nil
}

// Line asks for a line, shown as it is typed.
func Line(question string) (string, error) {
	lock.Lock()
	defer lock.Unlock()
	if terminal.IsTerminal(os.Stdin) {
		fmt.Fprint(os.Stderr, question)
	}
	return pipedLine()
}

func pipedLine() (string, error) {
	if piped == nil {
		piped = bufio.NewReader(os.Stdin)
	}
	line, err := piped.ReadString('\n')
	if errors.Is(err, io.EOF) && line != "" {
		err = nil
	}
	return strings.TrimRight(line, "\r\n"), err
}
