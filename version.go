package main

// Version information - injected at build time via ldflags
// go build -ldflags "-X main.Version=... -X main.BuildDate=... -X main.GitCommit=..."
var (
	Version   = "dev"
	BuildDate = "unknown"
	GitCommit = "unknown"
)
