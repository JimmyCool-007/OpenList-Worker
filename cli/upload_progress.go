package main

import (
	"fmt"
	"sync"
	"time"
)

type uploadProgress struct {
	mu         sync.Mutex
	path       string
	r2, drive  progress
	r2State    string
	driveState string
	last       time.Time
}

func newUploadProgress(path string, size int64) *uploadProgress {
	return &uploadProgress{
		path: path, r2: progress{total: size}, drive: progress{total: size},
		r2State: "waiting", driveState: "queued",
	}
}

func (p *uploadProgress) startR2(reused int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	p.r2.start, p.r2.base, p.r2.done = now, reused, reused
	p.r2State = "uploading"
	p.renderLocked(now, true, false)
}

func (p *uploadProgress) addR2(bytes int64) {
	if bytes == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.r2.done = min(p.r2.total, max(0, p.r2.done+bytes))
	p.renderLocked(time.Now(), false, false)
}

func (p *uploadProgress) updateTask(t task) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	oldR2, oldDrive := p.r2State, p.driveState
	switch t.State {
	case "creating", "putting", "open":
		p.r2State = "preparing"
	case "sealing":
		p.r2State = "finalizing"
		p.r2.done = p.r2.total
	case "staged":
		p.r2State = "uploaded"
		p.r2.done = p.r2.total
		p.driveState = "queued"
		if t.Transferring {
			p.driveState = "transferring"
			offset := min(p.drive.total, max(0, t.Offset))
			if p.drive.start.IsZero() {
				p.drive.start, p.drive.base = now, offset
			}
			p.drive.done = offset
		}
	case "verified", "done":
		p.r2State, p.driveState = "cleanup pending", "verified"
		p.r2.done, p.drive.done = p.r2.total, p.drive.total
		if t.State == "done" {
			p.r2State = "cleaned"
		}
	case "aborting":
		p.r2State, p.driveState = "cleaning", "stopped"
	}
	p.renderLocked(now, oldR2 != p.r2State || oldDrive != p.driveState, t.State == "done")
}

func uploadStageRow(name, state string, stage *progress, now time.Time, inside int) string {
	if state != "uploading" && state != "transferring" {
		return name + " " + state
	}
	fraction, speed, eta := stage.metrics(now)
	return boxProgress(name+"  ", fraction, speed, eta, inside)
}

func (p *uploadProgress) rows(now time.Time, columns int) []string {
	inside := boxWidth(columns) - 4
	return boxRows(columns, boxTitle("上传: ", fmt.Sprintf("%q", p.path), p.r2.total, inside),
		uploadStageRow("R2", p.r2State, &p.r2, now, inside),
		uploadStageRow("Google Drive", p.driveState, &p.drive, now, inside))
}

func (p *uploadProgress) renderLocked(now time.Time, force, finished bool) {
	interval := 2 * time.Second
	if interactiveProgress {
		interval = 200 * time.Millisecond
	}
	if !force && !finished && now.Sub(p.last) < interval {
		return
	}
	if interactiveProgress {
		if columns := terminalColumns(); columns >= downloadBoxMinColumns {
			p.last = now
			drawProgressBox(p.rows(now, columns), finished)
			return
		}
		if !force && !finished && now.Sub(p.last) < 2*time.Second {
			return
		}
	}
	p.last = now
	report("Upload %q  %s  |  %s", p.path,
		uploadStageRow("R2", p.r2State, &p.r2, now, 120),
		uploadStageRow("Google Drive", p.driveState, &p.drive, now, 120))
}
