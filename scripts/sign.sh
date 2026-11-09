#!/bin/sh
# Sign a sample body with a device secret and POST it, like the firmware does.
# Usage: scripts/sign.sh DEVICE_ID SECRET [BODY] [URL]
set -eu

if [ $# -lt 2 ]; then
  echo "usage: $0 DEVICE_ID SECRET [BODY] [URL]" >&2
  echo "  BODY default: {\"temperature\":22.41,\"humidity\":47.2,\"gas_raw\":312,\"rssi\":-61,\"fw\":\"dev\"}" >&2
  echo "  URL  default: http://localhost:8080/api/v1/ingest" >&2
  exit 2
fi

device=$1
secret=$2
body=${3:-'{"temperature":22.41,"humidity":47.2,"gas_raw":312,"rssi":-61,"fw":"dev"}'}
url=${4:-http://localhost:8080/api/v1/ingest}

sig=$(printf '%s' "$body" | openssl dgst -sha256 -hmac "$secret" -r | cut -d' ' -f1)

curl -sS -i -X POST "$url" \
  -H 'Content-Type: application/json' \
  -H "X-Device-Id: $device" \
  -H "X-Signature: $sig" \
  --data-binary "$body"
