# blood-webrtc browser WASM demo

This demo compiles a Blood application (`demo.blood`) against
`blood_webrtc_wasm` to `wasm32-unknown-unknown` and drives the browser's native
`RTCPeerConnection` and `RTCDataChannel` APIs with no JSPI flags required.

## Build

From the repository root:

```bash
blood build blood_webrtc_browser_demo.demo_drain_events \
  --target wasm32-unknown-unknown \
  --emit cdylib \
  -o examples/browser/demo.wasm
```

## Run

Serve the repository root over HTTP so `examples/browser/app.mjs` can import
`../../wasm/webrtc.mjs` and fetch `./demo.wasm`:

```bash
python3 -m http.server 8080
```

Then open `http://localhost:8080/examples/browser/`.

## Modes

1. **In-browser loopback**: starts two `blood_webrtc_wasm.PeerConnection`
   instances inside the same page, negotiates offer/answer and trickle ICE
   candidates through Blood WASM, opens a `chat` data channel, and echoes
   messages back.
2. **Manual signaling**: uses the same base64 JSON `{type, sdp}` format as
   `cmd/webrtc data-channel`, so you can connect two browser tabs or connect a
   browser tab to the native CLI:

   ```bash
   ./webrtc data-channel --offer --label chat
   ```

   Paste the CLI offer into **Remote base64 JSON**, click **Accept offer**, and
   paste the generated answer back into the CLI (or start from **Create offer**
   in the browser and pass it to `./webrtc data-channel`).
