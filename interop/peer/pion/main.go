// Command pion runs one Pion peer connection that a Blood test controls over the standard streams.
//
// Each line is a command or a report. Session descriptions travel in one line, with "|" between their lines.
package main

import (
	"bufio"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// frameTime is the time between two frames of a track.
const frameTime = 20 * time.Millisecond

// peer is the connection with what the test asked for.
type peer struct {
	pc *webrtc.PeerConnection

	// output keeps lines whole and in order. While a description is made, held takes the lines that have to follow it.
	output  sync.Mutex
	holding bool
	held    []string

	// mtx guards the fields below.
	mtx     sync.Mutex
	packets int
	video   webrtc.SSRC
	sender  *webrtc.RTPSender
}

// say writes one report.
func (p *peer) say(format string, args ...any) {
	p.output.Lock()
	defer p.output.Unlock()
	line := fmt.Sprintf(format, args...)
	if p.holding {
		p.held = append(p.held, line)
		return
	}
	fmt.Println(line)
}

// hold keeps the reports back until release.
func (p *peer) hold() {
	p.output.Lock()
	defer p.output.Unlock()
	p.holding = true
}

// release writes a line and then the reports that waited for it.
func (p *peer) release(line string) {
	p.output.Lock()
	defer p.output.Unlock()
	fmt.Println(line)
	for _, held := range p.held {
		fmt.Println(held)
	}
	p.holding, p.held = false, nil
}

func main() {
	if err := run(); err != nil {
		fmt.Println("failed", err)
		os.Exit(1)
	}
}

// run serves commands until the input ends.
func run() error {
	// A TURN server tells its port before anything else.
	if len(os.Args) > 1 && os.Args[1] == "turn" {
		stop, err := serveTurn()
		if err != nil {
			return err
		}
		defer stop()
	}

	p, err := newPeer()
	if err != nil {
		return err
	}
	defer p.pc.Close()
	lines := bufio.NewScanner(os.Stdin)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		name, rest, _ := strings.Cut(lines.Text(), " ")
		if err := p.obey(name, rest); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return lines.Err()
}

// newPeer returns a connection on the loopback.
func newPeer() (*peer, error) {
	settings := webrtc.SettingEngine{}
	settings.SetIncludeLoopbackCandidate(true)
	settings.SetInterfaceFilter(func(name string) bool { return name == "lo" || name == "lo0" })
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings), withDefaults()).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return nil, err
	}
	p := &peer{pc: pc}
	pc.OnICECandidate(p.onCandidate)
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) { p.say("state %s", s) })
	pc.OnDataChannel(func(c *webrtc.DataChannel) {
		p.say("announced %s", c.Label())
		p.echo(c)
	})
	pc.OnTrack(p.onTrack)
	return p, nil
}

// withDefaults registers the default codecs and interceptors.
func withDefaults() func(*webrtc.API) {
	engine, chain := &webrtc.MediaEngine{}, newRegistry()
	if err := engine.RegisterDefaultCodecs(); err != nil {
		panic(err)
	}
	if err := webrtc.RegisterDefaultInterceptors(engine, chain); err != nil {
		panic(err)
	}
	return func(api *webrtc.API) {
		webrtc.WithMediaEngine(engine)(api)
		webrtc.WithInterceptorRegistry(chain)(api)
	}
}

// onCandidate reports a local candidate with the name of its session and its section.
func (p *peer) onCandidate(c *webrtc.ICECandidate) {
	if c == nil {
		p.say("gathered")
		return
	}
	made := c.ToJSON()
	ufrag, mid := "-", "-"
	if made.UsernameFragment != nil && *made.UsernameFragment != "" {
		ufrag = *made.UsernameFragment
	}
	if made.SDPMid != nil && *made.SDPMid != "" {
		mid = *made.SDPMid
	}
	p.say("candidate %s %s %s", ufrag, mid, made.Candidate)
}

// echo returns every message of a channel.
func (p *peer) echo(c *webrtc.DataChannel) {
	c.OnOpen(func() { p.say("open %s", c.Label()) })
	c.OnClose(func() { p.say("ended %s", c.Label()) })
	c.OnMessage(func(m webrtc.DataChannelMessage) {
		var err error
		if m.IsString {
			err = c.SendText(string(m.Data))
		} else {
			err = c.Send(m.Data)
		}
		if err != nil {
			p.say("lost %s", c.Label())
		}
	})
}

// onTrack counts the packets of an incoming track.
func (p *peer) onTrack(t *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
	p.say("track %s %s %s", t.Kind(), t.ID(), t.StreamID())
	p.mtx.Lock()
	p.video = t.SSRC()
	p.mtx.Unlock()
	for {
		if _, _, err := t.ReadRTP(); err != nil {
			return
		}
		p.mtx.Lock()
		p.packets++
		p.mtx.Unlock()
	}
}

// obey carries out one command.
func (p *peer) obey(name, rest string) error {
	switch name {
	case "offer":
		return p.describe("offer", func() (webrtc.SessionDescription, error) {
			return p.pc.CreateOffer(&webrtc.OfferOptions{ICERestart: rest == "restart"})
		})
	case "remote-offer":
		if err := p.accept(webrtc.SDPTypeOffer, rest); err != nil {
			return err
		}
		return p.describe("answer", func() (webrtc.SessionDescription, error) { return p.pc.CreateAnswer(nil) })
	case "remote-answer":
		return p.accept(webrtc.SDPTypeAnswer, rest)
	case "candidate":
		words := strings.SplitN(rest, " ", 3)
		return p.pc.AddICECandidate(webrtc.ICECandidateInit{Candidate: words[2], SDPMid: &words[1], UsernameFragment: &words[0]})
	case "channel":
		c, err := p.pc.CreateDataChannel(rest, nil)
		if err == nil {
			p.echo(c)
		}
		return err
	case "track":
		return p.addTrack(rest)
	case "untrack":
		return p.pc.RemoveTrack(p.sender)
	case "pli":
		p.mtx.Lock()
		defer p.mtx.Unlock()
		return p.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(p.video)}})
	case "count":
		p.mtx.Lock()
		defer p.mtx.Unlock()
		p.say("count %d", p.packets)
		p.packets = 0
	case "stats":
		p.say("stats %s", strings.Join(kinds(p.pc.GetStats()), " "))
	case "close":
		err := p.pc.GracefulClose()
		p.say("closed")
		return err
	default:
		return fmt.Errorf("unknown command")
	}
	return nil
}

// describe applies a new local description and reports it before any of its candidates.
func (p *peer) describe(name string, create func() (webrtc.SessionDescription, error)) error {
	d, err := create()
	if err != nil {
		return err
	}
	p.hold()
	if err := p.pc.SetLocalDescription(d); err != nil {
		return err
	}
	p.release(name + " " + strings.ReplaceAll(d.SDP, "\r\n", "|"))
	return nil
}

// accept applies a description of Blood.
func (p *peer) accept(kind webrtc.SDPType, text string) error {
	return p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: kind, SDP: strings.ReplaceAll(text, "|", "\r\n")})
}

// addTrack sends small frames until the connection ends, and reports requests for a key frame.
func (p *peer) addTrack(id string) error {
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8}, id, "pion")
	if err != nil {
		return err
	}
	sender, err := p.pc.AddTrack(track)
	if err != nil {
		return err
	}
	p.sender = sender
	go func() {
		for {
			packets, _, err := sender.ReadRTCP()
			if err != nil {
				return
			}
			if slices.ContainsFunc(packets, func(r rtcp.Packet) bool { _, ok := r.(*rtcp.PictureLossIndication); return ok }) {
				p.say("wanted %s", id)
			}
		}
	}()
	go func() {
		for range time.Tick(frameTime) {
			if track.WriteSample(media.Sample{Data: []byte{0x10, 1, 2, 3}, Duration: frameTime}) != nil {
				return
			}
		}
	}()
	return nil
}

// kinds lists the types of a report.
func kinds(report webrtc.StatsReport) []string {
	var found []string
	for _, s := range report {
		switch s := s.(type) {
		case webrtc.ICECandidatePairStats:
			if s.State == webrtc.StatsICECandidatePairStateSucceeded && s.Nominated {
				found = append(found, "pair")
			}
		case webrtc.DataChannelStats:
			found = append(found, fmt.Sprintf("channel:%s:%d:%d", s.Label, s.MessagesReceived, s.MessagesSent))
		}
	}
	slices.Sort(found)
	return found
}
