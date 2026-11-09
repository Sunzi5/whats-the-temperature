package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Woife5/whats-the-temperature/server/internal/auth"
	"github.com/Woife5/whats-the-temperature/server/internal/config"
	"github.com/Woife5/whats-the-temperature/server/internal/mq135"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

type cli struct {
	st  *store.Store
	out io.Writer
	cfg config.Config
}

func notFound(err error, what string) error {
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%s not found", what)
	}
	return err
}

func (c *cli) device(ctx context.Context, sub string, args []string) error {
	var id, slug, name, from, to, r0 string
	err := parseFlags("device "+sub, args, func(fs *flag.FlagSet) {
		fs.StringVar(&id, "id", "", "device id")
		switch sub {
		case "create":
			fs.StringVar(&slug, "slug", "", "URL slug")
			fs.StringVar(&name, "name", "", "display name")
		case "set-slug":
			fs.StringVar(&slug, "slug", "", "URL slug")
		case "calibrate":
			fs.StringVar(&from, "from", "", "start of fresh-air window")
			fs.StringVar(&to, "to", "", "end of fresh-air window")
		case "set-r0":
			fs.StringVar(&r0, "r0", "", "R0 value")
		}
	})
	if err != nil {
		return err
	}
	if sub != "list" {
		if err := required("id", id); err != nil {
			return err
		}
	}

	switch sub {
	case "create":
		if err := required("slug", slug, "name", name); err != nil {
			return err
		}
		if !store.ValidDeviceID(id) {
			return errors.New("invalid id: use [A-Za-z0-9_-], at most 64 characters")
		}
		if !store.ValidSlug(slug) {
			return errors.New("invalid slug: use [a-z0-9-]{2,32}")
		}
		secret := auth.GenerateSecret()
		err := c.st.CreateDevice(ctx, store.Device{ID: id, Slug: slug, Name: name, IngestSecret: secret, CreatedAt: time.Now().Unix()})
		if errors.Is(err, store.ErrConflict) {
			return errors.New("id or slug already in use")
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(c.out, "Device %s created. Put this into collector/include/secrets.h:\n\n", id)
		c.printDefines(id, secret)
		return nil

	case "list":
		devices, err := c.st.Devices(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSLUG\tNAME\tLAST SEEN\tFW\tR0")
		for _, d := range devices {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", d.ID, d.Slug, d.Name, fmtTime(d.LastSeenAt), deref(d.FWVersion), fmtFloat(d.R0))
		}
		return tw.Flush()

	case "set-slug":
		if err := required("slug", slug); err != nil {
			return err
		}
		if !store.ValidSlug(slug) {
			return errors.New("invalid slug: use [a-z0-9-]{2,32}")
		}
		err := c.st.SetSlug(ctx, id, slug)
		if errors.Is(err, store.ErrConflict) {
			return errors.New("slug already in use")
		}
		if err != nil {
			return notFound(err, "device")
		}
		fmt.Fprintf(c.out, "Device %s is now at /d/%s/\n", id, slug)
		return nil

	case "delete":
		if err := c.st.DeleteDevice(ctx, id); err != nil {
			return notFound(err, "device")
		}
		fmt.Fprintf(c.out, "Device %s and all its samples deleted.\n", id)
		return nil

	case "rotate-secret":
		secret := auth.GenerateSecret()
		if err := c.st.SetSecret(ctx, id, secret); err != nil {
			return notFound(err, "device")
		}
		fmt.Fprintf(c.out, "New secret for %s. Reflash the collector with:\n\n", id)
		c.printDefines(id, secret)
		return nil

	case "calibrate":
		if err := required("from", from, "to", to); err != nil {
			return err
		}
		f, err := parseTime(from)
		if err != nil {
			return fmt.Errorf("--from: %w", err)
		}
		t, err := parseTime(to)
		if err != nil {
			return fmt.Errorf("--to: %w", err)
		}
		if t <= f {
			return errors.New("--to must be after --from")
		}
		if _, err := c.st.Device(ctx, id); err != nil {
			return notFound(err, "device")
		}
		samples, err := c.st.Samples(ctx, id, f, t, -1)
		if err != nil {
			return err
		}
		var readings []mq135.Reading
		for _, s := range samples {
			if s.GasRaw != nil && s.Humidity != nil {
				readings = append(readings, mq135.Reading{Raw: int(*s.GasRaw), Temperature: s.Temperature, Humidity: *s.Humidity})
			}
		}
		v, err := mq135.Calibrate(readings)
		if err != nil {
			return fmt.Errorf("no samples with gas_raw and humidity between %s and %s", fmtTime(&f), fmtTime(&t))
		}
		if err := c.st.SetR0(ctx, id, v); err != nil {
			return notFound(err, "device")
		}
		fmt.Fprintf(c.out, "R0 of %s set to %.4f (median of %d samples).\n", id, v, len(readings))
		return nil

	case "set-r0":
		v, err := strconv.ParseFloat(r0, 64)
		if err != nil || v <= 0 || math.IsInf(v, 0) {
			return errors.New("--r0 must be a positive number")
		}
		if err := c.st.SetR0(ctx, id, v); err != nil {
			return notFound(err, "device")
		}
		fmt.Fprintf(c.out, "R0 of %s set to %g.\n", id, v)
		return nil
	}
	return errUsage
}

func (c *cli) printDefines(id, secret string) {
	fmt.Fprintf(c.out, "#define DEVICE_ID     %q\n#define DEVICE_SECRET %q\n", id, secret)
}

func (c *cli) user(ctx context.Context, sub string, args []string) error {
	var username string
	err := parseFlags("user "+sub, args, func(fs *flag.FlagSet) {
		if sub != "list" {
			fs.StringVar(&username, "username", "", "username")
		}
	})
	if err != nil {
		return err
	}
	if sub != "list" {
		if err := required("username", username); err != nil {
			return err
		}
	}
	username = strings.ToLower(username)

	switch sub {
	case "create", "set-password":
		if sub == "create" && !store.ValidUsername(username) {
			return errors.New("invalid username: use [a-z0-9_.-]{2,32}")
		}
		password := auth.GeneratePassword()
		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		if sub == "create" {
			err = c.st.CreateUser(ctx, username, hash, time.Now().Unix())
			if errors.Is(err, store.ErrConflict) {
				return errors.New("user already exists")
			}
		} else {
			err = c.st.SetPasswordHash(ctx, username, hash)
		}
		if err != nil {
			return notFound(err, "user")
		}
		fmt.Fprintf(c.out, "Username: %s\nPassword: %s\n", username, password)
		return nil

	case "list":
		users, err := c.st.Users(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "USERNAME\tCREATED")
		for _, u := range users {
			fmt.Fprintf(tw, "%s\t%s\n", u.Username, fmtTime(&u.CreatedAt))
		}
		return tw.Flush()

	case "logout-all":
		n, err := c.st.DeleteUserSessions(ctx, username)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.out, "Deleted %d session(s) of %s.\n", n, username)
		return nil

	case "delete":
		if err := c.st.DeleteUser(ctx, username); err != nil {
			return notFound(err, "user")
		}
		fmt.Fprintf(c.out, "User %s deleted.\n", username)
		return nil
	}
	return errUsage
}

func (c *cli) seed(ctx context.Context, args []string) error {
	var id string
	var days int
	err := parseFlags("samples seed", args, func(fs *flag.FlagSet) {
		fs.StringVar(&id, "device", "", "device id")
		fs.IntVar(&days, "days", 7, "days of history")
	})
	if err != nil {
		return err
	}
	if err := required("device", id); err != nil {
		return err
	}
	if days < 1 || days > 400 {
		return errors.New("--days must be between 1 and 400")
	}
	abs, err := filepath.Abs(c.cfg.DBPath)
	if err != nil {
		return err
	}
	if abs == "/data" || strings.HasPrefix(abs, "/data/") {
		return errors.New("refusing to seed a database under /data (production)")
	}
	d, err := c.st.Device(ctx, id)
	if err != nil {
		return notFound(err, "device")
	}
	r0 := 76.63
	if d.R0 != nil {
		r0 = *d.R0
	} else if err := c.st.SetR0(ctx, id, r0); err != nil {
		return err
	}

	now := time.Now().Unix() / 60 * 60
	start := now - int64(days)*86400
	rng := rand.New(rand.NewPCG(uint64(now), 42))
	var n int
	for ts := start; ts < now; ts += 60 {
		day := 2 * math.Pi * float64(ts%86400) / 86400
		temp := 21 + 2*math.Sin(day-math.Pi/2) + rng.NormFloat64()*0.1
		hum := 45 + 8*math.Cos(day) + rng.NormFloat64()*0.5
		ppm := 600 + 400*math.Max(0, math.Sin(day-math.Pi/3)) + rng.NormFloat64()*20
		raw := int64(mq135.RawForPPM(ppm, temp, hum, r0))
		rssi := int64(-60 + rng.IntN(10))
		sm := store.Sample{TS: ts, Temperature: round2(temp), Humidity: ptr(round2(hum)), GasRaw: &raw, RSSI: &rssi}
		if err := c.st.InsertSample(ctx, id, sm, ptr("seed")); err != nil {
			return err
		}
		n++
	}
	fmt.Fprintf(c.out, "Inserted %d samples for %s.\n", n, id)
	return nil
}

func ptr[T any](v T) *T { return &v }

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func parseTime(s string) (int64, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Unix(), nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Unix(), nil
		}
	}
	return 0, fmt.Errorf("cannot parse time %q", s)
}

func fmtTime(ts *int64) string {
	if ts == nil {
		return "-"
	}
	return time.Unix(*ts, 0).Local().Format("2006-01-02 15:04:05")
}

func fmtFloat(v *float64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatFloat(*v, 'f', 4, 64)
}

func deref(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}
