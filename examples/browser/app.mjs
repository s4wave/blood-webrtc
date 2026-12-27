// app.mjs loads demo.wasm, wires blood_webrtc_wasm's WebRTC host imports and
// thin DOM callbacks, and exposes button handlers for index.html.

import { createBloodWebRtc } from '../../wasm/webrtc.mjs'

const encoder = new TextEncoder()
const decoder = new TextDecoder()

const $ = (id) => document.getElementById(id)

function appendLine(containerId, text, cls = '') {
  const el = $(containerId)
  const row = document.createElement('div')
  row.className = `line ${cls}`.trim()
  row.textContent = text
  el.appendChild(row)
  el.scrollTop = el.scrollHeight
}

function setBadge(id, value) {
  const el = $(id)
  if (!el) return
  el.textContent = value
  el.dataset.state = value
}

function roleLabel(role) {
  if (role === 1) return 'offerer'
  if (role === 2) return 'answerer'
  return 'manual'
}

function readMemString(memory, ptr, len) {
  if ((len >>> 0) === 0) return ''
  return decoder.decode(new Uint8Array(memory.buffer, ptr >>> 0, len >>> 0))
}

function stageInput(exports, text) {
  const bytes = encoder.encode(text)
  const ptr = exports.demo_input_alloc(bytes.byteLength)
  if (bytes.byteLength > 0) {
    new Uint8Array(exports.memory.buffer, ptr >>> 0, bytes.byteLength).set(bytes)
  }
}

async function boot() {
  const statusEl = $('wasm-status')
  let instance = null

  const webrtc = createBloodWebRtc({
    onEvent: () => {
      if (instance) instance.exports.demo_drain_events()
    },
  })

  const uiImports = {
    demo_ui: {
      log: (level, ptr, len) => {
        const msg = readMemString(instance.exports.memory, ptr, len)
        const cls = level === 2 ? 'err' : level === 1 ? 'warn' : 'info'
        appendLine('event-log', msg, cls)
      },
      state: (role, keyPtr, keyLen, valPtr, valLen) => {
        const key = readMemString(instance.exports.memory, keyPtr, keyLen)
        const val = readMemString(instance.exports.memory, valPtr, valLen)
        setBadge(`state-${roleLabel(role)}-${key}`, val)
      },
      signal: (isOffer, ptr, len) => {
        const b64 = readMemString(instance.exports.memory, ptr, len)
        $('manual-local-signal').value = b64
        appendLine('event-log', `local ${isOffer ? 'offer' : 'answer'} ready (${b64.length} chars)`, 'info')
      },
      message: (role, fromLocal, ptr, len) => {
        const text = readMemString(instance.exports.memory, ptr, len)
        const who = role === 3 ? (fromLocal ? 'you' : 'remote') : `${roleLabel(role)} ${fromLocal ? 'sent' : 'recv'}`
        const target = role === 3 ? 'manual-messages' : 'loopback-messages'
        appendLine(target, `${who}: ${text}`, fromLocal ? 'sent' : 'recv')
      },
    },
  }

  try {
    const resp = await fetch('./demo.wasm')
    if (!resp.ok) throw new Error(`failed to fetch demo.wasm: HTTP ${resp.status}`)
    const bytes = await resp.arrayBuffer()
    const loaded = await WebAssembly.instantiate(bytes, {
      ...webrtc.imports,
      ...uiImports,
    })
    instance = loaded.instance
    webrtc.attach(instance)
    instance.exports.__wasm_call_ctors?.()

    statusEl.textContent = `ready (${(bytes.byteLength / 1024).toFixed(1)} KiB)`
    statusEl.dataset.state = 'open'
    wireControls(instance.exports)
  } catch (err) {
    statusEl.textContent = `load failed: ${err.message}`
    statusEl.dataset.state = 'failed'
    appendLine('event-log', `boot error: ${err.message}`, 'err')
  }
}

function wireControls(exports) {
  $('btn-loop-start').addEventListener('click', () => {
    $('loopback-messages').innerHTML = ''
    exports.demo_loopback_start()
    exports.demo_drain_events()
  })

  $('btn-loop-send').addEventListener('click', () => {
    const input = $('loop-input')
    stageInput(exports, input.value)
    exports.demo_loopback_send()
    exports.demo_drain_events()
  })

  $('btn-loop-close').addEventListener('click', () => {
    exports.demo_loopback_close()
    exports.demo_drain_events()
  })

  $('btn-manual-offer').addEventListener('click', () => {
    $('manual-messages').innerHTML = ''
    $('manual-local-signal').value = ''
    stageInput(exports, $('manual-stun').value)
    exports.demo_manual_create_offer()
    exports.demo_drain_events()
  })

  $('btn-manual-accept-offer').addEventListener('click', () => {
    $('manual-messages').innerHTML = ''
    $('manual-local-signal').value = ''
    stageInput(exports, $('manual-remote-signal').value)
    exports.demo_manual_accept_offer()
    exports.demo_drain_events()
  })

  $('btn-manual-accept-answer').addEventListener('click', () => {
    stageInput(exports, $('manual-remote-signal').value)
    exports.demo_manual_accept_answer()
    exports.demo_drain_events()
  })

  $('btn-manual-send').addEventListener('click', () => {
    const input = $('manual-input')
    stageInput(exports, input.value)
    exports.demo_manual_send()
    exports.demo_drain_events()
  })

  $('btn-manual-close').addEventListener('click', () => {
    exports.demo_manual_close()
    exports.demo_drain_events()
  })

  $('btn-copy-local').addEventListener('click', async () => {
    const val = $('manual-local-signal').value
    if (!val) return
    try {
      await navigator.clipboard.writeText(val)
      appendLine('event-log', 'copied local signal to clipboard', 'info')
    } catch {
      $('manual-local-signal').select()
      appendLine('event-log', 'selected local signal for manual copy', 'warn')
    }
  })
}

boot()
