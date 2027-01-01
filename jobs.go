package main

// Downloads and file checks started from the web pages run here, one at a
// time, so the page can be closed and reopened while they continue.

import (
	"cmp"
	"context"
	"io"
	"slices"
	"strings"
	"sync"
)

type jobStatus struct {
	Running bool     `json:"running"`
	Title   string   `json:"title"`
	Done    int64    `json:"done"`
	Total   int64    `json:"total"`
	Log     []string `json:"log"`
	Error   string   `json:"error,omitempty"`
	Stopped bool     `json:"-"` // by the person, so Error is not a problem
	Damaged []string `json:"-"` // keys a file check found broken

	Restarting bool     `json:"restarting,omitempty"` // into another version
	Commands   []string `json:"-"`                    // to type to finish an update
}

// runningTitle is empty when nothing is running.
func (s jobStatus) runningTitle() string {
	if s.Running {
		return s.Title
	}
	return ""
}

type jobs struct {
	mu     sync.Mutex
	status jobStatus
	cancel context.CancelFunc
	wg     sync.WaitGroup
	line   []byte
	// stopNote replaces the usual words when the job is stopped.
	stopNote string
	closing  bool // ReadyShelf is, so nothing more may start
}

// Write collects the messages a command would print in the terminal.
func (j *jobs) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, c := range p {
		if c != '\n' && c != '\r' {
			j.line = append(j.line, c)
			continue
		}
		if s := strings.TrimSpace(string(j.line)); s != "" {
			j.status.Log = append(j.status.Log, s)
			if len(j.status.Log) > 100 {
				j.status.Log = j.status.Log[1:]
			}
			j.status.Done, j.status.Total = 0, 0
		}
		j.line = j.line[:0]
	}
	return len(p), nil
}

func (j *jobs) progress(done, total int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status.Done, j.status.Total = done, total
}

func (j *jobs) snapshot() jobStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.status
	s.Log, s.Damaged, s.Commands = slices.Clone(s.Log), slices.Clone(s.Damaged), slices.Clone(s.Commands)
	return s
}

// start runs work in the background with its own copy of the app, or reports
// false if something is already running or ReadyShelf is closing.
func (j *jobs) start(ctx context.Context, base *App, title string, work func(context.Context, *App) error) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.Running || j.closing {
		return false
	}
	ctx, cancel := context.WithCancel(ctx)
	j.status, j.cancel, j.line, j.stopNote = jobStatus{Running: true, Title: title}, cancel, nil, ""
	a := *base
	a.out, a.in, a.onProgress = io.MultiWriter(j, base.out), nil, j.progress
	j.wg.Add(1)
	go func() {
		defer j.wg.Done()
		defer cancel()
		err := work(ctx, &a)
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.status.Restarting {
			return // it ends with this program
		}
		j.status.Running = false
		if ctx.Err() != nil {
			j.status.Stopped = true
			j.status.Error = cmp.Or(j.stopNote, "Stopped. What was downloaded so far is kept, so you can continue later.")
		} else if err != nil {
			j.status.Error = err.Error()
		}
	}()
	return true
}

func (j *jobs) stop() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.Running && !j.status.Restarting {
		j.cancel()
	}
}

// close lets nothing more start, unless something is running and sure is
// false. It returns the title of what is running and whether it did so.
func (j *jobs) close(sure bool) (running string, ok bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	running = j.status.runningTitle()
	j.closing = j.closing || sure || running == ""
	return running, j.closing
}

func (j *jobs) set(change func(*jobs)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	change(j)
}

func (j *jobs) damaged(keys []string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status.Damaged = keys
}
