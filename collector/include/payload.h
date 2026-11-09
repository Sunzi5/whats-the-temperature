// Pure helpers without Arduino dependencies (also compiled natively for testing).
#pragma once

#include <stddef.h>
#include <stdint.h>
#include <stdio.h>

// Writes the ingest JSON body. gas_raw < 0 omits the field.
// Returns the body length, or -1 if it did not fit.
inline int formatBody(char *buf, size_t size, float temperature, float humidity,
                      int gasRaw, int rssi, const char *fw) {
  int n;
  if (gasRaw >= 0) {
    n = snprintf(buf, size,
                 "{\"temperature\":%.2f,\"humidity\":%.1f,\"gas_raw\":%d,\"rssi\":%d,\"fw\":\"%s\"}",
                 temperature, humidity, gasRaw, rssi, fw);
  } else {
    n = snprintf(buf, size,
                 "{\"temperature\":%.2f,\"humidity\":%.1f,\"rssi\":%d,\"fw\":\"%s\"}",
                 temperature, humidity, rssi, fw);
  }
  return (n < 0 || (size_t)n >= size) ? -1 : n;
}

// Lowercase hex; out must hold 2 * len + 1 bytes.
inline void toHex(const uint8_t *in, size_t len, char *out) {
  static const char digits[] = "0123456789abcdef";
  for (size_t i = 0; i < len; i++) {
    out[2 * i] = digits[in[i] >> 4];
    out[2 * i + 1] = digits[in[i] & 0x0f];
  }
  out[2 * len] = '\0';
}
