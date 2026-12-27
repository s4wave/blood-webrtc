// Package ice tests the Blood ICE agent against the agent and the TURN server of Pion.
package ice

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/turn/v5"
)

// limit bounds each step of a test.
const limit = 20 * time.Second

// peerPath is the compiled Blood peer.
var peerPath string

// TestMain compiles the Blood peer once.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "blood-ice")
	if err != nil {
		panic(err)
	}
	peerPath = filepath.Join(dir, "peer")
	build := exec.Command("blood", "build", "ice_interop.main", "-o", peerPath)
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "blood build: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// bloodPeer is a running Blood agent.
type bloodPeer struct {
	t     *testing.T
	in    io.WriteCloser
	lines chan string
	// ufrag and pwd are the credentials of its current session.
	ufrag, pwd string
}

// startBlood runs the Blood peer with some options and reads its credentials.
func startBlood(t *testing.T, options ...string) *bloodPeer {
	t.Helper()
	cmd := exec.Command(peerPath, options...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &bloodPeer{t: t, in: in, lines: make(chan string, 1024)}
	go func() {
		defer close(p.lines)
		for scanner := bufio.NewScanner(out); scanner.Scan(); {
			p.lines <- scanner.Text()
		}
	}()
	t.Cleanup(func() {
		// The peer has to end by itself after its input.
		_ = in.Close()
		for range p.lines {
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("the Blood peer failed: %v", err)
		}
	})
	p.readCredentials()
	return p
}

// tell sends one command.
func (p *bloodPeer) tell(format string, args ...any) {
	if _, err := fmt.Fprintf(p.in, format+"\n", args...); err != nil {
		p.t.Error(err)
	}
}

// next returns the rest of the next line that starts with a word and passes the lines before it to a function.
func (p *bloodPeer) next(word string, other func(string)) string {
	p.t.Helper()
	timeout := time.After(limit)
	for {
		select {
		case line, ok := <-p.lines:
			if !ok {
				p.t.Fatalf("the Blood peer ended before %q", word)
			}
			if line == word || strings.HasPrefix(line, word+" ") {
				return strings.TrimPrefix(strings.TrimPrefix(line, word), " ")
			}
			if other != nil {
				other(line)
			}
		case <-timeout:
			p.t.Fatalf("the Blood peer did not say %q", word)
		}
	}
}

// readCredentials waits for the credentials of a session.
func (p *bloodPeer) readCredentials() {
	p.t.Helper()
	if _, err := fmt.Sscan(p.next("credentials", nil), &p.ufrag, &p.pwd); err != nil {
		p.t.Fatal(err)
	}
}

// session is a Pion agent that is connected to a Blood agent.
type session struct {
	blood *bloodPeer
	agent *ice.Agent
	conn  *ice.Conn
	// controls says that Pion has the controlling role.
	controls bool
	// selected receives a value whenever Pion selects a pair.
	selected chan struct{}
	// isSilent keeps the candidates of the Blood agent from Pion.
	isSilent bool
}

// connect joins a Blood peer and a Pion agent.
func connect(t *testing.T, controls bool, config ice.AgentConfig, options ...string) *session {
	t.Helper()
	s := newSession(t, controls, config, options...)
	s.connect()
	return s
}

// newSession starts a Blood peer and a Pion agent that do not know each other yet.
func newSession(t *testing.T, controls bool, config ice.AgentConfig, options ...string) *session {
	t.Helper()
	config.IncludeLoopback = true
	if config.IPFilter == nil {
		config.IPFilter = func(ip net.IP) bool { return ip.IsLoopback() }
	}
	if config.MulticastDNSMode == 0 {
		config.MulticastDNSMode = ice.MulticastDNSModeDisabled
	}
	agent, err := ice.NewAgent(&config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })
	s := &session{blood: startBlood(t, options...), agent: agent, controls: controls, selected: make(chan struct{}, 64)}
	if err := agent.OnCandidate(func(c ice.Candidate) {
		if c != nil {
			t.Log("Pion offers", c.Marshal())
			s.blood.tell("candidate %s", c.Marshal())
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := agent.OnSelectedCandidatePairChange(func(ice.Candidate, ice.Candidate) { s.selected <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	return s
}

// connect starts the checks on both sides and waits until both have a pair.
func (s *session) connect() {
	t := s.blood.t
	t.Helper()
	s.startBlood()

	// Dial and Accept return after the first pair works, so the candidates have to flow at the same time.
	connected := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	go func() {
		var err error
		if s.controls {
			s.conn, err = s.agent.Dial(ctx, s.blood.ufrag, s.blood.pwd)
		} else {
			s.conn, err = s.agent.Accept(ctx, s.blood.ufrag, s.blood.pwd)
		}
		connected <- err
	}()
	s.gather()
	t.Log("Blood selected", s.blood.next("selected", s.signal))
	if err := <-connected; err != nil {
		t.Fatal(err)
	}
}

// startBlood gives the Blood agent its role and the credentials of the Pion agent.
func (s *session) startBlood() {
	s.blood.t.Helper()
	ufrag, pwd, err := s.agent.GetLocalUserCredentials()
	if err != nil {
		s.blood.t.Fatal(err)
	}
	role := "controlling"
	if s.controls {
		role = "controlled"
	}
	s.blood.tell("start %s %s %s", role, ufrag, pwd)
}

// gather makes the Pion agent send its candidates and takes those of the Blood agent.
func (s *session) gather() {
	s.blood.t.Helper()
	if err := s.agent.GatherCandidates(); err != nil {
		s.blood.t.Fatal(err)
	}
	s.blood.next("gathered", s.signal)
}

// signal passes a candidate of the Blood agent to the Pion agent.
func (s *session) signal(line string) {
	text, ok := strings.CutPrefix(line, "candidate ")
	if !ok {
		return
	}
	s.blood.t.Log("Blood offers", text)
	if s.isSilent {
		return
	}
	candidate, err := ice.UnmarshalCandidate(text)
	if err != nil {
		s.blood.t.Fatalf("Pion refused %q: %v", text, err)
	}
	if err := s.agent.AddRemoteCandidate(candidate); err != nil {
		s.blood.t.Fatal(err)
	}
}

// echo sends datagrams of many sizes, which the Blood peer has to return unchanged.
func (s *session) echo() {
	s.blood.t.Helper()
	buffer := make([]byte, 2048)
	for size := 1; size <= 1200; size += 11 {
		sent := bytes.Repeat([]byte{byte(size)}, size)
		if _, err := s.conn.Write(sent); err != nil {
			s.blood.t.Fatal(err)
		}
		if err := s.conn.SetReadDeadline(time.Now().Add(limit)); err != nil {
			s.blood.t.Fatal(err)
		}
		n, err := s.conn.Read(buffer)
		if err != nil {
			s.blood.t.Fatalf("no echo of %d bytes: %v", size, err)
		}
		if !bytes.Equal(buffer[:n], sent) {
			s.blood.t.Fatalf("the echo of %d bytes has changed", size)
		}
	}
}

// restart gives both agents a new session.
func (s *session) restart() {
	t := s.blood.t
	t.Helper()
	for len(s.selected) > 0 {
		<-s.selected
	}
	s.blood.tell("restart")
	s.blood.readCredentials()
	if err := s.agent.Restart("", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.agent.SetRemoteCredentials(s.blood.ufrag, s.blood.pwd); err != nil {
		t.Fatal(err)
	}
	s.startBlood()
	s.gather()
	t.Log("Blood selected after the restart", s.blood.next("selected", s.signal))

	// Pion cannot send before it has a pair of its own.
	select {
	case <-s.selected:
	case <-time.After(limit):
		t.Fatal("Pion selected no pair after the restart")
	}
}

// udp restricts Pion to UDP over IPv4.
func udp() ice.AgentConfig {
	return ice.AgentConfig{NetworkTypes: []ice.NetworkType{ice.NetworkTypeUDP4}}
}

// roles runs a test with Pion in each role.
func roles(t *testing.T, run func(t *testing.T, controls bool)) {
	t.Run("PionControls", func(t *testing.T) { run(t, true) })
	t.Run("BloodControls", func(t *testing.T) { run(t, false) })
}

// TestUDP connects over host candidates, before and after a restart.
func TestUDP(t *testing.T) {
	roles(t, func(t *testing.T, controls bool) {
		s := connect(t, controls, udp(), "udp")
		s.echo()
		s.restart()
		s.echo()
	})
}

// TestAggressive connects a Blood agent that nominates with every check.
func TestAggressive(t *testing.T) {
	connect(t, false, udp(), "udp", "aggressive").echo()
}

// TestTCP connects over TCP, where Pion both listens and dials.
func TestTCP(t *testing.T) {
	roles(t, func(t *testing.T, controls bool) {
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		mux := ice.NewTCPMuxDefault(ice.TCPMuxParams{Listener: listener, ReadBufferSize: 20})
		t.Cleanup(func() { _ = mux.Close() })
		s := connect(t, controls, ice.AgentConfig{NetworkTypes: []ice.NetworkType{ice.NetworkTypeTCP4}, TCPMux: mux}, "tcp")
		s.echo()
	})
}

// TestTCPDirections connects over TCP with only one side that listens.
func TestTCPDirections(t *testing.T) {
	t.Run("PionDials", func(t *testing.T) {
		connect(t, true, ice.AgentConfig{NetworkTypes: []ice.NetworkType{ice.NetworkTypeTCP4}}, "tcp").echo()
	})
	t.Run("BloodDials", func(t *testing.T) {
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		mux := ice.NewTCPMuxDefault(ice.TCPMuxParams{Listener: listener, ReadBufferSize: 20})
		t.Cleanup(func() { _ = mux.Close() })
		config := ice.AgentConfig{NetworkTypes: []ice.NetworkType{ice.NetworkTypeTCP4}, TCPMux: mux, DisableActiveTCP: true}
		connect(t, true, config, "tcp").echo()
	})
}

// TestMulticastDNS hides the address of the Pion agent behind a .local name. Pion hears no candidate of the Blood agent and so
// cannot reach it first, which leaves the name as the only way to a connection.
func TestMulticastDNS(t *testing.T) {
	config := udp()
	config.MulticastDNSMode = ice.MulticastDNSModeQueryAndGather
	config.IPFilter = func(ip net.IP) bool { return !ip.IsLoopback() }
	s := newSession(t, false, config, "lan")
	s.isSilent = true
	s.connect()
	s.echo()
}

// TestRelay lets the Blood agent reach Pion only through the TURN server of Pion.
func TestRelay(t *testing.T) {
	for _, transport := range []string{"udp", "tcp"} {
		t.Run(transport, func(t *testing.T) {
			roles(t, func(t *testing.T, controls bool) {
				server := startTURN(t)
				s := connect(t, controls, udp(), "udp", "relay", "stun="+server, "turn-"+transport+"="+server)
				s.echo()
				s.restart()
				s.echo()
			})
		})
	}
}

// startTURN runs the TURN server of Pion on UDP and TCP and returns its address.
func startTURN(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	packets, err := net.ListenPacket("udp4", address)
	if err != nil {
		t.Fatal(err)
	}
	relay := &turn.RelayAddressGeneratorStatic{RelayAddress: net.IPv4(127, 0, 0, 1), Address: "127.0.0.1"}
	server, err := turn.NewServer(turn.ServerConfig{
		Realm: "blood",
		AuthHandler: func(ra *turn.RequestAttributes) (string, []byte, bool) {
			return ra.Username, turn.GenerateAuthKey(ra.Username, ra.Realm, "secret"), ra.Username == "user"
		},
		PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: packets, RelayAddressGenerator: relay}},
		ListenerConfigs:   []turn.ListenerConfig{{Listener: listener, RelayAddressGenerator: relay}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return address
}
