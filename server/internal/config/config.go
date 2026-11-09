package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	Listen string
	DBPath string
	Dev    bool
}

func Load() (Config, error) {
	c := Config{
		Listen: env("WTT_LISTEN", ":8080"),
		DBPath: env("WTT_DB_PATH", "/data/wtt.db"),
	}
	if v := os.Getenv("WTT_DEV"); v != "" {
		dev, err := strconv.ParseBool(v)
		if err != nil {
			return c, fmt.Errorf("WTT_DEV: %w", err)
		}
		c.Dev = dev
	}
	return c, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
