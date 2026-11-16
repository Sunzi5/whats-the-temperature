// On-board LED patterns, driven by a Ticker so they keep running during blocking calls.
#pragma once

namespace led {

void begin();
void searching();     // slow blink until the next call to pulse() or off()
void pulse(int n);    // n short blinks, 2 = upload or sensor failing
void off();

}  // namespace led
