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
	log.SetFlags(log.Ldate | log.Ltime)

	fmt.Println("")
	fmt.Println("  ╔══════════════════════════════════════════╗")
	fmt.Println("  ║    VALORANT AUCTION SYSTEM v2.0          ║")
	fmt.Println("  ╚══════════════════════════════════════════╝")
	fmt.Println("")

	// Load config
	cfg, err := config.Load("config.json")
	if err != nil {
		log.Fatalf("[ERROR] Failed to load config: %v", err)
	}

	// Initialize state
	appState := state.NewAuctionState(cfg, "players.json")
	if err := appState.LoadPlayers(); err != nil {
		log.Printf("[WARN] Failed to load players: %v", err)
	}

	// Try snapshot recovery
	if _, err := os.Stat("snapshot.log"); err == nil {
		checkpoint, _, err := snapshot.LoadSnapshot("snapshot.log")
		if err != nil {
			log.Printf("[WARN] Failed to load snapshot: %v", err)
		} else if checkpoint != nil {
			if err := appState.RestoreFromSnapshot(checkpoint); err != nil {
				log.Printf("[WARN] Snapshot restore failed: %v", err)
			}
		}
	}

	// Initialize snapshot engine
	snapEngine, err := snapshot.NewEngine("snapshot.log", cfg.SnapshotIntervalSeconds, appState.GetFullSnapshot)
	if err != nil {
		log.Printf("[WARN] Snapshot engine: %v", err)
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

	// Print local access info
	fmt.Printf("  Local:  http://localhost:%d\n", cfg.ServerPort)
	fmt.Println("")
	fmt.Printf("  Admin      → http://localhost:%d/admin\n", cfg.ServerPort)
	fmt.Printf("  Super Admin→ http://localhost:%d/super-admin\n", cfg.ServerPort)
	fmt.Printf("  Stream Mod → http://localhost:%d/stream-mod\n", cfg.ServerPort)
	fmt.Printf("  Bidder     → http://localhost:%d/login/bidder\n", cfg.ServerPort)
	fmt.Printf("  OBS HUD    → http://localhost:%d/obs\n", cfg.ServerPort)
	fmt.Println("")

	// Start cloudflared tunnel
	var tun *tunnel.Tunnel
	go func() {
		time.Sleep(2 * time.Second)
		t, err := tunnel.StartTunnel(cfg.ServerPort)
		if err != nil {
			log.Printf("[TUNNEL] %v (local access still works)", err)
		} else {
			tun = t
			// Wait for URL to be captured
			time.Sleep(10 * time.Second)
			if t.URL != "" {
				fmt.Println("")
				fmt.Println("  ┌─────────────────────────────────────────────────┐")
				fmt.Printf("  │  🌐 Public URL: %-32s│\n", t.URL)
				fmt.Println("  │                                                 │")
				fmt.Printf("  │  Admin      → %s/admin\n", t.URL)
				fmt.Printf("  │  Super Admin→ %s/super-admin\n", t.URL)
				fmt.Printf("  │  Stream Mod → %s/stream-mod\n", t.URL)
				fmt.Printf("  │  Bidder     → %s/login/bidder\n", t.URL)
				fmt.Printf("  │  OBS HUD    → %s/obs\n", t.URL)
				fmt.Println("  └─────────────────────────────────────────────────┘")
				fmt.Println("")
			}
		}
	}()

	// Graceful shutdown
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh

		fmt.Println("\n  Shutting down...")

		if tun != nil {
			tun.Stop()
		}
		if snapEngine != nil {
			snapEngine.Close()
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		httpServer.Shutdown(ctx)
		os.Exit(0)
	}()

	log.Fatal(httpServer.ListenAndServe())
}
