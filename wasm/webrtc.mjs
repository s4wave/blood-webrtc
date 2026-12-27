// webrtc.mjs bridges blood_webrtc_wasm's wasm32-unknown-unknown imports to the
// browser's native RTCPeerConnection and RTCDataChannel Web APIs.
//
// Design: event-driven FIFO queue with zero JSPI dependency, so modules run in
// Chrome, Firefox, and Safari without flags. Call `onEvent` to drain queued
// events from Blood WASM whenever a WebRTC callback or Promise settles.

const OK = 0
const ERR_UNAVAILABLE = -1
const ERR_INVALID = -2
const ERR_FAILED = -3

const TAG_SIGNALING_STATE = 1
const TAG_ICE_GATHERING_STATE = 2
const TAG_ICE_CONNECTION_STATE = 3
const TAG_CONNECTION_STATE = 4
const TAG_CANDIDATE_FOUND = 5
const TAG_NEGOTIATION_NEEDED = 6
const TAG_DC_ANNOUNCED = 7
const TAG_DC_OPENED = 8
const TAG_DC_MESSAGE = 9
const TAG_DC_BUFFERED_LOW = 10
const TAG_DC_CLOSED = 11
const TAG_OFFER_CREATED = 12
const TAG_ANSWER_CREATED = 13
const TAG_LOCAL_DESC_SET = 14
const TAG_REMOTE_DESC_SET = 15
const TAG_ICE_CANDIDATE_ADDED = 16
const TAG_OPERATION_FAILED = 17

const SDP_TYPES = ['offer', 'pranswer', 'answer', 'rollback']

const SDP_TYPE_CODES = {
  offer: 0,
  pranswer: 1,
  answer: 2,
  rollback: 3,
}

const SIGNALING_CODES = {
  stable: 0,
  'have-local-offer': 1,
  'have-remote-offer': 2,
  'have-local-pranswer': 3,
  'have-remote-pranswer': 4,
  closed: 5,
}

const CONNECTION_CODES = {
  new: 0,
  connecting: 1,
  connected: 2,
  disconnected: 3,
  failed: 4,
  closed: 5,
}

const ICE_CONNECTION_CODES = {
  new: 0,
  checking: 1,
  connected: 2,
  completed: 3,
  failed: 4,
  disconnected: 5,
  closed: 6,
}

const ICE_GATHERING_CODES = {
  new: 0,
  gathering: 1,
  complete: 2,
}

const DC_STATE_CODES = {
  connecting: 1,
  open: 2,
  closing: 3,
  closed: 4,
}

const encoder = new TextEncoder()
const decoder = new TextDecoder()

// FrameWriter encodes a compact little-endian binary event frame.
class FrameWriter {
  constructor() {
    this.parts = []
    this.length = 0
  }

  u8(v) {
    const b = new Uint8Array(1)
    b[0] = v & 0xff
    this.parts.push(b)
    this.length += 1
    return this
  }

  u32(v) {
    const b = new Uint8Array(4)
    new DataView(b.buffer).setUint32(0, v >>> 0, true)
    this.parts.push(b)
    this.length += 4
    return this
  }

  u64(v) {
    const b = new Uint8Array(8)
    new DataView(b.buffer).setBigUint64(0, BigInt(v), true)
    this.parts.push(b)
    this.length += 8
    return this
  }

  bytes(data) {
    const view = data instanceof Uint8Array ? data : new Uint8Array(data)
    this.u32(view.byteLength)
    if (view.byteLength > 0) {
      this.parts.push(view)
      this.length += view.byteLength
    }
    return this
  }

  str(text) {
    return this.bytes(encoder.encode(text ?? ''))
  }

  optStr(text) {
    if (text === null || text === undefined) {
      return this.u8(0)
    }
    return this.u8(1).str(String(text))
  }

  finish() {
    const out = new Uint8Array(this.length)
    let off = 0
    for (const part of this.parts) {
      out.set(part, off)
      off += part.byteLength
    }
    return out
  }
}

function header(tag, pcId) {
  return new FrameWriter().u8(tag).u32(pcId)
}

function encodeSdp(writer, desc) {
  const code = SDP_TYPE_CODES[desc?.type] ?? 0
  return writer.u8(code).str(desc?.sdp ?? '')
}

function failFrame(pcId, reqId, err) {
  const name = err?.name ? String(err.name) : 'OperationError'
  const message = err?.message ? String(err.message) : String(err ?? 'unknown error')
  return header(TAG_OPERATION_FAILED, pcId).u64(reqId).str(name).str(message).finish()
}

// createBloodWebRtc creates the WASM import object for blood_webrtc_wasm.
export function createBloodWebRtc({
  RTCPeerConnection: PeerCtor = globalThis.RTCPeerConnection,
  onEvent = null,
} = {}) {
  let memory = null
  let nextPcId = 1
  let nextReqId = 1n
  let nextDcId = 1n
  let lastErrorBytes = new Uint8Array(0)
  let notifyQueued = false

  const peers = new Map()
  const events = []

  const setLastError = (err) => {
    const text = err?.message ? String(err.message) : String(err ?? 'host WebRTC error')
    lastErrorBytes = encoder.encode(text)
  }

  const requireMemory = () => {
    if (!memory) throw new Error('bloodWebRtc: call attach(instance) before invoking WASM exports')
    return memory
  }

  const readBytes = (ptr, len) => {
    const ulen = len >>> 0
    if (ulen === 0) return new Uint8Array(0)
    return new Uint8Array(requireMemory().buffer, ptr >>> 0, ulen).slice()
  }

  const readString = (ptr, len) => {
    const bytes = readBytes(ptr, len)
    return bytes.byteLength === 0 ? '' : decoder.decode(bytes)
  }

  const writeBytes = (ptr, data) => {
    if (data.byteLength === 0) return
    new Uint8Array(requireMemory().buffer, ptr >>> 0, data.byteLength).set(data)
  }

  const pushEvent = (frame) => {
    events.push(frame)
    if (onEvent && !notifyQueued) {
      notifyQueued = true
      queueMicrotask(() => {
        notifyQueued = false
        if (events.length > 0) onEvent()
      })
    }
  }

  const allocReq = () => {
    const id = nextReqId
    nextReqId += 1n
    return id
  }

  const allocDc = () => {
    const id = nextDcId
    nextDcId += 1n
    return id
  }

  const getPeer = (pcId) => peers.get(pcId >>> 0) ?? null

  const getChannel = (entry, chId) => entry?.channels.get(BigInt(chId)) ?? null

  const wireChannel = (pcId, entry, dc, chId) => {
    dc.binaryType = 'arraybuffer'
    entry.channels.set(chId, dc)

    dc.onopen = () => {
      pushEvent(header(TAG_DC_OPENED, pcId).u64(chId).finish())
    }

    dc.onmessage = (ev) => {
      const payload = ev?.data
      if (typeof payload === 'string') {
        const bytes = encoder.encode(payload)
        pushEvent(header(TAG_DC_MESSAGE, pcId).u64(chId).u8(1).bytes(bytes).finish())
      } else if (payload instanceof ArrayBuffer) {
        pushEvent(header(TAG_DC_MESSAGE, pcId).u64(chId).u8(0).bytes(new Uint8Array(payload)).finish())
      } else if (ArrayBuffer.isView(payload)) {
        const bytes = new Uint8Array(payload.buffer, payload.byteOffset, payload.byteLength)
        pushEvent(header(TAG_DC_MESSAGE, pcId).u64(chId).u8(0).bytes(bytes).finish())
      }
    }

    dc.onbufferedamountlow = () => {
      pushEvent(header(TAG_DC_BUFFERED_LOW, pcId).u64(chId).finish())
    }

    dc.onclose = () => {
      pushEvent(header(TAG_DC_CLOSED, pcId).u64(chId).finish())
    }
  }

  const encodeDesc = (desc) => {
    if (!desc) return null
    const code = SDP_TYPE_CODES[desc.type]
    if (code === undefined) return null
    const sdpBytes = encoder.encode(desc.sdp ?? '')
    const out = new Uint8Array(1 + sdpBytes.byteLength)
    out[0] = code
    out.set(sdpBytes, 1)
    return out
  }

  const imports = {
    blood_webrtc: {
      bw_pc_new: (cfgPtr, cfgLen) => {
        if (typeof PeerCtor !== 'function') {
          setLastError('RTCPeerConnection is not available in this environment')
          return 0
        }
        try {
          const raw = readString(cfgPtr, cfgLen)
          const cfg = raw.length > 0 ? JSON.parse(raw) : {}
          const pc = new PeerCtor(cfg)
          const pcId = nextPcId++
          const entry = { pc, channels: new Map() }
          peers.set(pcId, entry)

          pc.onsignalingstatechange = () => {
            const code = SIGNALING_CODES[pc.signalingState] ?? 5
            pushEvent(header(TAG_SIGNALING_STATE, pcId).u32(code).finish())
          }

          pc.onicegatheringstatechange = () => {
            const code = ICE_GATHERING_CODES[pc.iceGatheringState] ?? 0
            pushEvent(header(TAG_ICE_GATHERING_STATE, pcId).u32(code).finish())
          }

          pc.oniceconnectionstatechange = () => {
            const code = ICE_CONNECTION_CODES[pc.iceConnectionState] ?? 6
            pushEvent(header(TAG_ICE_CONNECTION_STATE, pcId).u32(code).finish())
          }

          pc.onconnectionstatechange = () => {
            const code = CONNECTION_CODES[pc.connectionState] ?? 5
            pushEvent(header(TAG_CONNECTION_STATE, pcId).u32(code).finish())
          }

          pc.onnegotiationneeded = () => {
            pushEvent(header(TAG_NEGOTIATION_NEEDED, pcId).finish())
          }

          pc.onicecandidate = (ev) => {
            const c = ev?.candidate
            if (!c) {
              pushEvent(header(TAG_CANDIDATE_FOUND, pcId).str('').u8(0).u8(0).u32(0).u8(0).finish())
              return
            }
            const w = header(TAG_CANDIDATE_FOUND, pcId).str(c.candidate ?? '')
            w.optStr(c.sdpMid ?? null)
            if (c.sdpMLineIndex !== null && c.sdpMLineIndex !== undefined) {
              w.u8(1).u32(c.sdpMLineIndex)
            } else {
              w.u8(0).u32(0)
            }
            w.optStr(c.usernameFragment ?? null)
            pushEvent(w.finish())
          }

          pc.ondatachannel = (ev) => {
            const dc = ev?.channel
            if (!dc) return
            const chId = allocDc()
            wireChannel(pcId, entry, dc, chId)
            pushEvent(header(TAG_DC_ANNOUNCED, pcId).u64(chId).str(dc.label ?? '').str(dc.protocol ?? '').finish())
            if (dc.readyState === 'open') {
              pushEvent(header(TAG_DC_OPENED, pcId).u64(chId).finish())
            }
          }

          return pcId
        } catch (err) {
          setLastError(err)
          return 0
        }
      },

      bw_pc_close: (pcId) => {
        const entry = getPeer(pcId)
        if (!entry) return
        try {
          entry.pc.close()
        } catch {
          // Ignore repeat close errors.
        }
      },

      bw_pc_free: (pcId) => {
        const entry = getPeer(pcId)
        if (!entry) return
        try {
          entry.pc.close()
        } catch {
          // Ignore repeat close errors.
        }
        entry.channels.clear()
        peers.delete(pcId >>> 0)
      },

      bw_pc_create_offer: (pcId, iceRestart, recvAudio, recvVideo) => {
        const entry = getPeer(pcId)
        if (!entry) {
          setLastError('unknown peer connection handle')
          return 0n
        }
        const reqId = allocReq()
        const opts = {}
        if (iceRestart !== 0) opts.iceRestart = true
        if (recvAudio !== 0) opts.offerToReceiveAudio = true
        if (recvVideo !== 0) opts.offerToReceiveVideo = true
        Promise.resolve(entry.pc.createOffer(opts)).then(
          (desc) => {
            const w = header(TAG_OFFER_CREATED, pcId).u64(reqId)
            pushEvent(encodeSdp(w, desc).finish())
          },
          (err) => pushEvent(failFrame(pcId, reqId, err)),
        )
        return reqId
      },

      bw_pc_create_answer: (pcId) => {
        const entry = getPeer(pcId)
        if (!entry) {
          setLastError('unknown peer connection handle')
          return 0n
        }
        const reqId = allocReq()
        Promise.resolve(entry.pc.createAnswer()).then(
          (desc) => {
            const w = header(TAG_ANSWER_CREATED, pcId).u64(reqId)
            pushEvent(encodeSdp(w, desc).finish())
          },
          (err) => pushEvent(failFrame(pcId, reqId, err)),
        )
        return reqId
      },

      bw_pc_set_local_desc: (pcId, sdpType, sdpPtr, sdpLen) => {
        const entry = getPeer(pcId)
        if (!entry) {
          setLastError('unknown peer connection handle')
          return 0n
        }
        const type = SDP_TYPES[sdpType >>> 0]
        if (!type) {
          setLastError('invalid SDP type')
          return 0n
        }
        const sdp = readString(sdpPtr, sdpLen)
        const reqId = allocReq()
        const init = type === 'rollback' ? { type } : { type, sdp }
        Promise.resolve(entry.pc.setLocalDescription(init)).then(
          () => pushEvent(header(TAG_LOCAL_DESC_SET, pcId).u64(reqId).finish()),
          (err) => pushEvent(failFrame(pcId, reqId, err)),
        )
        return reqId
      },

      bw_pc_set_remote_desc: (pcId, sdpType, sdpPtr, sdpLen) => {
        const entry = getPeer(pcId)
        if (!entry) {
          setLastError('unknown peer connection handle')
          return 0n
        }
        const type = SDP_TYPES[sdpType >>> 0]
        if (!type) {
          setLastError('invalid SDP type')
          return 0n
        }
        const sdp = readString(sdpPtr, sdpLen)
        const reqId = allocReq()
        const init = type === 'rollback' ? { type } : { type, sdp }
        Promise.resolve(entry.pc.setRemoteDescription(init)).then(
          () => pushEvent(header(TAG_REMOTE_DESC_SET, pcId).u64(reqId).finish()),
          (err) => pushEvent(failFrame(pcId, reqId, err)),
        )
        return reqId
      },

      bw_pc_add_ice_candidate: (pcId, candPtr, candLen, midPtr, midLen, hasMline, mline, ufragPtr, ufragLen) => {
        const entry = getPeer(pcId)
        if (!entry) {
          setLastError('unknown peer connection handle')
          return 0n
        }
        const candidate = readString(candPtr, candLen)
        const reqId = allocReq()
        let init = null
        if (candidate.length > 0) {
          init = { candidate }
          const sdpMid = readString(midPtr, midLen)
          if (sdpMid.length > 0) init.sdpMid = sdpMid
          if (hasMline !== 0) init.sdpMLineIndex = mline >>> 0
          const usernameFragment = readString(ufragPtr, ufragLen)
          if (usernameFragment.length > 0) init.usernameFragment = usernameFragment
        }
        Promise.resolve(entry.pc.addIceCandidate(init)).then(
          () => pushEvent(header(TAG_ICE_CANDIDATE_ADDED, pcId).u64(reqId).finish()),
          (err) => pushEvent(failFrame(pcId, reqId, err)),
        )
        return reqId
      },

      bw_pc_create_dc: (pcId, labelPtr, labelLen, protoPtr, protoLen, ordered, relKind, relVal, hasId, id) => {
        const entry = getPeer(pcId)
        if (!entry) {
          setLastError('unknown peer connection handle')
          return 0n
        }
        try {
          const label = readString(labelPtr, labelLen)
          const protocol = readString(protoPtr, protoLen)
          const opts = { ordered: ordered !== 0 }
          if (protocol.length > 0) opts.protocol = protocol
          if (relKind === 1) opts.maxRetransmits = relVal >>> 0
          if (relKind === 2) opts.maxPacketLifeTime = relVal >>> 0
          if (hasId !== 0) {
            opts.negotiated = true
            opts.id = id >>> 0
          }
          const dc = entry.pc.createDataChannel(label, opts)
          const chId = allocDc()
          wireChannel(pcId, entry, dc, chId)
          return chId
        } catch (err) {
          setLastError(err)
          return 0n
        }
      },

      bw_dc_send: (pcId, chId, isText, dataPtr, dataLen) => {
        const dc = getChannel(getPeer(pcId), chId)
        if (!dc) {
          setLastError('unknown data channel handle')
          return ERR_INVALID
        }
        try {
          if (isText !== 0) {
            dc.send(readString(dataPtr, dataLen))
          } else {
            dc.send(readBytes(dataPtr, dataLen))
          }
          return OK
        } catch (err) {
          setLastError(err)
          return ERR_FAILED
        }
      },

      bw_dc_buffered_amount: (pcId, chId) => {
        const dc = getChannel(getPeer(pcId), chId)
        return dc ? BigInt(dc.bufferedAmount ?? 0) : 0n
      },

      bw_dc_set_low_threshold: (pcId, chId, threshold) => {
        const dc = getChannel(getPeer(pcId), chId)
        if (!dc) {
          setLastError('unknown data channel handle')
          return ERR_INVALID
        }
        try {
          dc.bufferedAmountLowThreshold = Number(threshold)
          return OK
        } catch (err) {
          setLastError(err)
          return ERR_FAILED
        }
      },

      bw_dc_close: (pcId, chId) => {
        const dc = getChannel(getPeer(pcId), chId)
        if (!dc) {
          setLastError('unknown data channel handle')
          return ERR_INVALID
        }
        try {
          dc.close()
          return OK
        } catch (err) {
          setLastError(err)
          return ERR_FAILED
        }
      },

      bw_pc_signaling_state: (pcId) => {
        const entry = getPeer(pcId)
        return entry ? (SIGNALING_CODES[entry.pc.signalingState] ?? 5) : 5
      },

      bw_pc_connection_state: (pcId) => {
        const entry = getPeer(pcId)
        return entry ? (CONNECTION_CODES[entry.pc.connectionState] ?? 5) : 5
      },

      bw_pc_ice_connection_state: (pcId) => {
        const entry = getPeer(pcId)
        return entry ? (ICE_CONNECTION_CODES[entry.pc.iceConnectionState] ?? 6) : 6
      },

      bw_pc_ice_gathering_state: (pcId) => {
        const entry = getPeer(pcId)
        return entry ? (ICE_GATHERING_CODES[entry.pc.iceGatheringState] ?? 0) : 0
      },

      bw_pc_desc_len: (pcId, isLocal) => {
        const entry = getPeer(pcId)
        if (!entry) return 0
        const desc = isLocal !== 0 ? entry.pc.localDescription : entry.pc.remoteDescription
        const encoded = encodeDesc(desc)
        return encoded ? encoded.byteLength + 1 : 0
      },

      bw_pc_desc_copy: (pcId, isLocal, outPtr, outLen) => {
        const entry = getPeer(pcId)
        if (!entry) return ERR_UNAVAILABLE
        const desc = isLocal !== 0 ? entry.pc.localDescription : entry.pc.remoteDescription
        const encoded = encodeDesc(desc)
        if (!encoded) return ERR_INVALID
        if ((outLen >>> 0) < encoded.byteLength) return ERR_INVALID
        writeBytes(outPtr, encoded)
        return OK
      },

      bw_dc_state: (pcId, chId) => {
        const dc = getChannel(getPeer(pcId), chId)
        return dc ? (DC_STATE_CODES[dc.readyState] ?? 0) : 0
      },

      bw_dc_label_len: (pcId, chId) => {
        const dc = getChannel(getPeer(pcId), chId)
        if (!dc) return 0
        return encoder.encode(dc.label ?? '').byteLength + 1
      },

      bw_dc_label_copy: (pcId, chId, outPtr, outLen) => {
        const dc = getChannel(getPeer(pcId), chId)
        if (!dc) return ERR_INVALID
        const bytes = encoder.encode(dc.label ?? '')
        if ((outLen >>> 0) < bytes.byteLength) return ERR_INVALID
        writeBytes(outPtr, bytes)
        return OK
      },

      bw_event_next_len: () => (events.length > 0 ? events[0].byteLength : 0),

      bw_event_next_copy: (outPtr, outLen) => {
        if (events.length === 0) return ERR_INVALID
        const frame = events[0]
        if ((outLen >>> 0) < frame.byteLength) return ERR_INVALID
        writeBytes(outPtr, frame)
        events.shift()
        return OK
      },

      bw_last_error_len: () => lastErrorBytes.byteLength,

      bw_last_error_copy: (outPtr, outLen) => {
        if ((outLen >>> 0) < lastErrorBytes.byteLength) return ERR_INVALID
        writeBytes(outPtr, lastErrorBytes)
        return OK
      },
    },
  }

  return {
    imports,
    attach(instance) {
      if (!instance?.exports?.memory) {
        throw new Error('bloodWebRtc: WASM instance does not export memory')
      }
      memory = instance.exports.memory
    },
    pendingEvents() {
      return events.length
    },
  }
}
