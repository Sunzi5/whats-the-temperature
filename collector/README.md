# Collector

ESP8266 firmware that measures temperature, humidity and raw air quality and POSTs a signed sample to the server every 60 s (plain HTTP, HMAC-SHA256 over the body, see `PLAN.md` §4.2).

## Parts

- Wemos D1 mini (ESP8266) + USB power supply (always on)
- GY-21 (HTU21D/SHT21) temperature/humidity module
- AZ-Delivery MQ-135 gas sensor module
- 180 kΩ resistor
- Enclosure (see below)

## Wiring

| From        | To                         |
| ----------- | -------------------------- |
| GY-21 VIN   | 3V3                        |
| GY-21 GND   | GND                        |
| GY-21 SDA   | D2                         |
| GY-21 SCL   | D1                         |
| MQ-135 VCC  | 5V (the heater needs 5 V)  |
| MQ-135 GND  | GND                        |
| MQ-135 AO   | 180 kΩ in series → A0      |

The 180 kΩ plus the D1 mini's on-board divider gives ≈ 5 V full scale on A0. The module's load resistor value does not matter (it cancels out in `Rs/R0`). MQ-135 DO is unused.

## Enclosure

3D-printed, TBD after the prototype. Rules: the MQ-135 heater dissipates ~0.8 W, so keep the GY-21 thermally separated (outside the case, or below and away from the MQ-135) and vent the enclosure.

## Build, flash, monitor

Needs [PlatformIO](https://platformio.org/) and `include/secrets.h` (the build fails with a clear error without it).

```sh
pio run                    # build
pio run -t upload          # flash over USB
pio device monitor         # serial log, 115200 baud
```

## Provisioning a device (owner)

1. On the server: `wtt device create --id wtt-a3f9 --slug alice --name "Alice's room"`. It prints the `DEVICE_ID`/`DEVICE_SECRET` defines.
2. `cp include/secrets.h.example include/secrets.h`, paste the defines, set `API_HOST` (and `API_PORT` if not 80), and fill `WIFI_NETWORKS`: the friend's network first, the owner's guest network last.
3. Flash. Keep a copy of that `secrets.h` per device outside the repo (`include/secrets.h` is gitignored).

## Burn-in and calibration (owner)

1. Run the device ≥ 48 h on the owner's network (normal firmware, nothing special).
2. Air the room well (or put the device outdoors) for ~30 min, then `wtt device calibrate --id <id> --from <time> --to <time>` over that window.
3. Hand over. No calibration at the friend's place.
4. If values drift later: the friend airs the room for ~30 min and says when; run `wtt device calibrate` over that window remotely. No reflash.

After a power-on, the device omits the air-quality value for the first 10 minutes while the MQ-135 heater warms up.

## LED (for friends)

| LED                            | Meaning                                    |
| ------------------------------ | ------------------------------------------ |
| Slow blink (1 s)               | Looking for WiFi                           |
| One short blink per minute     | All good, sample uploaded                  |
| Double blink per minute        | Connected, but uploads (or sensor) failing |

The device restarts by itself after repeated failures and once a day. Unplugging it is always safe.

**If your WiFi changes (new router, SSID or password), tell the owner.** The WiFi is compiled into the firmware, so the device has to be reflashed.

## Testing against a laptop

Run the server locally (`WTT_DEV=true WTT_DB_PATH=./dev.db go run ./cmd/wtt serve` in `server/`), create the device in that DB, and set `API_HOST` to the laptop's LAN IP and `API_PORT` to `8080`. The serial monitor shows every sample body and the upload result (never the secret or the signature).
