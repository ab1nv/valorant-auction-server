package tunnel

import (
	"bufio"
	"fmt"
	"log"
	"os/exec"
	"strings"
)

type Tunnel struct {
	cmd *exec.Cmd
	URL string
}

// StartTunnel launches cloudflared and returns the public URL
func StartTunnel(localPort int) (*Tunnel, error) {
	// Check if cloudflared is available
	_, err := exec.LookPath("cloudflared")
	if err != nil {
		return nil, fmt.Errorf("cloudflared not found in PATH. Install it from https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/")
	}

	cmd := exec.Command("cloudflared", "tunnel", "--url", fmt.Sprintf("http://localhost:%d", localPort))

	// Capture stderr where cloudflared prints the URL
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start cloudflared: %w", err)
	}

	t := &Tunnel{cmd: cmd}

	// Read stderr to find the URL
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			log.Printf("[TUNNEL] %s", line)
			if strings.Contains(line, "trycloudflare.com") || strings.Contains(line, "https://") {
				// Extract URL
				parts := strings.Fields(line)
				for _, part := range parts {
					if strings.HasPrefix(part, "https://") {
						t.URL = part
						log.Printf("[TUNNEL] Public URL: %s", t.URL)
					}
				}
			}
		}
	}()

	return t, nil
}

// Stop kills the cloudflared process
func (t *Tunnel) Stop() {
	if t.cmd != nil && t.cmd.Process != nil {
		t.cmd.Process.Kill()
	}
}
