// Command fueltracker starts the Fueltracker HTTP service.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/app"
	"gitlab.com/fueltracker/fueltracker/internal/config"
	"gitlab.com/fueltracker/fueltracker/internal/migrate"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "serve" && os.Args[1] != "migrate") {
		fmt.Fprintln(os.Stderr, "usage: fueltracker serve|migrate")
		os.Exit(2)
	}
	if os.Args[1] == "migrate" {
		if err := runMigrations(); err != nil {
			fmt.Fprintf(os.Stderr, "migration failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "startup failed: %v\n", err)
		os.Exit(1)
	}
}

func runMigrations() error {
	databaseURL, err := config.DatabaseURLFromEnvironment()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return migrate.Up(ctx, databaseURL.String())
}
