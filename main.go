package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"valorant-auction-server/internal/config"
	"valorant-auction-server/internal/server"
	"valorant-auction-server/internal/snapshot"
	"valorant-auction-server/internal/state"
	"valorant-auction-server/internal/tunnel"
	"valorant-auction-server/internal/ws"
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	log.Println("╔══════════════════════════════════════════════════╗")
	log.Println("║       VALORANT AUCTION SYSTEM v1.0               ║")
	log.Println("╚══════════════════════════════════════════════════╝")

	// Load config
	cfg, err := config.Load("config.json")
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}
	log.Printf("[CONFIG] Loaded config: %d clubs, starting balance ₹%d", len(cfg.Clubs), cfg.StartingBalance)

	// Initialize state
	appState := state.NewAuctionState(cfg, "players.json")
	if err := appState.LoadPlayers(); err != nil {
		log.Printf("[STATE] Warning: Failed to load players: %v", err)
	}

	// Try snapshot recovery
	if _, err := os.Stat("snapshot.log"); err == nil {
		log.Println("[SNAPSHOT] Found snapshot.log, attempting recovery...")
		checkpoint, _, err := snapshot.LoadSnapshot("snapshot.log")
		if err != nil {
			log.Printf("[SNAPSHOT] Warning: Failed to load snapshot: %v", err)
		} else if checkpoint != nil {
			if err := appState.RestoreFromSnapshot(checkpoint); err != nil {
				log.Printf("[SNAPSHOT] Warning: Failed to restore from snapshot: %v", err)
			} else {
				log.Println("[SNAPSHOT] State restored from snapshot successfully")
			}
		}
	}

	// Initialize snapshot engine
	snapEngine, err := snapshot.NewEngine("snapshot.log", cfg.SnapshotIntervalSeconds, appState.GetFullSnapshot)
	if err != nil {
		log.Printf("[SNAPSHOT] Warning: Failed to initialize snapshot engine: %v", err)
	}

	// Initialize WebSocket hub
	hub := ws.NewHub()
	go hub.Run()

	// Initialize server
	srv := server.NewServer(cfg, appState, hub, snapEngine)

	// Start HTTP server
	httpServer := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.ServerPort),
		Handler:      srv,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Start cloudflared tunnel
	var tun *tunnel.Tunnel
	go func() {
		time.Sleep(2 * time.Second) // Wait for server to start
		t, err := tunnel.StartTunnel(cfg.ServerPort)
		if err != nil {
			log.Printf("[TUNNEL] Warning: %v", err)
			log.Println("[TUNNEL] Server is still accessible at local URLs below")
		} else {
			tun = t
		}
	}()

	// Print access info
	log.Println("")
	log.Println("┌──────────────────────────────────────────────────┐")
	log.Printf("│  Server running on http://localhost:%d            │\n", cfg.ServerPort)
	log.Println("├──────────────────────────────────────────────────┤")
	log.Println("│  Dashboard URLs:                                 │")
	log.Printf("│  Super Admin : http://localhost:%d/login/super_admin │\n", cfg.ServerPort)
	log.Printf("│  Admin       : http://localhost:%d/login/admin       │\n", cfg.ServerPort)
	log.Printf("│  Stream Mod  : http://localhost:%d/login/stream_mod  │\n", cfg.ServerPort)
	log.Printf("│  Bidder      : http://localhost:%d/login/bidder      │\n", cfg.ServerPort)
	log.Printf("│  OBS HUD     : http://localhost:%d/obs              │\n", cfg.ServerPort)
	log.Println("├──────────────────────────────────────────────────┤")
	log.Println("│  Passwords:                                      │")
	log.Printf("│  Super Admin : %s                              │\n", cfg.Passwords.SuperAdmin)
	log.Printf("│  Admin       : %s                           │\n", cfg.Passwords.Admin)
	log.Printf("│  Bidder      : %s                            │\n", cfg.Passwords.Bidder)
	log.Printf("│  Stream Mod  : %s                            │\n", cfg.Passwords.StreamMod)
	log.Println("└──────────────────────────────────────────────────┘")
	log.Println("")

	// Graceful shutdown
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh

		log.Println("\n[SHUTDOWN] Shutting down gracefully...")

		if tun != nil {
			tun.Stop()
			log.Println("[SHUTDOWN] Tunnel stopped")
		}

		if snapEngine != nil {
			snapEngine.Close()
			log.Println("[SHUTDOWN] Snapshot saved")
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpServer.Shutdown(ctx)
		log.Println("[SHUTDOWN] Server stopped")
		os.Exit(0)
	}()

	log.Fatal(httpServer.ListenAndServe())
}
