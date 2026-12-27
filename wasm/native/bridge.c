/* WebAssembly bridge for blood_webrtc_wasm.
 *
 * On wasm32-unknown-unknown, every symbol forwards directly to the
 * "blood_webrtc" host import module implemented by wasm/webrtc.mjs over the
 * browser's native RTCPeerConnection and RTCDataChannel APIs. No JSPI or
 * POSIX headers are required.
 *
 * On native targets (for `blood check` and `blood test`), functions return
 * BW_ERR_UNAVAILABLE / 0 so unit tests run cleanly without a browser runtime.
 */
#include <stddef.h>
#include <stdint.h>

enum {
  BW_OK = 0,
  BW_ERR_UNAVAILABLE = -1,
  BW_ERR_INVALID = -2,
  BW_ERR_FAILED = -3
};

#ifdef __wasm__

#define BW_IMPORT(name) __attribute__((import_module("blood_webrtc"), import_name(name)))

BW_IMPORT("bw_pc_new") extern uint32_t host_pc_new(const uint8_t *cfg, size_t cfg_len);
BW_IMPORT("bw_pc_close") extern void host_pc_close(uint32_t pc);
BW_IMPORT("bw_pc_free") extern void host_pc_free(uint32_t pc);
BW_IMPORT("bw_pc_create_offer")
extern uint64_t host_pc_create_offer(uint32_t pc, uint32_t ice_restart, uint32_t recv_audio, uint32_t recv_video);
BW_IMPORT("bw_pc_create_answer") extern uint64_t host_pc_create_answer(uint32_t pc);
BW_IMPORT("bw_pc_set_local_desc")
extern uint64_t host_pc_set_local_desc(uint32_t pc, uint32_t sdp_type, const uint8_t *sdp, size_t sdp_len);
BW_IMPORT("bw_pc_set_remote_desc")
extern uint64_t host_pc_set_remote_desc(uint32_t pc, uint32_t sdp_type, const uint8_t *sdp, size_t sdp_len);
BW_IMPORT("bw_pc_add_ice_candidate")
extern uint64_t host_pc_add_ice_candidate(uint32_t pc, const uint8_t *cand, size_t cand_len, const uint8_t *mid,
                                          size_t mid_len, uint32_t has_mline, uint32_t mline, const uint8_t *ufrag,
                                          size_t ufrag_len);
BW_IMPORT("bw_pc_create_dc")
extern uint64_t host_pc_create_dc(uint32_t pc, const uint8_t *label, size_t label_len, const uint8_t *proto,
                                  size_t proto_len, uint32_t ordered, uint32_t rel_kind, uint32_t rel_val,
                                  uint32_t has_id, uint32_t id);
BW_IMPORT("bw_dc_send")
extern int32_t host_dc_send(uint32_t pc, uint64_t ch, uint32_t is_text, const uint8_t *data, size_t data_len);
BW_IMPORT("bw_dc_buffered_amount") extern uint64_t host_dc_buffered_amount(uint32_t pc, uint64_t ch);
BW_IMPORT("bw_dc_set_low_threshold")
extern int32_t host_dc_set_low_threshold(uint32_t pc, uint64_t ch, uint64_t threshold);
BW_IMPORT("bw_dc_close") extern int32_t host_dc_close(uint32_t pc, uint64_t ch);
BW_IMPORT("bw_pc_signaling_state") extern uint32_t host_pc_signaling_state(uint32_t pc);
BW_IMPORT("bw_pc_connection_state") extern uint32_t host_pc_connection_state(uint32_t pc);
BW_IMPORT("bw_pc_ice_connection_state") extern uint32_t host_pc_ice_connection_state(uint32_t pc);
BW_IMPORT("bw_pc_ice_gathering_state") extern uint32_t host_pc_ice_gathering_state(uint32_t pc);
BW_IMPORT("bw_pc_desc_len") extern uint32_t host_pc_desc_len(uint32_t pc, uint32_t is_local);
BW_IMPORT("bw_pc_desc_copy")
extern int32_t host_pc_desc_copy(uint32_t pc, uint32_t is_local, uint8_t *out, size_t out_len);
BW_IMPORT("bw_dc_state") extern uint32_t host_dc_state(uint32_t pc, uint64_t ch);
BW_IMPORT("bw_dc_label_len") extern uint32_t host_dc_label_len(uint32_t pc, uint64_t ch);
BW_IMPORT("bw_dc_label_copy")
extern int32_t host_dc_label_copy(uint32_t pc, uint64_t ch, uint8_t *out, size_t out_len);
BW_IMPORT("bw_event_next_len") extern uint32_t host_event_next_len(void);
BW_IMPORT("bw_event_next_copy") extern int32_t host_event_next_copy(uint8_t *out, size_t out_len);
BW_IMPORT("bw_last_error_len") extern uint32_t host_last_error_len(void);
BW_IMPORT("bw_last_error_copy") extern int32_t host_last_error_copy(uint8_t *out, size_t out_len);

uint32_t bw_pc_new(const uint8_t *cfg, size_t cfg_len) { return host_pc_new(cfg, cfg_len); }
void bw_pc_close(uint32_t pc) { host_pc_close(pc); }
void bw_pc_free(uint32_t pc) { host_pc_free(pc); }

uint64_t bw_pc_create_offer(uint32_t pc, uint32_t ice_restart, uint32_t recv_audio, uint32_t recv_video) {
  return host_pc_create_offer(pc, ice_restart, recv_audio, recv_video);
}

uint64_t bw_pc_create_answer(uint32_t pc) { return host_pc_create_answer(pc); }

uint64_t bw_pc_set_local_desc(uint32_t pc, uint32_t sdp_type, const uint8_t *sdp, size_t sdp_len) {
  return host_pc_set_local_desc(pc, sdp_type, sdp, sdp_len);
}

uint64_t bw_pc_set_remote_desc(uint32_t pc, uint32_t sdp_type, const uint8_t *sdp, size_t sdp_len) {
  return host_pc_set_remote_desc(pc, sdp_type, sdp, sdp_len);
}

uint64_t bw_pc_add_ice_candidate(uint32_t pc, const uint8_t *cand, size_t cand_len, const uint8_t *mid, size_t mid_len,
                                 uint32_t has_mline, uint32_t mline, const uint8_t *ufrag, size_t ufrag_len) {
  return host_pc_add_ice_candidate(pc, cand, cand_len, mid, mid_len, has_mline, mline, ufrag, ufrag_len);
}

uint64_t bw_pc_create_dc(uint32_t pc, const uint8_t *label, size_t label_len, const uint8_t *proto, size_t proto_len,
                         uint32_t ordered, uint32_t rel_kind, uint32_t rel_val, uint32_t has_id, uint32_t id) {
  return host_pc_create_dc(pc, label, label_len, proto, proto_len, ordered, rel_kind, rel_val, has_id, id);
}

int32_t bw_dc_send(uint32_t pc, uint64_t ch, uint32_t is_text, const uint8_t *data, size_t data_len) {
  return host_dc_send(pc, ch, is_text, data, data_len);
}

uint64_t bw_dc_buffered_amount(uint32_t pc, uint64_t ch) { return host_dc_buffered_amount(pc, ch); }

int32_t bw_dc_set_low_threshold(uint32_t pc, uint64_t ch, uint64_t threshold) {
  return host_dc_set_low_threshold(pc, ch, threshold);
}

int32_t bw_dc_close(uint32_t pc, uint64_t ch) { return host_dc_close(pc, ch); }
uint32_t bw_pc_signaling_state(uint32_t pc) { return host_pc_signaling_state(pc); }
uint32_t bw_pc_connection_state(uint32_t pc) { return host_pc_connection_state(pc); }
uint32_t bw_pc_ice_connection_state(uint32_t pc) { return host_pc_ice_connection_state(pc); }
uint32_t bw_pc_ice_gathering_state(uint32_t pc) { return host_pc_ice_gathering_state(pc); }
uint32_t bw_pc_desc_len(uint32_t pc, uint32_t is_local) { return host_pc_desc_len(pc, is_local); }

int32_t bw_pc_desc_copy(uint32_t pc, uint32_t is_local, uint8_t *out, size_t out_len) {
  return host_pc_desc_copy(pc, is_local, out, out_len);
}

uint32_t bw_dc_state(uint32_t pc, uint64_t ch) { return host_dc_state(pc, ch); }
uint32_t bw_dc_label_len(uint32_t pc, uint64_t ch) { return host_dc_label_len(pc, ch); }

int32_t bw_dc_label_copy(uint32_t pc, uint64_t ch, uint8_t *out, size_t out_len) {
  return host_dc_label_copy(pc, ch, out, out_len);
}

uint32_t bw_event_next_len(void) { return host_event_next_len(); }
int32_t bw_event_next_copy(uint8_t *out, size_t out_len) { return host_event_next_copy(out, out_len); }
uint32_t bw_last_error_len(void) { return host_last_error_len(); }
int32_t bw_last_error_copy(uint8_t *out, size_t out_len) { return host_last_error_copy(out, out_len); }

#else

static const char bw_unavail_msg[] = "browser WebRTC bindings require wasm32-unknown-unknown";

uint32_t bw_pc_new(const uint8_t *cfg, size_t cfg_len) {
  (void)cfg;
  (void)cfg_len;
  return 0;
}

void bw_pc_close(uint32_t pc) { (void)pc; }
void bw_pc_free(uint32_t pc) { (void)pc; }

uint64_t bw_pc_create_offer(uint32_t pc, uint32_t ice_restart, uint32_t recv_audio, uint32_t recv_video) {
  (void)pc;
  (void)ice_restart;
  (void)recv_audio;
  (void)recv_video;
  return 0;
}

uint64_t bw_pc_create_answer(uint32_t pc) {
  (void)pc;
  return 0;
}

uint64_t bw_pc_set_local_desc(uint32_t pc, uint32_t sdp_type, const uint8_t *sdp, size_t sdp_len) {
  (void)pc;
  (void)sdp_type;
  (void)sdp;
  (void)sdp_len;
  return 0;
}

uint64_t bw_pc_set_remote_desc(uint32_t pc, uint32_t sdp_type, const uint8_t *sdp, size_t sdp_len) {
  (void)pc;
  (void)sdp_type;
  (void)sdp;
  (void)sdp_len;
  return 0;
}

uint64_t bw_pc_add_ice_candidate(uint32_t pc, const uint8_t *cand, size_t cand_len, const uint8_t *mid, size_t mid_len,
                                 uint32_t has_mline, uint32_t mline, const uint8_t *ufrag, size_t ufrag_len) {
  (void)pc;
  (void)cand;
  (void)cand_len;
  (void)mid;
  (void)mid_len;
  (void)has_mline;
  (void)mline;
  (void)ufrag;
  (void)ufrag_len;
  return 0;
}

uint64_t bw_pc_create_dc(uint32_t pc, const uint8_t *label, size_t label_len, const uint8_t *proto, size_t proto_len,
                         uint32_t ordered, uint32_t rel_kind, uint32_t rel_val, uint32_t has_id, uint32_t id) {
  (void)pc;
  (void)label;
  (void)label_len;
  (void)proto;
  (void)proto_len;
  (void)ordered;
  (void)rel_kind;
  (void)rel_val;
  (void)has_id;
  (void)id;
  return 0;
}

int32_t bw_dc_send(uint32_t pc, uint64_t ch, uint32_t is_text, const uint8_t *data, size_t data_len) {
  (void)pc;
  (void)ch;
  (void)is_text;
  (void)data;
  (void)data_len;
  return BW_ERR_UNAVAILABLE;
}

uint64_t bw_dc_buffered_amount(uint32_t pc, uint64_t ch) {
  (void)pc;
  (void)ch;
  return 0;
}

int32_t bw_dc_set_low_threshold(uint32_t pc, uint64_t ch, uint64_t threshold) {
  (void)pc;
  (void)ch;
  (void)threshold;
  return BW_ERR_UNAVAILABLE;
}

int32_t bw_dc_close(uint32_t pc, uint64_t ch) {
  (void)pc;
  (void)ch;
  return BW_ERR_UNAVAILABLE;
}

uint32_t bw_pc_signaling_state(uint32_t pc) {
  (void)pc;
  return 5; /* Closed */
}

uint32_t bw_pc_connection_state(uint32_t pc) {
  (void)pc;
  return 5; /* Closed */
}

uint32_t bw_pc_ice_connection_state(uint32_t pc) {
  (void)pc;
  return 6; /* Closed */
}

uint32_t bw_pc_ice_gathering_state(uint32_t pc) {
  (void)pc;
  return 0; /* New */
}

uint32_t bw_pc_desc_len(uint32_t pc, uint32_t is_local) {
  (void)pc;
  (void)is_local;
  return 0;
}

int32_t bw_pc_desc_copy(uint32_t pc, uint32_t is_local, uint8_t *out, size_t out_len) {
  (void)pc;
  (void)is_local;
  (void)out;
  (void)out_len;
  return BW_ERR_UNAVAILABLE;
}

uint32_t bw_dc_state(uint32_t pc, uint64_t ch) {
  (void)pc;
  (void)ch;
  return 0;
}

uint32_t bw_dc_label_len(uint32_t pc, uint64_t ch) {
  (void)pc;
  (void)ch;
  return 0;
}

int32_t bw_dc_label_copy(uint32_t pc, uint64_t ch, uint8_t *out, size_t out_len) {
  (void)pc;
  (void)ch;
  (void)out;
  (void)out_len;
  return BW_ERR_UNAVAILABLE;
}

uint32_t bw_event_next_len(void) { return 0; }

int32_t bw_event_next_copy(uint8_t *out, size_t out_len) {
  (void)out;
  (void)out_len;
  return BW_ERR_UNAVAILABLE;
}

uint32_t bw_last_error_len(void) { return (uint32_t)(sizeof(bw_unavail_msg) - 1); }

int32_t bw_last_error_copy(uint8_t *out, size_t out_len) {
  size_t need = sizeof(bw_unavail_msg) - 1;
  if (out_len < need) return BW_ERR_INVALID;
  for (size_t i = 0; i < need; i++) out[i] = (uint8_t)bw_unavail_msg[i];
  return BW_OK;
}

#endif
