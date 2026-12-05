package config

import (
	"os"
	"path/filepath"
)

// Config holds process-level configuration taken from the environment.
// Everything user-facing (tokens, keys, limits) lives in the database and is
// managed through the web UI.
type Config struct {
	Listen     string // HTTP listen address
	DataDir    string // directory with sqlite db and master key
	AgentImage string // docker image used for session containers
	MasterKey  string // optional base64 master key; generated into DataDir when empty
	DevMode    bool   // enables permissive CORS for `next dev`
}

func Load() Config {
	c := Config{
		Listen:     env("ORCHESTRA_LISTEN", ":8080"),
		DataDir:    env("ORCHESTRA_DATA_DIR", "./data"),
		AgentImage: env("ORCHESTRA_AGENT_IMAGE", "orchestra-agent:latest"),
		MasterKey:  os.Getenv("ORCHESTRA_MASTER_KEY"),
		DevMode:    os.Getenv("ORCHESTRA_DEV") == "1",
	}
	if abs, err := filepath.Abs(c.DataDir); err == nil {
		c.DataDir = abs
	}
	return c
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
