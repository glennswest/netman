package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	log "github.com/sirupsen/logrus"

	"netman/config"
	"netman/models"
	"netman/scanner"
	"netman/server"
)

func main() {
	dbPath := flag.String("db", "", "Database path (overrides config)")
	showVersion := flag.Bool("version", false, "Show version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("netman version %s\n", Version)
		if GitCommit != "" {
			fmt.Printf("  commit: %s\n", GitCommit)
		}
		if BuildDate != "" {
			fmt.Printf("  built:  %s\n", BuildDate)
		}
		os.Exit(0)
	}

	log.SetFormatter(&log.TextFormatter{
		FullTimestamp: true,
	})

	cfg := config.Load()

	if *dbPath != "" {
		cfg.DatabasePath = *dbPath
	}

	log.Infof("Starting Network Manager v%s", Version)
	log.Infof("  Database: %s", cfg.DatabasePath)
	log.Infof("  Web port: %d", cfg.Port)
	log.Infof("  Routers: %d configured", len(cfg.Routers))
	for _, r := range cfg.Routers {
		log.Infof("    - %s (%s@%s)", r.Name, r.User, r.Host)
	}
	log.Infof("  Switches: %d configured", len(cfg.Switches))
	for _, s := range cfg.Switches {
		log.Infof("    - %s (%s)", s.Name, s.Host)
	}

	// Initialize database
	db, err := models.NewDB(cfg.DatabasePath)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle shutdown signals
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigChan
		log.Info("Shutting down...")
		cancel()
	}()

	// Initialize and start scanner
	scn := scanner.New(cfg, db)
	go scn.Run(ctx)

	// Start web server
	srv := server.New(cfg.Port, db, scn, Version)
	if err := srv.Run(ctx); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
