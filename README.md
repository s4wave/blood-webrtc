<div align="center">
  <h1>blood-webrtc</h1>

  <h3>WebRTC implementation in Blood, ported from Pion WebRTC</h3>

  <p>
    Peer-to-peer data channels, media tracks, ICE, DTLS, SCTP, and SRTP for Blood applications.
  </p>
</div>

--------

**blood-webrtc** is a [Blood] port of [Pion WebRTC] (`github.com/pion/webrtc/v4`).
It brings the full WebRTC protocol stack to Blood with pure, deterministic
protocol state machines, explicit capability boundaries, and audited
cryptography via [blood-crypto].

[Blood]: https://github.com/s4wave/blood
[Pion WebRTC]: https://github.com/pion/webrtc
[blood-crypto]: https://github.com/s4wave/blood-crypto

Features:

- **Peer connections**: Offers and answers, trickle ICE, ICE restarts,
  renegotiation, rollback, data channels, audio and video tracks, simulcast,
  graceful close, and statistics, tested against Pion WebRTC v4.2.31
- **Layered Protocol Stack**: Dedicated packages for SDP, STUN, TURN, ICE,
  mDNS, DTLS, SRTP, SCTP, DCEP, RTP, RTCP, interceptors, and media containers
- **Sans-I/O Protocol Cores**: Wire parsers, state machines, and congestion
  control live in `caps: []` packages driven by explicit events and timestamps
- **Audited Cryptography**: Delegates DTLS 1.2, SRTP ciphers, HMAC, and X.509
  certificates to `s4wave/blood-crypto` instead of unaudited native crypto
- **Deterministic and Native Testing**: Protocol state machines test without
  sockets or clocks; actors run under `std.tasks.StackTasks` natively and on
  `wasm32`

## Getting Started

Add `blood_webrtc` and `blood_crypto` as dependencies in your `package.blood`,
and allow both to call the native cryptography:

```blood
Package {
    name: "my_app"
    deps: [
        Dep {
            name: "blood_webrtc",
            source: .Git { url: "https://github.com/s4wave/blood-webrtc", rev: "<commit>" },
            allow_ffi: true,
        }
        Dep {
            name: "blood_crypto",
            source: .Git { url: "https://github.com/s4wave/blood-crypto", rev: "<commit>" },
            allow_ffi: true,
        }
    ]
    caps: []
}
```

Open an `Api`, serve it in a task of its own, and make connections with it.
What happens on a connection comes out of `recv`:

```blood
let api = blood_webrtc.open(blood_webrtc.ApiConfig {})?
defer blood_webrtc.close(move api)
scope {
    let serving = fork { blood_webrtc.serve(api) }
    defer std.tasks.Task.join_ok(move serving)
    defer blood_webrtc.stop(api)
    let stun = blood_webrtc.IceServer { urls: ["stun:stun.example.org"] }
    let pc = blood_webrtc.new_peer_connection(api, blood_webrtc.Configuration { ice_servers: [stun] })?
    defer pc.free()
    let chat = pc.create_data_channel(datachannel.Options { label: "chat" }, .None)?
    pc.set_local_description(pc.create_offer(peer.OfferOptions {})?)?
    while (try pc.recv(30_000_000_000)) is .Ok(event) {
        match move event {
            .CandidateFound(candidate) => signal_candidate(candidate),
            .DataChannelOpened(channel) if channel == chat => pc.send_text(chat, "hello")?,
            .DataChannelMessage { data, .. } => show(data),
            _ => {}
        }
    }
}
```

Send `pc.local_description()` to the remote peer over your own signaling and
pass its answer to `set_remote_description`. Data channels, tracks and
transceivers have numbers that never change. To use a connection from several
tasks, give each one a handle from `share` through a channel. Descriptions,
events and codecs keep the names of their packages, such as
`jsep.SessionDescription`, `peer.Event` and `media_engine.Codec`, so depend on
those packages too.

Some parts of Pion are missing: TLS to STUN and TURN servers, RTP and RTCP on
separate ports, Plan B descriptions, being an ICE lite agent, a pool of
candidates before the first offer, DNS names for local candidates, address
rewriting, custom interceptors on a `PeerConnection`, and round trip times in
the statistics.

Use the `blood_crypto` commit that `package.lock` in this repository names. To
depend on one protocol package, such as `stun`, set `name: "stun"` and add
`path: "stun"` to its source. Provide `blood_crypto.Native` once at your
program's entrypoint.

A program with peer connections also provides `ice_net.Native`, and a
`turn.PasswordHash` layer that computes MD5 for TURN accounts, because
`blood_crypto` has no MD5. `interop/ice/peer.blood` shows a complete program.

## Running from source

To check, lint, and test the workspace:

```bash
# Typecheck
blood check

# Lint
blood lint

# Run unit tests
blood test
```

`interop/ice` tests the ICE agent against [Pion ICE](https://github.com/pion/ice)
and the TURN server of Pion. It needs Go:

```bash
cd interop/ice && go test .
```

`interop/secure` tests ICE, DTLS, SRTP, SCTP and data channels as one stack,
between two Blood peers and against Pion. `blood test` runs it and skips the
Pion part when Go is missing.

`interop/peer` tests whole peer connections against Pion WebRTC in the same
way, with data, media, ICE restarts, a rollback and a TURN server.

## Command-line tool

Build the `webrtc` binary from `cmd/webrtc`:

```bash
blood build cmd/webrtc -o webrtc
```

- `data-channel`: Interactive chat using base64 JSON `{type, sdp}` with gathered ICE candidates. Default mode reads a pasted offer and prints the answer. Pass `--offer` to print an offer and read the answer instead.
  `./webrtc data-channel --offer --label chat`
- `pion-to-pion`: Connects two local loopback peers and echoes messages.
  `./webrtc pion-to-pion --messages 5`
- `play-from-disk FILE`: Offers an IVF file (`VP80`, `VP90`, or `AV01`), reads the pasted answer, and streams paced frames (`--fps N` overrides the IVF timebase).
  `./webrtc play-from-disk --fps 30 video.ivf`
- `save-to-disk FILE`: Reads the pasted offer, prints the answer, buffers the target video track with `SampleBuilder`, writes IVF frames, and patches the frame count header. It refuses to overwrite an existing file. If no frame arrives, it exits non-zero and creates no file. Set `--codec vp8|vp9|av1`, `--width`, `--height`, `--fps`, `--frames`, and `--idle` as needed.
  `./webrtc save-to-disk --codec vp8 --width 640 --height 480 --fps 30 --frames 30 --idle 5s out.ivf`

Signaling commands include localhost candidates by default. Pass `--loopback=false` to omit them, `--stun URL` (repeatable) for STUN or TURN servers, and `--timeout DURATION` to bound waits.

## Architecture

`blood-webrtc` separates pure protocol state machines (`caps: []`) from
network I/O and FFI adapters so every protocol layer stays testable,
composable, and sandboxed:

- `sdp/` — Session Description Protocol (RFC 4566 / JSEP) parser and marshaler
- `stun/` — STUN wire protocol, attributes, `MESSAGE-INTEGRITY`, and `FINGERPRINT`
- `turn/` — TURN relay client, allocations, permissions, and channel bindings
- `ice/` — ICE agent, candidate gathering, connectivity checks, nomination, and trickle ICE
- `mdns/` — Multicast DNS queries and answers for the `.local` names of ICE candidates
- `ice_net/` — UDP and TCP sockets that many ICE agents share, with TURN and mDNS
- `dtls/` — DTLS 1.2 transport adapter (`use_srtp` and keying material export via `blood-crypto`)
- `srtp/` — SRTP and SRTCP encryption, decryption, and replay protection
- `sctp/` — SCTP association state machine, streams, congestion control, and PR-SCTP
- `datachannel/` — Data Channel Establishment Protocol (DCEP, RFC 8832)
- `rtp/` and `rtcp/` — RTP/RTCP packets, header extensions, and feedback reports
- `interceptor/` — Composable RTP/RTCP interceptor pipeline (NACK, TWCC, reports, stats)
- `media_engine/` — Codec and header extension negotiation, with the default codecs
- `media_pipeline/` — Tracks, senders, receivers, transceivers, simulcast, and RTX over the interceptors
- `jsep/` — Offer and answer states, and the transport attributes of descriptions
- `peer/` — The state machine of a whole connection, without sockets and timers
- `stats/` — The report types of the WebRTC statistics API
- `interop/media/` — Media tests against Pion, run with `go test ./...` in `interop/media/pion`
- `mux/` — Single-socket demultiplexing for STUN, DTLS, RTP, and RTCP packets
- `media/` — Media container readers/writers (H.264, H.265, IVF, Ogg, RTPDump) and `SampleBuilder`
- `.` (`blood_webrtc`) — Peer connections over real sockets (`Api`, `Configuration`, `SettingEngine`, `PeerConnection`)

## License

`blood-webrtc` is licensed under the permissive MIT license, retaining the
license and copyright of [Pion WebRTC](https://github.com/pion/webrtc). See
[LICENSE](./LICENSE).

## Support and Community

`blood-webrtc` is part of the [Spacewave] ecosystem.

We welcome contributions in the form of GitHub issues and pull requests.

Please open a [GitHub issue] with any questions / issues / suggestions.

[Spacewave]: https://spacewave.app
[GitHub issue]: https://github.com/s4wave/blood-webrtc/issues/new

... or feel free to reach out via [Email] or [Discord]!

[Email]: mailto:oss@spacewave.app
[Discord]: https://discord.gg/KJutMESRsT
