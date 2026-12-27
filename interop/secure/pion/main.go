// Command pion is the other side of the interoperability tests: a WebRTC peer made of the Pion packages.
package main

import (
	"errors"
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run prints the golden vectors or serves one connection.
func run(args []string) error {
	if len(args) == 1 && args[0] == "vectors" {
		return printVectors()
	}
	if len(args) == 7 && args[0] == "peer" {
		return runPeer(args[1], args[2], signal{fingerprint: args[3], ufrag: args[4], password: args[5], candidate: args[6]})
	}
	return errors.New("usage: pion vectors | pion peer client|server PROFILE FINGERPRINT UFRAG PASSWORD CANDIDATE")
}
