/* Browser UI host bridge and scalar state slots for blood_webrtc_browser_demo.
 *
 * Keeps demo handle IDs in a fixed scalar table so the Blood code needs no
 * package-level mutable globals and no unsafe pointer casts across WASM calls.
 */
#include <stddef.h>
#include <stdint.h>

enum {
  DEMO_SLOT_COUNT = 16
};

static uint64_t demo_slots[DEMO_SLOT_COUNT];

uint64_t demo_slot_get(uint32_t idx) {
  if (idx >= DEMO_SLOT_COUNT) return 0;
  return demo_slots[idx];
}

void demo_slot_set(uint32_t idx, uint64_t val) {
  if (idx >= DEMO_SLOT_COUNT) return;
  demo_slots[idx] = val;
}

#ifdef __wasm__

extern void *blood_alloc(size_t size, size_t align);
extern void blood_free(void *ptr, size_t size);

#define UI_IMPORT(name) __attribute__((import_module("demo_ui"), import_name(name)))

UI_IMPORT("log") extern void host_ui_log(uint32_t level, const uint8_t *msg, size_t len);
UI_IMPORT("state") extern void host_ui_state(uint32_t role, const uint8_t *key, size_t key_len, const uint8_t *val,
                                             size_t val_len);
UI_IMPORT("signal") extern void host_ui_signal(uint32_t is_offer, const uint8_t *b64, size_t len);
UI_IMPORT("message") extern void host_ui_message(uint32_t role, uint32_t from_local, const uint8_t *msg, size_t len);

/* Input staging buffer populated by JS via exported demo_alloc / demo_in_set. */
static uint8_t *demo_in_buf = NULL;
static size_t demo_in_size = 0;
static size_t demo_in_cap = 0;

void demo_ui_log(uint32_t level, const uint8_t *msg, size_t len) { host_ui_log(level, msg, len); }

void demo_ui_state(uint32_t role, const uint8_t *key, size_t key_len, const uint8_t *val, size_t val_len) {
  host_ui_state(role, key, key_len, val, val_len);
}

void demo_ui_signal(uint32_t is_offer, const uint8_t *b64, size_t len) { host_ui_signal(is_offer, b64, len); }

void demo_ui_message(uint32_t role, uint32_t from_local, const uint8_t *msg, size_t len) {
  host_ui_message(role, from_local, msg, len);
}

uint32_t demo_in_len(void) { return (uint32_t)demo_in_size; }

int32_t demo_in_copy(uint8_t *out, size_t out_len) {
  if (out_len < demo_in_size) return -1;
  for (size_t i = 0; i < demo_in_size; i++) out[i] = demo_in_buf[i];
  return 0;
}

uint32_t demo_in_write(uint32_t len) {
  size_t need = (size_t)len;
  if (need > demo_in_cap) {
    if (demo_in_buf != NULL) blood_free(demo_in_buf, demo_in_cap);
    demo_in_buf = need == 0 ? NULL : (uint8_t *)blood_alloc(need, 1);
    demo_in_cap = demo_in_buf == NULL ? 0 : need;
    if (demo_in_buf == NULL && need > 0) {
      demo_in_size = 0;
      return 0;
    }
  }
  demo_in_size = need;
  return (uint32_t)(uintptr_t)demo_in_buf;
}

#else

void demo_ui_log(uint32_t level, const uint8_t *msg, size_t len) {
  (void)level;
  (void)msg;
  (void)len;
}

void demo_ui_state(uint32_t role, const uint8_t *key, size_t key_len, const uint8_t *val, size_t val_len) {
  (void)role;
  (void)key;
  (void)key_len;
  (void)val;
  (void)val_len;
}

void demo_ui_signal(uint32_t is_offer, const uint8_t *b64, size_t len) {
  (void)is_offer;
  (void)b64;
  (void)len;
}

void demo_ui_message(uint32_t role, uint32_t from_local, const uint8_t *msg, size_t len) {
  (void)role;
  (void)from_local;
  (void)msg;
  (void)len;
}

uint32_t demo_in_len(void) { return 0; }

int32_t demo_in_copy(uint8_t *out, size_t out_len) {
  (void)out;
  (void)out_len;
  return -1;
}

uint32_t demo_in_write(uint32_t len) {
  (void)len;
  return 0;
}

#endif
