package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pion/dtls/v3"
	"github.com/pion/dtls/v3/pkg/crypto/selfsign"
	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/sctp"
	"github.com/pion/srtp/v3"
)

// wire is an ICE connection that carries DTLS and media, which the first byte tells apart as in RFC 7983.
type wire struct {
	net.Conn
	// media receives the RTP and RTCP packets.
	media chan []byte
}

// ReadFrom returns the next DTLS datagram and hands media over on the way.
func (w *wire) ReadFrom(p []byte) (int, net.Addr, error) {
	for {
		n, err := w.Read(p)
		if err != nil || n == 0 {
			return n, w.RemoteAddr(), err
		}
		if p[0] < 128 || p[0] > 191 {
			return n, w.RemoteAddr(), nil
		}
		w.media <- append([]byte(nil), p[:n]...)
	}
}

// WriteTo sends a datagram to the peer, whose address ICE chooses.
func (w *wire) WriteTo(p []byte, _ net.Addr) (int, error) {
	return w.Write(p)
}

// signal is what signaling tells about the other side.
type signal struct {
	fingerprint, ufrag, password, candidate string
}

// newAgent returns an ICE agent with its only candidate, which is on the loopback.
func newAgent() (*ice.Agent, ice.Candidate, error) {
	agent, err := ice.NewAgent(&ice.AgentConfig{
		NetworkTypes:     []ice.NetworkType{ice.NetworkTypeUDP4},
		CandidateTypes:   []ice.CandidateType{ice.CandidateTypeHost},
		IncludeLoopback:  true,
		IPFilter:         func(ip net.IP) bool { return ip.IsLoopback() },
		MulticastDNSMode: ice.MulticastDNSModeDisabled,
	})
	if err != nil {
		return nil, nil, err
	}
	candidates := make(chan ice.Candidate, 16)
	if err := agent.OnCandidate(func(c ice.Candidate) { candidates <- c }); err != nil {
		return nil, nil, err
	}
	if err := agent.GatherCandidates(); err != nil {
		return nil, nil, err
	}
	first := <-candidates
	if first == nil {
		return nil, nil, errors.New("no address on the loopback")
	}
	return agent, first, nil
}

// connectICE finds a path to the other side.
func connectICE(agent *ice.Agent, other signal, controls bool) (*ice.Conn, error) {
	candidate, err := ice.UnmarshalCandidate(other.candidate)
	if err != nil {
		return nil, err
	}
	if err := agent.AddRemoteCandidate(candidate); err != nil {
		return nil, err
	}
	if controls {
		return agent.Dial(context.Background(), other.ufrag, other.password)
	}
	return agent.Accept(context.Background(), other.ufrag, other.password)
}

// fingerprint returns the SHA-256 fingerprint of a certificate as signaling writes it.
func fingerprint(certificate []byte) string {
	digest := sha256.Sum256(certificate)
	parts := make([]string, len(digest))
	for i, b := range digest {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// runPeer connects to the other side, prints what signaling needs first, and ends when its input closes.
func runPeer(role, profile string, other signal) error {
	// Nobody may leave this process behind.
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}()
	number, err := strconv.ParseUint(profile, 10, 16)
	if err != nil {
		return err
	}
	certificate, err := selfsign.GenerateSelfSigned()
	if err != nil {
		return err
	}
	agent, candidate, err := newAgent()
	if err != nil {
		return err
	}
	ufrag, password, err := agent.GetLocalUserCredentials()
	if err != nil {
		return err
	}
	fmt.Println(ufrag, password, fingerprint(certificate.Certificate[0]), candidate.Marshal())
	path, err := connectICE(agent, other, role == "client")
	if err != nil {
		return err
	}

	// Connect and check the certificate that signaling named.
	w := &wire{Conn: path, media: make(chan []byte, 256)}
	config := &dtls.Config{
		Certificates:           []tls.Certificate{certificate},
		ClientAuth:             dtls.RequireAnyClientCert,
		ExtendedMasterSecret:   dtls.RequireExtendedMasterSecret,
		InsecureSkipVerify:     true,
		SRTPProtectionProfiles: []dtls.SRTPProtectionProfile{dtls.SRTPProtectionProfile(number)},
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 || fingerprint(raw[0]) != other.fingerprint {
				return errors.New("the peer has another certificate")
			}
			return nil
		},
	}
	connect := dtls.Server
	if role == "client" {
		connect = dtls.Client
	}
	conn, err := connect(w, w.RemoteAddr(), config)
	if err != nil {
		return err
	}
	if err := conn.Handshake(); err != nil {
		return err
	}
	if err := serveMedia(conn, w, srtp.ProtectionProfile(number), role == "client"); err != nil {
		return err
	}

	// Both sides open the association, as WebRTC does. The tests drop packets, so repetitions wait at most a second.
	association, err := sctp.Client(sctp.Config{NetConn: conn, LoggerFactory: logging.NewDefaultLoggerFactory(), RTOMax: 1000})
	if err != nil {
		return err
	}
	p := &peer{association: association, counts: map[string]int{}, client: role == "client"}
	err = p.accept()
	time.Sleep(time.Second)
	return err
}

// serveMedia answers every media packet with a copy from another source, sealed with this side's key.
func serveMedia(conn *dtls.Conn, w *wire, profile srtp.ProtectionProfile, client bool) error {
	state, ok := conn.ConnectionState()
	if !ok {
		return errors.New("no connection state")
	}
	if selected, ok := conn.SelectedSRTPProtectionProfile(); !ok || srtp.ProtectionProfile(selected) != profile {
		return errors.New("no agreement on the profile")
	}
	config := &srtp.Config{Profile: profile}
	if err := config.ExtractSessionKeysFromDTLS(&state, client); err != nil {
		return err
	}
	local, err := srtp.CreateContext(config.Keys.LocalMasterKey, config.Keys.LocalMasterSalt, profile)
	if err != nil {
		return err
	}
	replay := []srtp.ContextOption{srtp.SRTPReplayProtection(64), srtp.SRTCPReplayProtection(64)}
	peer, err := srtp.CreateContext(config.Keys.RemoteMasterKey, config.Keys.RemoteMasterSalt, profile, replay...)
	if err != nil {
		return err
	}
	go func() {
		for packet := range w.media {
			answer, err := answerMedia(local, peer, packet)
			if err != nil {
				fmt.Fprintln(os.Stderr, "media:", err)
				continue
			}
			_, _ = w.Write(answer)
		}
	}()
	return nil
}

// answerMedia opens a packet, changes the lowest byte of its source and seals it again.
func answerMedia(local, peer *srtp.Context, packet []byte) ([]byte, error) {
	if len(packet) > 1 && packet[1] >= 192 && packet[1] <= 223 {
		plain, err := peer.DecryptRTCP(nil, packet, nil)
		if err != nil {
			return nil, err
		}
		plain[7]++
		return local.EncryptRTCP(nil, plain, nil)
	}
	plain, err := peer.DecryptRTP(nil, packet, nil)
	if err != nil {
		return nil, err
	}
	plain[11]++
	return local.EncryptRTP(nil, plain, nil)
}
