package snapshot

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

type Event struct {
	Action    string      `json:"action"`
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data,omitempty"`
}

type CheckpointInfo struct {
	Index     int       `json:"index"`
	Timestamp time.Time `json:"timestamp"`
	LineNum   int       `json:"-"`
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

	if intervalSeconds <= 0 {
		intervalSeconds = 120
	}

	e := &Engine{
		file:         f,
		writer:       bufio.NewWriterSize(f, 8192),
		filePath:     filePath,
		ticker:       time.NewTicker(time.Duration(intervalSeconds) * time.Second),
		stopCh:       make(chan struct{}),
		getFullState: getFullState,
	}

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
		return
	}

	e.writer.Write(data)
	e.writer.WriteByte('\n')

	switch event.Action {
	case "sell_player", "edit_balance", "edit_sold_to", "edit_price", "mark_unsold", "restore_snapshot":
		e.writer.Flush()
		e.file.Sync()
	}
}

// WriteCheckpoint writes a full state checkpoint (no console log)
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
		return
	}

	e.writer.Write(data)
	e.writer.WriteByte('\n')
	e.writer.Flush()
	e.file.Sync()
}

// LoadSnapshot reads a snapshot file and returns the last checkpoint data
func LoadSnapshot(filePath string) (map[string]interface{}, []Event, error) {
	lines, err := readAllLines(filePath)
	if err != nil {
		return nil, nil, err
	}

	lastCheckpointLine := -1
	for i, line := range lines {
		var re struct {
			Action string `json:"action"`
		}
		if json.Unmarshal([]byte(line), &re) == nil && re.Action == "CHECKPOINT" {
			lastCheckpointLine = i
		}
	}

	if lastCheckpointLine < 0 {
		return nil, nil, nil
	}

	var checkpoint struct {
		Data map[string]interface{} `json:"data"`
	}
	json.Unmarshal([]byte(lines[lastCheckpointLine]), &checkpoint)

	var events []Event
	for i := lastCheckpointLine + 1; i < len(lines); i++ {
		var event Event
		if json.Unmarshal([]byte(lines[i]), &event) == nil && event.Action != "CHECKPOINT" {
			events = append(events, event)
		}
	}

	return checkpoint.Data, events, nil
}

// LoadAllCheckpoints returns all checkpoints with timestamps, sorted newest first
func LoadAllCheckpoints(filePath string) ([]CheckpointInfo, []string, error) {
	lines, err := readAllLines(filePath)
	if err != nil {
		return nil, nil, err
	}

	var checkpoints []CheckpointInfo
	for i, line := range lines {
		var entry struct {
			Action    string    `json:"action"`
			Timestamp time.Time `json:"timestamp"`
		}
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Action == "CHECKPOINT" {
			checkpoints = append(checkpoints, CheckpointInfo{
				Timestamp: entry.Timestamp,
				LineNum:   i,
			})
		}
	}

	// Reverse to get newest first and assign index
	for i, j := 0, len(checkpoints)-1; i < j; i, j = i+1, j-1 {
		checkpoints[i], checkpoints[j] = checkpoints[j], checkpoints[i]
	}
	for i := range checkpoints {
		checkpoints[i].Index = i
	}

	return checkpoints, lines, nil
}

// RestoreCheckpoint restores state from a specific checkpoint index
func RestoreCheckpoint(filePath string, index int) (map[string]interface{}, error) {
	checkpoints, lines, err := LoadAllCheckpoints(filePath)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(checkpoints) {
		return nil, fmt.Errorf("invalid checkpoint index %d (have %d checkpoints)", index, len(checkpoints))
	}

	lineNum := checkpoints[index].LineNum
	var checkpoint struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal([]byte(lines[lineNum]), &checkpoint); err != nil {
		return nil, err
	}
	return checkpoint.Data, nil
}

func readAllLines(filePath string) ([]string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 2*1024*1024), 2*1024*1024) // 2MB max line
	for scanner.Scan() {
		text := scanner.Text()
		if text != "" {
			lines = append(lines, text)
		}
	}
	return lines, scanner.Err()
}

// Close flushes and closes the snapshot file
func (e *Engine) Close() error {
	close(e.stopCh)
	e.ticker.Stop()

	e.mu.Lock()
	defer e.mu.Unlock()

	e.writeCheckpointLocked()
	e.writer.Flush()
	return e.file.Close()
}

func (e *Engine) writeCheckpointLocked() {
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
	e.writeCheckpointLocked()
	e.writer.Flush()
	return nil
}
