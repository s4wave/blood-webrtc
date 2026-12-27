package main

import (
	"fmt"
	"os"
	"sync"

	"github.com/pion/datachannel"
	"github.com/pion/logging"
	"github.com/pion/sctp"
)

// ownMessages is the number of messages that this side sends on a channel of its own.
const ownMessages = 50

// peer serves the data channels of one association.
type peer struct {
	association *sctp.Association
	client      bool

	mu sync.Mutex
	// counts holds the number of messages by channel label.
	counts map[string]int
}

// config returns a configuration without values, which Accept fills in.
func config() *datachannel.Config {
	return &datachannel.Config{LoggerFactory: logging.NewDefaultLoggerFactory()}
}

// accept serves every channel that the other side opens until the association ends.
func (p *peer) accept() error {
	for {
		channel, err := datachannel.Accept(p.association, config())
		if err != nil {
			return nil
		}
		go p.serve(channel)
	}
}

// serve echoes the messages of a channel. The one with the label "control" takes commands instead.
func (p *peer) serve(channel *datachannel.DataChannel) {
	buffer := make([]byte, 262144)
	for {
		n, text, err := channel.ReadDataChannel(buffer)
		if err != nil {
			return
		}
		if channel.Config.Label != "control" {
			p.mu.Lock()
			p.counts[channel.Config.Label]++
			p.mu.Unlock()
			if _, err := channel.WriteDataChannel(buffer[:n], text); err != nil {
				fmt.Fprintln(os.Stderr, "echo:", err)
			}
			continue
		}
		answer := p.command(string(buffer[:n]))
		if _, err := channel.WriteDataChannel([]byte(answer), true); err != nil {
			fmt.Fprintln(os.Stderr, "control:", err)
		}
	}
}

// command runs "count LABEL", "open TYPE LIMIT" or "describe" for the control channel.
func (p *peer) command(line string) string {
	var label string
	if n, _ := fmt.Sscanf(line, "count %s", &label); n == 1 {
		p.mu.Lock()
		defer p.mu.Unlock()
		return fmt.Sprint(p.counts[label])
	}
	var kind uint8
	var limit uint32
	if n, _ := fmt.Sscanf(line, "open %d %d", &kind, &limit); n == 2 {
		if err := p.open(datachannel.ChannelType(kind), limit); err != nil {
			return err.Error()
		}
		return "opened"
	}
	return "unknown command"
}

// open opens a channel, sends numbered messages on it and closes it.
func (p *peer) open(kind datachannel.ChannelType, limit uint32) error {
	settings := config()
	settings.ChannelType, settings.ReliabilityParameter = kind, limit
	settings.Label, settings.Protocol, settings.Priority = "from pion", "numbers", 512
	id := uint16(101)
	if p.client {
		id = 100
	}
	channel, err := datachannel.Dial(p.association, id, settings)
	if err != nil {
		return err
	}
	for i := range ownMessages {
		if _, err := channel.WriteDataChannel([]byte{byte(i)}, false); err != nil {
			return err
		}
	}
	return channel.Close()
}
