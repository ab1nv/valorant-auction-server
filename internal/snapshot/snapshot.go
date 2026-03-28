package snapshot

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"
)

type Event struct {
	Action    string      `json:"action"`
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data,omitempty"`
}

type Engine struct {
	mu       sync.Mutex
	file     *os.File
	writer   *bufio.Writer
	filePath string
	ticker   *time.Ticker
	stopCh   chan struct{}

	getFullState func() map[string]interface{}
}

func NewEngine(filePath string, intervalSeconds int, getFullState func() map[string]interface{}) (*Engine, error) {
	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to open snapshot file: %w", err)
	}

	e := &Engine{
		file:         f,
		writer:       bufio.NewWriterSize(f, 8192), // 8KB buffer
		filePath:     filePath,
		ticker:       time.NewTicker(time.Duration(intervalSeconds) * time.Second),
		stopCh:       make(chan struct{}),
		getFullState: getFullState,
	}

	// Periodic checkpoint and flush
	go e.periodicFlush()

	return e, nil
}

func (e *Engine) periodicFlush() {
	for {
		select {
		case <-e.ticker.C:
			e.WriteCheckpoint()
		case <-e.stopCh:
			return
		}
	}
}

// AppendEvent writes an event to the snapshot log
func (e *Engine) AppendEvent(event Event) {
	e.mu.Lock()
	defer e.mu.Unlock()

	data, err := json.Marshal(event)
	if err != nil {
		log.Printf("[SNAPSHOT] Failed to marshal event: %v", err)
		return
	}

	e.writer.Write(data)
	e.writer.WriteByte('\n')

	// Flush on critical events
	switch event.Action {
	case "sell_player", "edit_balance", "edit_sold_to", "edit_price", "mark_unsold", "restore_snapshot":
		e.writer.Flush()
		e.file.Sync()
	}
}

// WriteCheckpoint writes a full state checkpoint
func (e *Engine) WriteCheckpoint() {
	if e.getFullState == nil {
		return
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	state := e.getFullState()
	checkpoint := map[string]interface{}{
		"action":    "CHECKPOINT",
		"timestamp": time.Now(),
		"data":      state,
	}

	data, err := json.Marshal(checkpoint)
	if err != nil {
		log.Printf("[SNAPSHOT] Failed to marshal checkpoint: %v", err)
		return
	}

	e.writer.Write(data)
	e.writer.WriteByte('\n')
	e.writer.Flush()
	e.file.Sync()

	log.Printf("[SNAPSHOT] Checkpoint written")
}

// LoadSnapshot reads a snapshot file and returns the last checkpoint data
func LoadSnapshot(filePath string) (map[string]interface{}, []Event, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	var lastCheckpoint map[string]interface{}
	var eventsAfterCheckpoint []Event
	lastCheckpointLine := -1

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024) // 1MB max line
	lineNum := 0

	// First pass: find last checkpoint
	type rawEvent struct {
		Action string          `json:"action"`
		Data   json.RawMessage `json:"data"`
	}

	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
		line := scanner.Text()
		var re rawEvent
		if err := json.Unmarshal([]byte(line), &re); err == nil {
			if re.Action == "CHECKPOINT" {
				lastCheckpointLine = lineNum
			}
		}
		lineNum++
	}

	if lastCheckpointLine >= 0 {
		// Parse checkpoint
		var checkpoint struct {
			Data map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal([]byte(lines[lastCheckpointLine]), &checkpoint); err == nil {
			lastCheckpoint = checkpoint.Data
		}

		// Parse events after checkpoint
		for i := lastCheckpointLine + 1; i < len(lines); i++ {
			var event Event
			if err := json.Unmarshal([]byte(lines[i]), &event); err == nil {
				if event.Action != "CHECKPOINT" {
					eventsAfterCheckpoint = append(eventsAfterCheckpoint, event)
				}
			}
		}
	}

	return lastCheckpoint, eventsAfterCheckpoint, nil
}

// Close flushes and closes the snapshot file
func (e *Engine) Close() error {
	close(e.stopCh)
	e.ticker.Stop()

	e.mu.Lock()
	defer e.mu.Unlock()

	e.WriteCheckpointLocked()
	e.writer.Flush()
	return e.file.Close()
}

// WriteCheckpointLocked writes checkpoint without acquiring the lock (caller must hold lock)
func (e *Engine) WriteCheckpointLocked() {
	if e.getFullState == nil {
		return
	}

	state := e.getFullState()
	checkpoint := map[string]interface{}{
		"action":    "CHECKPOINT",
		"timestamp": time.Now(),
		"data":      state,
	}

	data, err := json.Marshal(checkpoint)
	if err != nil {
		return
	}

	e.writer.Write(data)
	e.writer.WriteByte('\n')
}

// Reset truncates the snapshot log and writes a fresh checkpoint
func (e *Engine) Reset() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.writer.Flush()
	e.file.Close()

	f, err := os.Create(e.filePath)
	if err != nil {
		return err
	}
	e.file = f
	e.writer = bufio.NewWriterSize(f, 8192)
	e.WriteCheckpointLocked()
	e.writer.Flush()
	return nil
}
