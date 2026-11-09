package httpd

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

type deviceJSON struct {
	Slug       string `json:"slug"`
	Name       string `json:"name"`
	LastSeenAt *int64 `json:"last_seen_at"`
	Online     bool   `json:"online"`
}

type latestJSON struct {
	TS          int64    `json:"ts"`
	Temperature float64  `json:"temperature"`
	Humidity    *float64 `json:"humidity"`
	GasPPM      *float64 `json:"gas_ppm"`
	RSSI        *int64   `json:"rssi"`
}

type deviceListItem struct {
	deviceJSON
	Latest *latestJSON `json:"latest"`
}

type samplesJSON struct {
	From   int64         `json:"from"`
	To     int64         `json:"to"`
	Step   int64         `json:"step"`
	Points []store.Point `json:"points"`
}

func (s *Server) deviceJSON(d store.Device) deviceJSON {
	online := d.LastSeenAt != nil && s.Now().Unix()-*d.LastSeenAt <= onlineWindow
	return deviceJSON{Slug: d.Slug, Name: d.Name, LastSeenAt: d.LastSeenAt, Online: online}
}

func (s *Server) latest(ctx context.Context, d store.Device) (*latestJSON, error) {
	sm, err := s.store.LatestSample(ctx, d.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &latestJSON{
		TS:          sm.TS,
		Temperature: sm.Temperature,
		Humidity:    sm.Humidity,
		GasPPM:      store.GasPPM(sm, d.R0),
		RSSI:        sm.RSSI,
	}, nil
}

func (s *Server) internalError(w http.ResponseWriter, msg string, err error) {
	s.log.Error(msg, "err", err)
	writeError(w, http.StatusInternalServerError, "internal")
}

func (s *Server) apiDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.store.Devices(r.Context())
	if err != nil {
		s.internalError(w, "list devices", err)
		return
	}
	out := make([]deviceListItem, 0, len(devices))
	for _, d := range devices {
		l, err := s.latest(r.Context(), d)
		if err != nil {
			s.internalError(w, "latest", err)
			return
		}
		out = append(out, deviceListItem{deviceJSON: s.deviceJSON(d), Latest: l})
	}
	writeJSON(w, http.StatusOK, out)
}

type deviceHandler func(http.ResponseWriter, *http.Request, store.Device)

func (s *Server) withDevice(h deviceHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d, err := s.store.DeviceBySlug(r.Context(), r.PathValue("slug"))
		if errors.Is(err, store.ErrNotFound) {
			if isAPI(r.URL.Path) {
				writeError(w, http.StatusNotFound, "not_found")
			} else {
				http.NotFound(w, r)
			}
			return
		}
		if err != nil {
			s.internalError(w, "device by slug", err)
			return
		}
		h(w, r, d)
	})
}

func (s *Server) apiDevice(w http.ResponseWriter, r *http.Request, d store.Device) {
	writeJSON(w, http.StatusOK, s.deviceJSON(d))
}

func (s *Server) apiLatest(w http.ResponseWriter, r *http.Request, d store.Device) {
	l, err := s.latest(r.Context(), d)
	if err != nil {
		s.internalError(w, "latest", err)
		return
	}
	if l == nil {
		writeError(w, http.StatusNotFound, "no_data")
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func queryInt(r *http.Request, name string, required bool) (int64, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return 0, !required
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil
}

func (s *Server) apiSamples(w http.ResponseWriter, r *http.Request, d store.Device) {
	from, ok := queryInt(r, "from", true)
	if !ok {
		validationError(w, "from")
		return
	}
	to, ok := queryInt(r, "to", true)
	if !ok || to <= from {
		validationError(w, "to")
		return
	}
	step, ok := queryInt(r, "step", false)
	if !ok || step < 0 {
		validationError(w, "step")
		return
	}
	if (to-from)/max(step, 60) > store.MaxPoints {
		writeError(w, http.StatusBadRequest, "too_many_points")
		return
	}
	pts, err := s.store.Points(r.Context(), d.ID, from, to, step, d.R0)
	if errors.Is(err, store.ErrTooManyPoints) {
		writeError(w, http.StatusBadRequest, "too_many_points")
		return
	}
	if err != nil {
		s.internalError(w, "samples", err)
		return
	}
	if pts == nil {
		pts = []store.Point{}
	}
	writeJSON(w, http.StatusOK, samplesJSON{From: from, To: to, Step: step, Points: pts})
}
