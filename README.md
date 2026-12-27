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

- **Full Pion WebRTC API**: `PeerConnection`, `DataChannel`, `ICETransport`,
  `DTLSTransport`, `SCTPTransport`, `MediaEngine`, `SettingEngine`,
  `RTPTransceiver`, `RTPSender`, `RTPReceiver`, and local/remote media tracks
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

Use the `blood_crypto` commit that `package.lock` in this repository names. To
depend on one protocol package, such as `stun`, set `name: "stun"` and add
`path: "stun"` to its source. Provide `blood_crypto.Native` once at your
program's entrypoint.

A program that uses `ice_net` also provides `ice_net.Native`, and a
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
- `interop/media/` — Media tests against Pion, run with `go test ./...` in `interop/media/pion`
- `mux/` — Single-socket demultiplexing for STUN, DTLS, RTP, and RTCP packets
- `media/` — Media container readers/writers (H.264, H.265, IVF, Ogg, RTPDump) and `SampleBuilder`
- `.` (`blood_webrtc`) — High-level WebRTC API (`PeerConnection`, `MediaEngine`, `SettingEngine`, `Stats`, `DataChannel`, `TrackLocal`, `TrackRemote`)
- `cmd/webrtc/` — Runnable CLI for diagnostics and peer-to-peer examples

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
