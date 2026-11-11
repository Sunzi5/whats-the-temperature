package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Woife5/whats-the-temperature/server/internal/auth"
	"github.com/Woife5/whats-the-temperature/server/internal/config"
	"github.com/Woife5/whats-the-temperature/server/internal/httpd"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

type cli struct {
	st  *store.Store
	out io.Writer
	cfg config.Config
	web fs.FS
}

func notFound(err error, what string) error {
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%s not found", what)
	}
	return err
}

func (c *cli) device(ctx context.Context, sub string, args []string) error {
	var id, name, public string
	err := parseFlags("device "+sub, args, func(fs *flag.FlagSet) {
		fs.StringVar(&id, "id", "", "device id")
		switch sub {
		case "create", "set-name":
			fs.StringVar(&name, "name", "", "display name")
		case "set-public":
			fs.StringVar(&public, "public", "", "true or false")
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
		if err := required("name", name); err != nil {
			return err
		}
		if !store.ValidDeviceID(id) {
			return errors.New("invalid id: use [A-Za-z0-9_-], at most 64 characters")
		}
		secret := auth.GenerateSecret()
		err := c.st.CreateDevice(ctx, store.Device{ID: id, Name: name, IngestSecret: secret, CreatedAt: time.Now().Unix()})
		if errors.Is(err, store.ErrConflict) {
			return errors.New("id already in use")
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
		fmt.Fprintln(tw, "ID\tNAME\tPUBLIC\tLAST SEEN\tFW")
		for _, d := range devices {
			fmt.Fprintf(tw, "%s\t%s\t%t\t%s\t%s\n", d.ID, d.Name, d.Public, fmtTime(d.LastSeenAt), deref(d.FWVersion))
		}
		return tw.Flush()

	case "set-name":
		if err := required("name", name); err != nil {
			return err
		}
		if err := c.st.SetName(ctx, id, name); err != nil {
			return notFound(err, "device")
		}
		fmt.Fprintf(c.out, "Device %s is now called %q.\n", id, name)
		return nil

	case "set-public":
		if err := required("public", public); err != nil {
			return err
		}
		p, err := strconv.ParseBool(public)
		if err != nil {
			return errors.New("--public must be true or false")
		}
		if err := c.st.SetPublic(ctx, id, p); err != nil {
			return notFound(err, "device")
		}
		if p {
			fmt.Fprintf(c.out, "Device %s is now public (no login needed).\n", id)
		} else {
			fmt.Fprintf(c.out, "Device %s now requires login.\n", id)
		}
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

	}
	return errUsage
}

func (c *cli) dashboard(ctx context.Context, sub string, args []string) error {
	var name, public string
	err := parseFlags("dashboard "+sub, args, func(fs *flag.FlagSet) {
		if sub == "set-public" {
			fs.StringVar(&name, "name", "", "dashboard name")
			fs.StringVar(&public, "public", "", "true or false")
		}
	})
	if err != nil {
		return err
	}
	names, err := httpd.LoadDashboards(c.web)
	if err != nil {
		return err
	}

	switch sub {
	case "list":
		flags, err := c.st.DashboardFlags(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tPUBLIC\tURL")
		for _, n := range names {
			fmt.Fprintf(tw, "%s\t%t\t/d/%s/\n", n, flags[n], n)
		}
		var gone []string
		for n := range flags {
			if !slices.Contains(names, n) {
				gone = append(gone, n)
			}
		}
		slices.Sort(gone)
		for _, n := range gone {
			fmt.Fprintf(tw, "%s\t%t\t(folder missing)\n", n, flags[n])
		}
		return tw.Flush()

	case "set-public":
		if err := required("name", name, "public", public); err != nil {
			return err
		}
		p, err := strconv.ParseBool(public)
		if err != nil {
			return errors.New("--public must be true or false")
		}
		if !slices.Contains(names, name) {
			return fmt.Errorf("dashboard %q not found", name)
		}
		if err := c.st.SetDashboardPublic(ctx, name, p); err != nil {
			return err
		}
		if p {
			fmt.Fprintf(c.out, "Dashboard /d/%s/ is now public (device data still follows each device's flag).\n", name)
		} else {
			fmt.Fprintf(c.out, "Dashboard /d/%s/ now requires login.\n", name)
		}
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
	if _, err := c.st.Device(ctx, id); err != nil {
		return notFound(err, "device")
	}

	now := time.Now().Unix() / 60 * 60
	start := now - int64(days)*86400
	rng := rand.New(rand.NewPCG(uint64(now), 42))
	var n int
	for ts := start; ts < now; ts += 60 {
		day := 2 * math.Pi * float64(ts%86400) / 86400
		temp := 21 + 2*math.Sin(day-math.Pi/2) + rng.NormFloat64()*0.1
		hum := 45 + 8*math.Cos(day) + rng.NormFloat64()*0.5
		rssi := int64(-60 + rng.IntN(10))
		sm := store.Sample{TS: ts, Temperature: round2(temp), Humidity: ptr(round2(hum)), RSSI: &rssi}
		if err := c.st.InsertSample(ctx, id, sm, ptr("seed")); err != nil {
			return err
		}
		n++
	}
	fmt.Fprintf(c.out, "Inserted %d samples for %s.\n", n, id)
	return nil
}

func (c *cli) compact(ctx context.Context) error {
	days, removed, err := c.st.Compact(ctx, time.Now().Unix()-store.RawRetention)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Compacted %d day(s), removed %d samples.\n", days, removed)
	return nil
}

func ptr[T any](v T) *T { return &v }

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func fmtTime(ts *int64) string {
	if ts == nil {
		return "-"
	}
	return time.Unix(*ts, 0).Local().Format("2006-01-02 15:04:05")
}

func deref(s *string) string {
	if s == nil {
		return "-"
	}
	return *s
}
