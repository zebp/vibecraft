package server

import "time"

type Config struct {
	ListenAddr    string
	WorldDir      string
	LogLevel      string
	FlushInterval time.Duration
}
