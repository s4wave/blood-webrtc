<div align="center">
  <h1>blood-webrtc</h1>

  <h3>WebRTC implementation in Blood, ported from Pion WebRTC</h3>

  <p>
    Peer-to-peer data channels, media tracks, ICE, DTLS, SCTP, and SRTP for Blood applications.
  </p>
</div>

***

`blood-webrtc` is a [Blood] port of [Pion WebRTC] (`github.com/pion/webrtc/v4`).
It implements the WebRTC protocol stack in Blood with deterministic protocol
state machines, explicit capability boundaries, and audited cryptography through
[blood-crypto].

[Blood]: https://github.com/s4wave/blood
[Pion WebRTC]: https://github.com/pion/webrtc
[blood-crypto]: https://github.com/s4wave/blood-crypto

What it includes:

- Peer connections with offers and answers, trickle ICE, ICE restarts,
  renegotiation, rollback, data channels, audio and video tracks, simulcast,
  graceful close, and statistics, tested against Pion WebRTC v4.2.31.
- Separate packages for SDP, STUN, TURN, ICE, mDNS, DTLS, SRTP, SCTP, DCEP,
  RTP, RTCP, interceptors, and media containers.
- Sans-I/O protocol cores (`caps: []`) for wire parsers, state machines, and
  congestion control, driven by explicit events and timestamps.
- Audited cryptography via `s4wave/blood-crypto` for DTLS 1.2, SRTP ciphers,
  HMAC, and X.509 certificates instead of unaudited native crypto.
- Deterministic tests for protocol state machines without sockets or clocks,
  plus actors that run under `std.tasks.StackTasks` natively and on `wasm32`.

## Getting started

Add `blood_webrtc` and `blood_crypto` to your `package.blood` and set
`allow_ffi: true` on both so they can call the native cryptography layer:

```blood
Package {
    name: "my_app"
    deps: [
        Dep {
            name: "blood_webrtc",
            source: .Git {
                url: "https://github.com/s4wave/blood-webrtc",
                rev: "<commit>",
                path: "webrtc",
            },
            allow_ffi: true,
        }
        Dep {
            name: "blood_crypto",
            source: .Git {
                url: "https://github.com/s4wave/blood-crypto",
                rev: "<commit>",
            },
            allow_ffi: true,
        }
    ]
    caps: []
}
```

Open an `Api`, serve it in its own task, and create peer connections from it.
Read connection events from `recv`:

```blood
// Open the WebRTC API and release it when this scope exits.
let api = blood_webrtc.open(blood_webrtc.ApiConfig {})?
defer blood_webrtc.close(move api)

scope {
    // Run the API event loop in a background task for the life of the scope.
    let serving = fork { blood_webrtc.serve(api) }
    defer std.tasks.Task.join_ok(move serving)
    defer blood_webrtc.stop(api)

    // Create a peer connection configured with a STUN server.
    let stun = blood_webrtc.IceServer {
        urls: ["stun:stun.example.org"],
    }
    let config = blood_webrtc.Configuration {
        ice_servers: [stun],
    }
    let pc = blood_webrtc.new_peer_connection(api, config)?
    defer pc.free()

    // Open a data channel and start ICE gathering by setting the local offer.
    let chat = pc.create_data_channel(
        datachannel.Options { label: "chat" },
        .None,
    )?
    let offer = pc.create_offer(webrtc_peer.OfferOptions {})?
    pc.set_local_description(offer)?

    // Handle ICE candidates and data channel events until recv times out.
    while (try pc.recv(30_000_000_000)) is .Ok(event) {
        match move event {
            .CandidateFound { candidate } => signal_candidate(candidate),
            .DataChannelOpened { channel } if channel == chat => {
                pc.send_text(chat, "hello")?
            }
            .DataChannelMessage { data, .. } => show(data),
            _ => {}
        }
    }
}
```

Send `pc.local_description()` to the remote peer over your own signaling channel
and pass the remote answer to `set_remote_description`. Data channels, tracks,
and transceivers keep fixed numeric IDs for the life of the connection. To use a
connection from multiple tasks, call `share` and send each task a handle over a
channel. Descriptions, events, and codecs keep their package names, such as
`jsep.SessionDescription`, `webrtc_peer.Event`, and `media_engine.Codec`, so add those
packages to your dependencies when you reference them.

Use the `blood_crypto` commit pinned in this repository's `package.lock`. To
depend on a single protocol package, such as `stun`, set `name: "stun"` and add
`path: "stun"` to its source. Provide `blood_crypto.Native` once at your
program's entrypoint.

Programs that open peer connections must also provide `ice_net.Native` and a
`turn.PasswordHash` layer that computes MD5 for TURN accounts, because
`blood_crypto` does not implement MD5.

[`examples/hello`](examples/hello/hello.blood) is a complete program. It connects
two peers in one process, and each one greets the other:

```bash
blood build examples/hello -o hello
./hello
```

Some Pion WebRTC features are not implemented: TLS to STUN and TURN servers,
RTP and RTCP on separate ports, Plan B descriptions, ICE lite agent mode, a
candidate pool before the first offer, DNS names for local candidates, address
rewriting, custom interceptors on a `PeerConnection`, and round-trip times in
statistics.

## Running from source

`blood-webrtc` requires Blood `0.0.23` or newer (`0.0.24` recommended).

Check, lint, and test the workspace from the repository root:

```bash
# Typecheck
blood check

# Lint
blood lint

# Run unit tests
blood test
```

The `interop/ice` suite tests the ICE agent against [Pion ICE](https://github.com/pion/ice)
and Pion's TURN server. It requires Go:

```bash
cd interop/ice && go test .
```

The `interop/secure` suite tests ICE, DTLS, SRTP, SCTP, and data channels as one
stack between two Blood peers and against Pion. `blood test` runs it and skips
the Pion checks when Go is not installed.

The `interop/peer` suite tests full peer connections against Pion WebRTC in the
same way, covering data channels, media, ICE restarts, rollback, and a TURN
server.

## Browser WebAssembly

The `wasm/` package (`blood_webrtc_wasm`) wraps the browser's native
`RTCPeerConnection` and `RTCDataChannel` APIs for `wasm32-unknown-unknown` with
a Blood API mirroring `blood_webrtc`. It uses an event-driven FIFO queue in
`wasm/webrtc.mjs` instead of JSPI, so compiled modules work in Chrome, Firefox,
and Safari without special flags and require no `blood_crypto` imports.

Build the browser demo in `examples/browser/` from the repository root:

```bash
blood build blood_webrtc_browser_demo.demo_drain_events \
  --target wasm32-unknown-unknown \
  --emit cdylib \
  -o examples/browser/demo.wasm
python3 -m http.server 8080
```

Open `http://localhost:8080/examples/browser/` to run the in-browser loopback
demo or exchange base64 JSON `{type, sdp}` signals with another tab or
`./webrtc data-channel`. See [examples/browser/README.md](examples/browser/README.md)
for details.

## Command-line tool

Build the `webrtc` binary from `cmd/webrtc`:

```bash
blood build cmd/webrtc -o bin/webrtc
```

The tool provides four subcommands:

- `data-channel`: interactive chat using base64 JSON `{type, sdp}` with gathered
  ICE candidates. By default it reads a pasted offer and prints the answer. Pass
  `--offer` to print an offer and read the answer instead.

  ```bash
  ./webrtc data-channel --offer --label chat
  ```

- `peer-to-peer`: connects two local loopback peers and echoes messages.

  ```bash
  ./webrtc peer-to-peer --messages 5
  ```

- `play-from-disk FILE`: offers an IVF file (`VP80`, `VP90`, or `AV01`), reads
  the pasted answer, and streams paced frames. Pass `--fps N` to override the
  IVF timebase.

  ```bash
  ./webrtc play-from-disk --fps 30 video.ivf
  ```

- `save-to-disk FILE`: reads a pasted offer, prints the answer, buffers the
  target video track with `SampleBuilder`, writes IVF frames, and patches the
  frame count header. It refuses to overwrite an existing file. If no frame
  arrives, it exits non-zero and writes no file. Configure output with
  `--codec vp8|vp9|av1`, `--width`, `--height`, `--fps`, `--frames`, and
  `--idle`.

  ```bash
  ./webrtc save-to-disk --codec vp8 --width 640 --height 480 --fps 30 --frames 30 --idle 5s out.ivf
  ```

Signaling commands include localhost candidates by default. Pass
`--loopback=false` to omit them, `--stun URL` (repeatable) to configure STUN or
TURN servers, and `--timeout DURATION` to bound waits.

## Architecture

`blood-webrtc` separates pure protocol state machines (`caps: []`) from network
I/O and FFI adapters so each layer stays testable and sandboxed.

| Package | Responsibility |
| --- | --- |
| `sdp/` | Session Description Protocol (RFC 4566 / JSEP) parser and marshaler |
| `stun/` | STUN wire protocol, attributes, `MESSAGE-INTEGRITY`, and `FINGERPRINT` |
| `turn/` | TURN relay client, allocations, permissions, and channel bindings |
| `ice/` | ICE agent, candidate gathering, connectivity checks, nomination, and trickle ICE |
| `mdns/` | Multicast DNS queries and answers for `.local` ICE candidate names |
| `ice_net/` | Shared UDP and TCP sockets for ICE agents, with TURN and mDNS |
| `dtls/` | DTLS 1.2 transport adapter (`use_srtp` and keying material export via `blood-crypto`) |
| `srtp/` | SRTP and SRTCP encryption, decryption, and replay protection |
| `sctp/` | SCTP association state machine, streams, congestion control, and PR-SCTP |
| `datachannel/` | Data Channel Establishment Protocol (DCEP, RFC 8832) |
| `rtp/`, `rtcp/` | RTP and RTCP packets, header extensions, and feedback reports |
| `interceptor/` | RTP and RTCP interceptor pipeline (NACK, TWCC, reports, stats) |
| `media_engine/` | Codec and header extension negotiation, including default codecs |
| `media_pipeline/` | Tracks, senders, receivers, transceivers, simulcast, and RTX over interceptors |
| `jsep/` | Offer and answer state machine and transport description attributes |
| `peer/` | Connection state machine without sockets or timers |
| `stats/` | Report types for the WebRTC statistics API |
| `interop/media/` | Media interop tests against Pion, run with `go test ./...` in `interop/media/pion` |
| `mux/` | Single-socket demultiplexing for STUN, DTLS, RTP, and RTCP packets |
| `media/` | Media container readers and writers (H.264, H.265, IVF, Ogg, RTPDump) and `SampleBuilder` |
| `webrtc/` (`blood_webrtc`) | Peer connections over real sockets (`Api`, `Configuration`, `SettingEngine`, `PeerConnection`) |

## License

`blood-webrtc` is licensed under the MIT license and retains the license and
copyright of [Pion WebRTC](https://github.com/pion/webrtc). See
[LICENSE](./LICENSE).

## Support and community

`blood-webrtc` is part of the [Spacewave] ecosystem. Contributions are welcome
through GitHub issues and pull requests.

Open a [GitHub issue] for questions, bug reports, or suggestions, or reach out
by [Email] or [Discord].

[Spacewave]: https://spacewave.app
[GitHub issue]: https://github.com/s4wave/blood-webrtc/issues/new
[Email]: mailto:oss@spacewave.app
[Discord]: https://discord.gg/KJutMESRsT
