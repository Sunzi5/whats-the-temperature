#include "led.h"

#include <Arduino.h>
#include <Ticker.h>

namespace led {
namespace {

constexpr unsigned kTickMs = 100;
constexpr unsigned kSlowHalfPeriodTicks = 5;  // 0.5 s on, 0.5 s off

Ticker ticker;
volatile bool blinking = false;  // slow blink mode
volatile int steps = 0;          // remaining pulse half-steps (on, off, on, off, ...)
volatile unsigned counter = 0;

// On-board LED is active low.
void set(bool on) { digitalWrite(LED_BUILTIN, on ? LOW : HIGH); }

void tick() {
  if (steps > 0) {
    steps = steps - 1;
    set(steps % 2 == 1);
    return;
  }
  if (blinking) {
    counter = counter + 1;
    if (counter >= kSlowHalfPeriodTicks) {
      counter = 0;
      set(digitalRead(LED_BUILTIN) == HIGH);
    }
  }
}

}  // namespace

void begin() {
  pinMode(LED_BUILTIN, OUTPUT);
  set(false);
  ticker.attach_ms(kTickMs, tick);
}

void searching() {
  steps = 0;
  blinking = true;
}

void pulse(int n) {
  blinking = false;
  set(false);
  steps = 2 * n;
}

void off() {
  blinking = false;
  steps = 0;
  set(false);
}

}  // namespace led
