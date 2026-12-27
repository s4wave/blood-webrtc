package media

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
)

// description is a session description of Blood.
type description struct {
	parsed sdp.SessionDescription
}

// section is one media section.
type section struct {
	media *sdp.MediaDescription
	mid   string
}

// newConnection returns a Pion connection with the default codecs.
func newConnection(t *testing.T) *webrtc.PeerConnection {
	t.Helper()
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	return pc
}

// parse reads a description that Blood wrote.
func parse(t *testing.T, results []result) description {
	t.Helper()
	if len(results) != 1 || results[0].kind != 'd' {
		t.Fatalf("Blood described nothing: %v", results)
	}
	var d description
	if err := d.parsed.Unmarshal(results[0].body); err != nil {
		t.Fatalf("Pion refuses the description: %v\n%s", err, results[0].body)
	}
	return d
}

// withTransport adds the attributes of ICE and DTLS, which the pipeline leaves to the connection.
func (d description) withTransport(t *testing.T, setup string) string {
	t.Helper()
	group := "BUNDLE"
	for _, m := range d.parsed.MediaDescriptions {
		mid, _ := m.Attribute("mid")
		group += " " + mid
		m.WithICECredentials("someufrag", "somepasswordthatislongenough")
		m.WithValueAttribute("setup", setup)
		m.WithPropertyAttribute("rtcp-mux")
		m.WithFingerprint("sha-256", strings.TrimSuffix(strings.Repeat("AB:", 32), ":"))
	}
	d.parsed.WithValueAttribute("group", group)
	data, err := d.parsed.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// section returns the first section of a kind.
func (d description) section(t *testing.T, kind string) section {
	t.Helper()
	for _, m := range d.parsed.MediaDescriptions {
		if m.MediaName.Media == kind {
			mid, _ := m.Attribute("mid")
			return section{m, mid}
		}
	}
	t.Fatalf("no %s section", kind)
	return section{}
}

// extension returns the identifier of a header extension.
func (s section) extension(t *testing.T, uri string) uint8 {
	t.Helper()
	for _, a := range s.media.Attributes {
		if id, name, ok := strings.Cut(a.Value, " "); ok && a.Key == "extmap" && name == uri {
			number, err := strconv.ParseUint(id, 10, 8)
			if err != nil {
				t.Fatal(err)
			}
			return uint8(number)
		}
	}
	t.Fatalf("no extension %s", uri)
	return 0
}

// offerFromBlood lets Pion answer an offer of Blood and returns the answer.
func offerFromBlood(t *testing.T, blood *peer, pc *webrtc.PeerConnection) description {
	t.Helper()
	offer := parse(t, blood.do('o', nil)).withTransport(t, "actpass")
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: offer}); err != nil {
		t.Fatalf("Pion refuses the offer: %v\n%s", err, offer)
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetLocalDescription(answer); err != nil {
		t.Fatal(err)
	}
	blood.do('n', []byte(answer.SDP))
	return parse(t, []result{{'d', []byte(answer.SDP)}})
}

// answerFromBlood lets Blood answer an offer of Pion and returns both.
func answerFromBlood(t *testing.T, blood *peer, pc *webrtc.PeerConnection) (offer, answer description) {
	t.Helper()
	own, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetLocalDescription(own); err != nil {
		t.Fatal(err)
	}
	answer = parse(t, blood.do('d', []byte(own.SDP)))
	text := answer.withTransport(t, "active")
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: text}); err != nil {
		t.Fatalf("Pion refuses the answer: %v\n%s", err, text)
	}
	return parse(t, []result{{'d', []byte(own.SDP)}}), answer
}

// values returns the sorted values of an attribute.
func (s section) values(key string) []string {
	var found []string
	for _, a := range s.media.Attributes {
		if a.Key == key {
			found = append(found, a.Value)
		}
	}
	slices.Sort(found)
	return found
}

func TestBloodAnswersPion(t *testing.T) {
	// Pion offers everything that it knows.
	pc := newConnection(t)
	for _, kind := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeAudio, webrtc.RTPCodecTypeVideo} {
		if _, err := pc.AddTransceiverFromKind(kind); err != nil {
			t.Fatal(err)
		}
	}
	offer, answer := answerFromBlood(t, startPeer(t), pc)

	// Both libraries know the same codecs, so the answer accepts all of them in the same order.
	for _, kind := range []string{"audio", "video"} {
		theirs, ours := offer.section(t, kind), answer.section(t, kind)
		if _, ok := ours.media.Attribute("recvonly"); !ok {
			t.Errorf("Blood does not just receive %s", kind)
		}
		if !slices.Equal(theirs.media.MediaName.Formats, ours.media.MediaName.Formats) {
			t.Errorf("%s formats: Pion offers %v and Blood takes %v", kind, theirs.media.MediaName.Formats, ours.media.MediaName.Formats)
		}
		for _, key := range []string{"rtpmap", "fmtp", "rtcp-fb", "extmap"} {
			// Pion also offers to request retransmissions of retransmissions, which Blood never does.
			offered := slices.DeleteFunc(theirs.values(key), func(value string) bool {
				number, feedback, _ := strings.Cut(value, " ")
				return key == "rtcp-fb" && strings.HasPrefix(feedback, "nack") && slices.ContainsFunc(theirs.values("rtpmap"), func(format string) bool {
					return format == number+" rtx/90000"
				})
			})
			if !slices.Equal(offered, ours.values(key)) {
				t.Errorf("%s %s: Pion offers %q and Blood takes %q", kind, key, offered, ours.values(key))
			}
		}
	}
}

func TestPionAnswersBlood(t *testing.T) {
	// Pion takes the only codec that it prefers.
	blood := startPeer(t)
	blood.do('a', nil)
	pc := newConnection(t)
	answer := offerFromBlood(t, blood, pc).section(t, "video")
	if _, ok := answer.media.Attribute("recvonly"); !ok || len(answer.media.MediaName.Formats) != 24 {
		t.Errorf("Pion answers %v", answer.media.MediaName.Formats)
	}

	// Pion reads the stream numbers from the offer.
	remote := pc.RemoteDescription().SDP
	if !strings.Contains(remote, "a=ssrc-group:FID 200 300") {
		t.Errorf("the offer names no streams:\n%s", remote)
	}
	blood.do('b', nil)
	if results := blood.do('v', frame(1)); len(results) != 2 || results[0].kind != 'r' {
		t.Errorf("Blood sent %d results", len(results))
	}
}

func TestSimulcastLayers(t *testing.T) {
	// Blood offers three layers and Pion accepts them.
	blood := startPeer(t)
	blood.do('a', []byte("low;middle;high"))
	answer := offerFromBlood(t, blood, newConnection(t)).section(t, "video")
	if !slices.Equal(answer.values("rid"), []string{"high recv", "low recv", "middle recv"}) || !slices.Equal(answer.values("simulcast"), []string{"recv low;middle;high"}) {
		t.Errorf("Pion answers %q and %q", answer.values("rid"), answer.values("simulcast"))
	}

	// Pion offers two layers and Blood accepts them.
	pc := newConnection(t)
	codec := webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8}
	var sender *webrtc.RTPSender
	for _, rid := range []string{"a", "b"} {
		track, err := webrtc.NewTrackLocalStaticRTP(codec, "camera", "pion", webrtc.WithRTPStreamID(rid))
		if err != nil {
			t.Fatal(err)
		}
		if sender == nil {
			sender, err = pc.AddTrack(track)
		} else {
			err = sender.AddEncoding(track)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	_, reply := answerFromBlood(t, startPeer(t), pc)
	video := reply.section(t, "video")
	if !slices.Equal(video.values("rid"), []string{"a recv", "b recv"}) || !slices.Equal(video.values("simulcast"), []string{"recv a;b"}) {
		t.Errorf("Blood answers %q and %q", video.values("rid"), video.values("simulcast"))
	}
}
