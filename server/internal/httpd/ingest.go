package httpd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Woife5/whats-the-temperature/server/internal/auth"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

type ingestBody struct {
	Temperature *float64 `json:"temperature"`
	Humidity    *float64 `json:"humidity"`
	GasRaw      *int64   `json:"gas_raw"`
	RSSI        *int64   `json:"rssi"`
	FW          *string  `json:"fw"`
}

func validationError(w http.ResponseWriter, field string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "validation", "field": field})
}

func (s *Server) ingest(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxIngestBody))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}

	deviceID := r.Header.Get("X-Device-Id")
	sig := r.Header.Get("X-Signature")
	dev, err := s.store.Device(r.Context(), deviceID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.log.Error("ingest device lookup", "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	secret := dev.IngestSecret
	known := err == nil
	if !known {
		secret = "unknown-device"
	}
	if !auth.VerifySignature(secret, body, sig) || !known {
		s.log.Warn("ingest rejected", "device", deviceID, "known", known)
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var in ingestBody
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&in); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) && te.Field != "" {
			validationError(w, te.Field)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_json")
		return
	}
	switch {
	case in.Temperature == nil || *in.Temperature < -40 || *in.Temperature > 85:
		validationError(w, "temperature")
		return
	case in.Humidity != nil && (*in.Humidity < 0 || *in.Humidity > 100):
		validationError(w, "humidity")
		return
	case in.GasRaw != nil && (*in.GasRaw < 0 || *in.GasRaw > 1023):
		validationError(w, "gas_raw")
		return
	case in.RSSI != nil && (*in.RSSI < -127 || *in.RSSI > 0):
		validationError(w, "rssi")
		return
	case in.FW != nil && (len(*in.FW) == 0 || len(*in.FW) > 32):
		validationError(w, "fw")
		return
	}

	sm := store.Sample{
		TS:          s.Now().Unix(),
		Temperature: *in.Temperature,
		Humidity:    in.Humidity,
		GasRaw:      in.GasRaw,
		RSSI:        in.RSSI,
	}
	if err := s.store.InsertSample(r.Context(), dev.ID, sm, in.FW); err != nil {
		s.log.Error("ingest insert", "device", dev.ID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
