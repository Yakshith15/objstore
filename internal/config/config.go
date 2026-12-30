// Package config reads settings from environment variables.
package config

import (
	"errors"
	"os"
)

type Config struct {
	Addr    string // where the HTTP server listens
	DataDir string // holds blobs, temp files and the database
	Node    string // this node's name; must differ on every node and never change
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
	return c, nil
}

func getenv(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
