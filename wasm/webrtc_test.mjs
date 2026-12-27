// End-to-end test runner for blood_webrtc_wasm and examples/browser/demo.wasm
// using an in-memory RTCPeerConnection/RTCDataChannel harness on Node 24.
//
// Usage:
//   node wasm/webrtc_test.mjs [path/to/demo.wasm]

import { readFile } from 'node:fs/promises'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createBloodWebRtc } from './webrtc.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const wasmPath = resolve(process.argv[2] ?? `${here}/../examples/browser/demo.wasm`)

class MockDataChannel {
  constructor(label, opts = {}) {
    this.label = label
    this.protocol = opts.protocol ?? ''
    this.ordered = opts.ordered ?? true
    this.maxRetransmits = opts.maxRetransmits
    this.maxPacketLifeTime = opts.maxPacketLifeTime
    this.readyState = 'connecting'
    this.binaryType = 'arraybuffer'
    this.bufferedAmount = 0
    this.bufferedAmountLowThreshold = 0
    this._peer = null
    this.onopen = null
    this.onmessage = null
    this.onbufferedamountlow = null
    this.onclose = null
  }

  _open() {
    if (this.readyState === 'open') return
    this.readyState = 'open'
    this.onopen?.()
  }

  send(data) {
    if (this.readyState !== 'open') {
      throw new DOMException('DataChannel is not open', 'InvalidStateError')
    }
    queueMicrotask(() => {
      this._peer?.onmessage?.({ data })
    })
  }

  close() {
    if (this.readyState === 'closed') return
    this.readyState = 'closed'
    this.onclose?.()
    if (this._peer && this._peer.readyState !== 'closed') {
      this._peer.readyState = 'closed'
      this._peer.onclose?.()
    }
  }
}

const registry = new Map()
let ufragSeq = 1

class MockPeerConnection {
  constructor(config = {}) {
    this.config = config
    this.ufrag = `ufrag-${ufragSeq++}`
    this.signalingState = 'stable'
    this.iceGatheringState = 'new'
    this.iceConnectionState = 'new'
    this.connectionState = 'new'
    this.localDescription = null
    this.remoteDescription = null
    this._channels = []
    this._remoteUfrag = null
    this.onsignalingstatechange = null
    this.onicegatheringstatechange = null
    this.oniceconnectionstatechange = null
    this.onconnectionstatechange = null
    this.onnegotiationneeded = null
    this.onicecandidate = null
    this.ondatachannel = null
    registry.set(this.ufrag, this)
  }

  createDataChannel(label, opts = {}) {
    const dc = new MockDataChannel(label, opts)
    this._channels.push(dc)
    return dc
  }

  async createOffer() {
    return { type: 'offer', sdp: `v=0\r\na=ice-ufrag:${this.ufrag}\r\n` }
  }

  async createAnswer() {
    return { type: 'answer', sdp: `v=0\r\na=ice-ufrag:${this.ufrag}\r\n` }
  }

  async setLocalDescription(desc) {
    this.localDescription = { type: desc.type, sdp: desc.sdp }
    this.signalingState = desc.type === 'offer' ? 'have-local-offer' : 'stable'
    this.onsignalingstatechange?.()
    queueMicrotask(() => {
      this.iceGatheringState = 'gathering'
      this.onicegatheringstatechange?.()
      this.onicecandidate?.({
        candidate: {
          candidate: `candidate:1 1 UDP 2122260223 127.0.0.1 50000 typ host ufrag ${this.ufrag}`,
          sdpMid: '0',
          sdpMLineIndex: 0,
          usernameFragment: this.ufrag,
        },
      })
      this.onicecandidate?.({ candidate: null })
      this.iceGatheringState = 'complete'
      this.onicegatheringstatechange?.()
      this._maybeConnect()
    })
  }

  async setRemoteDescription(desc) {
    this.remoteDescription = { type: desc.type, sdp: desc.sdp }
    const match = /a=ice-ufrag:([^\r\n]+)/.exec(desc.sdp ?? '')
    this._remoteUfrag = match ? match[1] : null
    this.signalingState = desc.type === 'offer' ? 'have-remote-offer' : 'stable'
    this.onsignalingstatechange?.()
    queueMicrotask(() => this._maybeConnect())
  }

  async addIceCandidate(cand) {
    if (cand && !cand.candidate) {
      throw new DOMException('invalid candidate', 'SyntaxError')
    }
  }

  _maybeConnect() {
    if (!this.localDescription || !this.remoteDescription || this.connectionState === 'connected') return
    const peer = registry.get(this._remoteUfrag)
    if (!peer || !peer.localDescription || !peer.remoteDescription) return
    this.iceConnectionState = 'connected'
    this.connectionState = 'connected'
    this.oniceconnectionstatechange?.()
    this.onconnectionstatechange?.()
    if (this._channels.length > 0 && peer._channels.length === 0) {
      for (const localDc of this._channels) {
        const remoteDc = new MockDataChannel(localDc.label, {
          protocol: localDc.protocol,
          ordered: localDc.ordered,
        })
        localDc._peer = remoteDc
        remoteDc._peer = localDc
        peer._channels.push(remoteDc)
        peer.ondatachannel?.({ channel: remoteDc })
        localDc._open()
        remoteDc._open()
      }
    }
  }

  close() {
    this.signalingState = 'closed'
    this.iceConnectionState = 'closed'
    this.connectionState = 'closed'
    this.onsignalingstatechange?.()
    this.oniceconnectionstatechange?.()
    this.onconnectionstatechange?.()
    for (const dc of this._channels) dc.close()
    registry.delete(this.ufrag)
  }
}

const decoder = new TextDecoder()
const encoder = new TextEncoder()

function flushMicrotasks(rounds = 20) {
  let p = Promise.resolve()
  for (let i = 0; i < rounds; i++) {
    p = p.then(() => new Promise((r) => setImmediate(r)))
  }
  return p
}

function stage(exports, text) {
  const bytes = encoder.encode(text)
  const ptr = exports.demo_input_alloc(bytes.byteLength)
  if (bytes.byteLength > 0) {
    new Uint8Array(exports.memory.buffer, ptr >>> 0, bytes.byteLength).set(bytes)
  }
}

function readMem(memory, ptr, len) {
  return len === 0 ? '' : decoder.decode(new Uint8Array(memory.buffer, ptr >>> 0, len >>> 0))
}

const bytes = await readFile(wasmPath)
const logs = []
const messages = []
const states = new Map()
const signals = []
let instance = null

const webrtc = createBloodWebRtc({
  RTCPeerConnection: MockPeerConnection,
  onEvent: () => {
    if (instance) instance.exports.demo_drain_events()
  },
})

const loaded = await WebAssembly.instantiate(bytes, {
  ...webrtc.imports,
  demo_ui: {
    log: (level, ptr, len) => logs.push({ level, msg: readMem(instance.exports.memory, ptr, len) }),
    state: (role, kp, kl, vp, vl) => {
      states.set(`${role}:${readMem(instance.exports.memory, kp, kl)}`, readMem(instance.exports.memory, vp, vl))
    },
    signal: (isOffer, ptr, len) => signals.push({ isOffer, b64: readMem(instance.exports.memory, ptr, len) }),
    message: (role, fromLocal, ptr, len) => {
      messages.push({ role, fromLocal, text: readMem(instance.exports.memory, ptr, len) })
    },
  },
})
instance = loaded.instance
webrtc.attach(instance)
instance.exports.__wasm_call_ctors?.()

const { exports } = instance

// 1. In-browser loopback test.
if (exports.demo_loopback_start() !== 0) throw new Error('demo_loopback_start failed')
await flushMicrotasks()
if (states.get('1:connection') !== 'connected' || states.get('2:connection') !== 'connected') {
  throw new Error(`loopback failed to connect: ${JSON.stringify([...states])}`)
}
if (states.get('1:datachannel') !== 'open' || states.get('2:datachannel') !== 'open') {
  throw new Error(`loopback data channel not open: ${JSON.stringify([...states])}`)
}

stage(exports, 'hello from wasm')
if (exports.demo_loopback_send() !== 0) throw new Error('demo_loopback_send failed')
await flushMicrotasks()
const echoed = messages.find((m) => m.role === 1 && m.fromLocal === 0 && m.text === 'echo: hello from wasm')
if (!echoed) throw new Error(`missing loopback echo: ${JSON.stringify(messages)}`)
exports.demo_loopback_close()
await flushMicrotasks()

// 2. Manual base64 JSON signaling roundtrip test.
stage(exports, 'stun:stun.example.org:3478')
if (exports.demo_manual_create_offer() !== 0) throw new Error('demo_manual_create_offer failed')
await flushMicrotasks()
const offerSig = signals.find((s) => s.isOffer === 1)
if (!offerSig) throw new Error(`missing manual offer signal: ${JSON.stringify(signals)}`)
const decodedOffer = JSON.parse(Buffer.from(offerSig.b64, 'base64').toString('utf8'))
if (decodedOffer.type !== 'offer' || !decodedOffer.sdp.includes('v=0')) {
  throw new Error(`invalid encoded offer JSON: ${JSON.stringify(decodedOffer)}`)
}

// Feed offer into a separate native-side mock peer and return its base64 answer.
const remotePeer = new MockPeerConnection()
let remoteReceived = null
remotePeer.ondatachannel = ({ channel }) => {
  channel.onmessage = (ev) => {
    remoteReceived = ev.data
  }
}
await remotePeer.setRemoteDescription(decodedOffer)
const rawAnswer = await remotePeer.createAnswer()
await remotePeer.setLocalDescription(rawAnswer)
const answerB64 = Buffer.from(JSON.stringify({ type: 'answer', sdp: rawAnswer.sdp })).toString('base64')

stage(exports, answerB64)
if (exports.demo_manual_accept_answer() !== 0) throw new Error('demo_manual_accept_answer failed')
await flushMicrotasks()
if (states.get('3:datachannel') !== 'open') {
  throw new Error(`manual data channel did not open: ${JSON.stringify([...states])}`)
}
stage(exports, 'manual hello')
if (exports.demo_manual_send() !== 0) throw new Error('demo_manual_send failed')
await flushMicrotasks()
if (remoteReceived !== 'manual hello') {
  throw new Error(`remote peer did not receive manual message, got: ${remoteReceived}`)
}

exports.demo_manual_close()
remotePeer.close()
await flushMicrotasks()

const errors = logs.filter((l) => l.level === 2)
if (errors.length > 0) {
  throw new Error(`unexpected WASM error logs: ${JSON.stringify(errors)}`)
}

console.log(`PASS: blood_webrtc_wasm loopback + manual base64 signaling verified (${bytes.byteLength} bytes, ${messages.length} msgs)`)
