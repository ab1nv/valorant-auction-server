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

// StartTunnel launches cloudflared quick tunnel and returns the public URL
func StartTunnel(localPort int) (*Tunnel, error) {
	_, err := exec.LookPath("cloudflared")
	if err != nil {
		return nil, fmt.Errorf("cloudflared not found in PATH. Install: sudo apt install cloudflared")
	}

	cmd := exec.Command("cloudflared", "tunnel", "--url",
		fmt.Sprintf("http://localhost:%d", localPort))

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("failed to start cloudflared: %w", err)
	}

	t := &Tunnel{cmd: cmd}

	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			line := scanner.Text()
			// Only log the public URL and errors
			if strings.Contains(line, "trycloudflare.com") ||
				strings.Contains(line, "ERR") ||
				strings.Contains(line, "failed") {

				parts := strings.Fields(line)
				for _, part := range parts {
					if strings.HasPrefix(part, "https://") && !strings.Contains(part, "developers.cloudflare.com") {
						t.URL = part
						log.Printf("[TUNNEL] Public URL: %s", t.URL)
					}
				}

				if strings.Contains(line, "ERR") || strings.Contains(line, "failed") {
					log.Printf("[TUNNEL] %s", line)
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
