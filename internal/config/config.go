// Package config reads settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	Addr     string // where the HTTP server listens
	DataDir  string // holds blobs, temp files and the database
	Node     string // this node's name; must differ on every node and never change
	Token    string // secret that clients must send
	MaxBytes int64  // cap on the space the data folder may use
}

func Load() (Config, error) {
	c := Config{
		Addr:    getenv("OBJSTORE_ADDR", "127.0.0.1:9400"),
		DataDir: getenv("OBJSTORE_DATA_DIR", "data"),
		Node:    os.Getenv("OBJSTORE_NODE"),
	}
	if c.Node == "" {
		return Config{}, errors.New("OBJSTORE_NODE is required, for example OBJSTORE_NODE=node-1")
	}
	if c.Token = os.Getenv("OBJSTORE_TOKEN"); c.Token == "" {
		return Config{}, errors.New("OBJSTORE_TOKEN is required; clients must send it with every request")
	}
	maxBytes := getenv("OBJSTORE_MAX_BYTES", "2000000000") // 2 GB
	n, err := strconv.ParseInt(maxBytes, 10, 64)
	if err != nil || n <= 0 {
		return Config{}, fmt.Errorf("OBJSTORE_MAX_BYTES must be a number of bytes, got %q", maxBytes)
	}
	c.MaxBytes = n
	return c, nil
}

func getenv(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
