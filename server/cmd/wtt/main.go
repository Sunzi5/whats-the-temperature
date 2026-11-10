package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	wtt "github.com/Woife5/whats-the-temperature/server"
	"github.com/Woife5/whats-the-temperature/server/internal/config"
	"github.com/Woife5/whats-the-temperature/server/internal/httpd"
	"github.com/Woife5/whats-the-temperature/server/internal/store"
)

var version = "dev"

const usage = `Usage: wtt <command> [flags]

  version
  serve
  healthcheck
  device create --id ID --slug SLUG --name NAME
  device list
  device set-slug --id ID --slug SLUG
  device delete --id ID
  device rotate-secret --id ID
  device calibrate --id ID --from TIME --to TIME
  device set-r0 --id ID --r0 VALUE
  user create --username NAME
  user list
  user set-password --username NAME
  user logout-all --username NAME
  user delete --username NAME
  samples seed --device ID [--days N]
  backup PATH

TIME is RFC 3339 (2026-11-09T18:00:00+01:00), local "2026-11-09 18:00" or unix seconds.
Environment: WTT_LISTEN (:8080), WTT_DB_PATH (/data/wtt.db), WTT_DEV (false).
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("invalid usage, run `wtt help`")

func run(args []string, out io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		fmt.Fprint(out, usage)
		return errUsage
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(out, usage)
		return nil
	case "version", "--version":
		fmt.Fprintln(out, version)
		return nil
	case "serve":
		return serve(cfg)
	case "healthcheck":
		return healthcheck(cfg)
	}

	if len(rest) == 0 && cmd != "backup" {
		return errUsage
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	c := &cli{st: st, out: out, cfg: cfg}

	switch cmd {
	case "device":
		return c.device(ctx, rest[0], rest[1:])
	case "user":
		return c.user(ctx, rest[0], rest[1:])
	case "samples":
		if rest[0] != "seed" {
			return errUsage
		}
		return c.seed(ctx, rest[1:])
	case "backup":
		if len(rest) != 1 {
			return errUsage
		}
		if err := st.Backup(ctx, rest[0]); err != nil {
			return err
		}
		fmt.Fprintln(out, "backup written to", rest[0])
		return nil
	}
	return errUsage
}

func newLogger(dev bool) *slog.Logger {
	if dev {
		return slog.New(slog.NewTextHandler(os.Stdout, nil))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, nil))
}

func serve(cfg config.Config) error {
	log := newLogger(cfg.Dev)
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.DeleteExpiredSessions(context.Background(), time.Now().Unix()); err != nil {
		return err
	}
	srv, err := httpd.New(st, wtt.Web(), cfg.Dev, log)
	if err != nil {
		return err
	}
	hs := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	log.Info("listening", "version", version, "addr", cfg.Listen, "db", cfg.DBPath, "dev", cfg.Dev)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return hs.Shutdown(shutdownCtx)
}

func healthcheck(cfg config.Config) error {
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: %s", res.Status)
	}
	return nil
}

func parseFlags(name string, args []string, define func(*flag.FlagSet)) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	define(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return nil
}

func required(pairs ...string) error {
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] == "" {
			return fmt.Errorf("--%s is required", pairs[i])
		}
	}
	return nil
}
