// Package media runs the Blood media pipeline against the Pion packages.
package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"sort"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/nack"
	"github.com/pion/interceptor/pkg/report"
	"github.com/pion/interceptor/pkg/twcc"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
)

const (
	bloodSSRC       = 200
	bloodRepairSSRC = 300
	lossPercent     = 8
)

// exchange is one run of media between the two peers.
type exchange struct {
	t *testing.T
	// blood is the peer under test.
	blood *peer
	// chain holds the interceptors that Pion registers by default.
	chain interceptor.Interceptor
	// out holds what the chain sends, which it does on several goroutines.
	out chan datagram
	// media and repair read the two streams from Blood through the chain.
	media, repair, control *current
	// random decides which packets are lost.
	random *rand.Rand
	// recorder is the Pion counterpart of the transport feedback.
	recorder *twcc.Recorder
	// pionSSRC and pionRepairSSRC are the stream numbers in the answer of Pion.
	pionSSRC, pionRepairSSRC uint32
	// start is the first arrival, from which Blood counts the times in its feedback.
	start int64
	// twccID is the identifier of the transport wide sequence number.
	twccID uint8

	// atPion and atBlood hold the media by its extended number.
	atPion, atBlood map[uint16][]byte
	// lost, repairedAtPion, repairedAtBlood and feedbacks count events.
	lost, repairedAtPion, repairedAtBlood, feedbacks int
	// reports holds the reception reports about Pion, and senders the sender reports of Blood.
	reports []rtcp.ReceptionReport
	senders []*rtcp.SenderReport
}

// datagram is one packet from Pion.
type datagram struct {
	kind byte
	data []byte
}

// current turns packets that arrive into the pull interface of the interceptors.
type current struct {
	data   []byte
	reader interface {
		Read([]byte, interceptor.Attributes) (int, interceptor.Attributes, error)
	}
}

// pass hands one packet to the interceptors.
func (c *current) pass(t *testing.T, data []byte) {
	t.Helper()
	c.data = data
	if _, _, err := c.reader.Read(make([]byte, 1500), interceptor.Attributes{}); err != nil {
		t.Fatal(err)
	}
}

// read is the innermost reader.
func (c *current) read(b []byte, a interceptor.Attributes) (int, interceptor.Attributes, error) {
	return copy(b, c.data), a, nil
}

func TestLossyMediaBothWays(t *testing.T) {
	// The codecs and identifiers come from a real negotiation.
	blood := startPeer(t)
	blood.do('a', nil)
	pc := newConnection(t)
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8}, "camera", "pion")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pc.AddTrack(track); err != nil {
		t.Fatal(err)
	}
	answer := offerFromBlood(t, blood, pc)
	video := answer.section(t, "video")
	x := &exchange{
		t: t, blood: blood, out: make(chan datagram, 4096), random: rand.New(rand.NewSource(1)), recorder: twcc.NewRecorder(2),
		twccID: video.extension(t, "http://www.ietf.org/id/draft-holmer-rmcat-transport-wide-cc-extensions-01"),
		atPion: map[uint16][]byte{}, atBlood: map[uint16][]byte{},
	}
	if groups := video.values("ssrc-group"); len(groups) != 1 {
		t.Fatalf("Pion answers with groups %q", groups)
	} else if _, err := fmt.Sscanf(groups[0], "FID %d %d", &x.pionSSRC, &x.pionRepairSSRC); err != nil {
		t.Fatal(err)
	}
	x.chain = newChain(t)
	defer func() { _ = x.chain.Close() }()
	writer := x.bind()
	blood.do('b', nil)

	// Both sides send 30 frames per second for four seconds.
	payloader := &codecs.VP8Payloader{EnablePictureID: true}
	packetizer := rtp.NewPacketizer(1200, 96, x.pionSSRC, payloader, rtp.NewFixedSequencer(65500), 90000)
	sent := map[uint16][]byte{}
	var last uint16
	ticker := time.NewTicker(2 * time.Millisecond)
	defer ticker.Stop()
	for step := 0; step < 3000; step++ {
		<-ticker.C
		lossless := step > 2000
		if step%16 == 0 && step <= 2016 {
			x.take(blood.do('v', frame(step)), lossless)
			for _, p := range packetizer.Packetize(frame(step+7), 3000) {
				sent[p.SequenceNumber] = bytes.Clone(p.Payload)
				last = p.SequenceNumber
				if _, err := writer.Write(&p.Header, p.Payload, interceptor.Attributes{}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if step == 1000 {
			x.take(blood.do('k', nil), true)
		}
		x.forward(lossless)
		x.take(blood.do('t', nil), lossless)
	}
	x.check(sent, last)
}

// newChain builds the interceptors that a Pion connection has by default.
func newChain(t *testing.T) interceptor.Interceptor {
	t.Helper()
	registry := &interceptor.Registry{}
	add := func(f interceptor.Factory, err error) {
		if err != nil {
			t.Fatal(err)
		}
		registry.Add(f)
	}
	generator, err := nack.NewGeneratorInterceptor()
	add(generator, err)
	responder, err := nack.NewResponderInterceptor()
	add(responder, err)
	receiver, err := report.NewReceiverInterceptor()
	add(receiver, err)
	sender, err := report.NewSenderInterceptor()
	add(sender, err)
	numbers, err := twcc.NewHeaderExtensionInterceptor()
	add(numbers, err)
	feedback, err := twcc.NewSenderInterceptor()
	add(feedback, err)
	chain, err := registry.Build("")
	if err != nil {
		t.Fatal(err)
	}
	return chain
}

// bind starts the streams of both directions and returns the writer of the outgoing one.
func (x *exchange) bind() interceptor.RTPWriter {
	// Extensions and feedback are the negotiated ones.
	info := func(ssrc uint32, mimeType string, payloadType uint8) *interceptor.StreamInfo {
		return &interceptor.StreamInfo{
			SSRC: ssrc, PayloadType: payloadType, MimeType: mimeType, ClockRate: 90000,
			RTPHeaderExtensions: []interceptor.RTPHeaderExtension{{URI: "http://www.ietf.org/id/draft-holmer-rmcat-transport-wide-cc-extensions-01", ID: int(x.twccID)}},
			RTCPFeedback:        []interceptor.RTCPFeedback{{Type: "nack"}, {Type: "nack", Parameter: "pli"}, {Type: "transport-cc"}},
		}
	}
	x.media, x.repair, x.control = &current{}, &current{}, &current{}
	x.media.reader = x.chain.BindRemoteStream(info(bloodSSRC, webrtc.MimeTypeVP8, 96), interceptor.RTPReaderFunc(x.media.read))
	x.repair.reader = x.chain.BindRemoteStream(info(bloodRepairSSRC, webrtc.MimeTypeRTX, 97), interceptor.RTPReaderFunc(x.repair.read))
	x.control.reader = x.chain.BindRTCPReader(interceptor.RTCPReaderFunc(x.control.read))
	x.chain.BindRTCPWriter(interceptor.RTCPWriterFunc(func(packets []rtcp.Packet, _ interceptor.Attributes) (int, error) {
		data, err := rtcp.Marshal(packets)
		x.out <- datagram{'c', data}
		return len(data), err
	}))

	// Retransmissions use the stream that the answer names.
	local := info(x.pionSSRC, webrtc.MimeTypeVP8, 96)
	local.SSRCRetransmission, local.PayloadTypeRetransmission = x.pionRepairSSRC, 97
	return x.chain.BindLocalStream(local, interceptor.RTPWriterFunc(func(h *rtp.Header, payload []byte, _ interceptor.Attributes) (int, error) {
		data, err := (&rtp.Packet{Header: *h, Payload: payload}).Marshal()
		x.out <- datagram{'r', data}
		return len(data), err
	}))
}

// forward passes what the chain has sent to Blood, except for what gets lost.
func (x *exchange) forward(lossless bool) {
	for {
		select {
		case d := <-x.out:
			if !lossless && x.random.Intn(100) < lossPercent {
				x.lost++
				continue
			}
			results := x.blood.do(d.kind, d.data)
			if d.kind == 'r' {
				x.record(d.data)
			}
			x.take(results, lossless)
		default:
			return
		}
	}
}

// record notes the arrival at Blood in the recorder of Pion, at the time that Blood was told.
func (x *exchange) record(data []byte) {
	var h rtp.Header
	if _, err := h.Unmarshal(data); err != nil {
		x.t.Fatal(err)
	}
	if value := h.GetExtension(x.twccID); value != nil {
		if x.start == 0 {
			x.start = x.blood.now
		}
		x.recorder.Record(h.SSRC, binary.BigEndian.Uint16(value), (x.blood.now-x.start)/1000)
	}
}

// take passes what Blood has produced to Pion, except for what gets lost.
func (x *exchange) take(results []result, lossless bool) {
	for _, r := range results {
		if r.kind == 'm' {
			x.takeMedia(r.body)
			continue
		}
		if r.kind == 'c' {
			x.compare(r.body)
		}
		if r.kind == 'r' {
			checkRTP(x.t, r.body)
		}
		if !lossless && x.random.Intn(100) < lossPercent {
			x.lost++
			continue
		}
		if r.kind == 'c' {
			x.control.pass(x.t, r.body)
		} else {
			x.receive(r.body)
		}
	}
}

// takeMedia notes a packet from Pion that Blood delivered.
func (x *exchange) takeMedia(body []byte) {
	var p rtp.Packet
	if err := p.Unmarshal(body[3:]); err != nil {
		x.t.Fatal(err)
	}
	if p.SSRC != x.pionSSRC || p.PayloadType != 96 {
		x.t.Fatalf("Blood delivered stream %d with payload type %d", p.SSRC, p.PayloadType)
	}
	if body[2] == 1 {
		x.repairedAtBlood++
	}
	x.atBlood[p.SequenceNumber] = p.Payload
}

// receive passes a packet from Blood to the chain and undoes a retransmission the way that Pion does.
func (x *exchange) receive(data []byte) {
	var p rtp.Packet
	if err := p.Unmarshal(data); err != nil {
		x.t.Fatal(err)
	}
	switch p.SSRC {
	case bloodSSRC:
		x.media.pass(x.t, data)
		x.atPion[p.SequenceNumber] = p.Payload
	case bloodRepairSSRC:
		x.repair.pass(x.t, data)
		if p.PayloadType != 97 {
			x.t.Fatalf("retransmission with payload type %d", p.PayloadType)
		}
		x.repairedAtPion++
		x.atPion[binary.BigEndian.Uint16(p.Payload)] = p.Payload[2:]
	default:
		x.t.Fatalf("unknown stream %d", p.SSRC)
	}
}

// compare checks a control datagram of Blood byte for byte.
func (x *exchange) compare(data []byte) {
	packets, err := rtcp.Unmarshal(data)
	if err != nil {
		x.t.Fatalf("Pion refuses %x: %v", data, err)
	}
	again, err := rtcp.Marshal(packets)
	if err != nil || !bytes.Equal(again, data) {
		x.t.Fatalf("Pion writes %x and Blood %x: %v", again, data, err)
	}
	for _, p := range packets {
		switch p := p.(type) {
		case *rtcp.TransportLayerCC:
			// The recorder of Pion saw the same packets at the same times.
			x.feedbacks++
			expected, err := rtcp.Marshal(x.recorder.BuildFeedbackPacket())
			if err != nil || !bytes.Equal(expected, data) {
				x.t.Fatalf("feedback differs: Pion %x and Blood %x: %v", expected, data, err)
			}
		case *rtcp.ReceiverReport:
			x.reports = append(x.reports, p.Reports...)
		case *rtcp.SenderReport:
			x.senders = append(x.senders, p)
			x.reports = append(x.reports, p.Reports...)
		}
	}
}

// check compares what both sides sent and received.
func (x *exchange) check(sent map[uint16][]byte, last uint16) {
	x.t.Logf("lost %d datagrams, repaired %d at Pion and %d at Blood, compared %d feedback packets", x.lost, x.repairedAtPion, x.repairedAtBlood, x.feedbacks)
	if x.lost < 50 || x.repairedAtPion < 10 || x.repairedAtBlood < 10 || x.feedbacks < 20 {
		x.t.Fatal("the link was too kind to prove anything")
	}

	// Blood has every packet of Pion, whole.
	for number, payload := range sent {
		if !bytes.Equal(x.atBlood[number], payload) {
			x.t.Errorf("Blood lacks packet %d", number)
		}
	}

	// Pion has every packet of Blood without a gap over the wrap, and the frames are whole.
	var numbers []int
	for number := range x.atPion {
		numbers = append(numbers, int(int16(number-65500)))
	}
	sort.Ints(numbers)
	var frames [][]byte
	var data []byte
	for i, number := range numbers {
		if number != i {
			x.t.Fatalf("Pion lacks packet %d", uint16(65500+i))
		}
		var vp8 codecs.VP8Packet
		payload, err := vp8.Unmarshal(x.atPion[uint16(65500+i)])
		if err != nil {
			x.t.Fatal(err)
		}
		if vp8.S == 1 && len(data) > 0 {
			frames = append(frames, data)
			data = nil
		}
		data = append(data, payload...)
	}
	frames = append(frames, data)
	if len(frames) != 127 {
		x.t.Fatalf("Pion got %d frames", len(frames))
	}
	for i, f := range frames {
		if !bytes.Equal(f, frame(i*16)) {
			x.t.Fatalf("frame %d differs", i)
		}
	}
	x.checkReports(last)
}

// checkReports checks that the reports describe the exchange.
func (x *exchange) checkReports(last uint16) {
	// The last report on Pion covers everything and refers to a sender report.
	var final rtcp.ReceptionReport
	for _, r := range x.reports {
		if r.SSRC == x.pionSSRC {
			final = r
		}
	}
	if uint16(final.LastSequenceNumber) != last || final.LastSequenceNumber>>16 != 1 || final.TotalLost == 0 {
		x.t.Errorf("reception report %+v does not end at %d after one wrap", final, last)
	}
	if final.LastSenderReport == 0 || final.Delay == 0 || final.Delay > 2*65536 {
		x.t.Errorf("reception report %+v names no sender report", final)
	}

	// The sender report of Blood counts what it sent and runs on the clock of this test.
	if len(x.senders) < 3 {
		x.t.Fatalf("Blood sent %d sender reports", len(x.senders))
	}
	s := x.senders[len(x.senders)-1]
	seconds := int64(s.NTPTime>>32) - 2208988800
	if s.SSRC != bloodSSRC || int(s.PacketCount) != len(x.atPion) || seconds < time.Now().Unix()-3 || seconds > time.Now().Unix() {
		x.t.Errorf("sender report %+v does not match %d packets", s, len(x.atPion))
	}
}

// checkRTP checks that Pion writes a packet of Blood the same way.
func checkRTP(t *testing.T, data []byte) {
	t.Helper()
	var p rtp.Packet
	if err := p.Unmarshal(data); err != nil {
		t.Fatalf("Pion refuses %x: %v", data, err)
	}
	again, err := p.Marshal()
	if err != nil || !bytes.Equal(again, data) {
		t.Fatalf("Pion writes %x and Blood %x: %v", again, data, err)
	}
}

// frame returns the bytes of one encoded frame.
func frame(number int) []byte {
	data := make([]byte, 2000+number%900)
	for i := range data {
		data[i] = byte(number*31 + i)
	}
	return data
}
