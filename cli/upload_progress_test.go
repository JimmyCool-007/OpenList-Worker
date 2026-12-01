package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestUploadProgressBox(t *testing.T) {
	now := time.Now()
	p := newUploadProgress("资料/数据.bin", 8*mib)
	p.r2State, p.driveState = "uploading", "transferring"
	p.r2.start, p.r2.base, p.r2.done = now.Add(-time.Second), 2*mib, 4*mib
	p.drive.start, p.drive.done = now.Add(-time.Second), 2*mib
	rows := p.rows(now, 80)
	for _, want := range []struct {
		row    int
		fields []string
	}{
		{3, []string{"R2", "50%", "2.0 MiB/s", "ETA 2s"}},
		{5, []string{"Google Drive", "25%", "2.0 MiB/s", "ETA 3s"}},
	} {
		for _, field := range want.fields {
			if !strings.Contains(rows[want.row], field) {
				t.Errorf("row %q missing %q", rows[want.row], field)
			}
		}
	}
	for _, columns := range []int{32, 50, 80, 120} {
		rows := p.rows(now, columns)
		if len(rows) != 7 {
			t.Fatalf("got %d rows", len(rows))
		}
		for _, row := range rows {
			if terminalCells(row) != boxWidth(columns) {
				t.Errorf("width %d produced row %q", columns, row)
			}
		}
	}
}

func TestUploadProgressRedirected(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	stderr, interactive := os.Stderr, interactiveProgress
	os.Stderr, interactiveProgress = file, false
	defer func() { os.Stderr, interactiveProgress = stderr, interactive }()

	p := newUploadProgress("sample.bin", 8*mib)
	p.startR2(2 * mib)
	p.addR2(3 * mib)
	p.addR2(-3 * mib)
	if p.r2.done != 2*mib {
		t.Fatalf("failed attempt counted as uploaded: %d", p.r2.done)
	}
	snapshot := task{ID: "task-id", State: "staged", Transferring: true, Offset: 3 * mib}
	p.updateTask(snapshot)
	p.updateTask(snapshot)
	if p.drive.done != 3*mib {
		t.Fatalf("repeated poll changed Drive bytes: %d", p.drive.done)
	}
	p.updateTask(task{State: "verified"})
	p.updateTask(task{State: "done"})

	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	if strings.ContainsAny(output, "\x1b\r") || strings.Contains(output, snapshot.ID) {
		t.Fatalf("redirected progress contains control sequences or task ID: %q", output)
	}
	for _, want := range []string{"R2 cleanup pending  |  Google Drive verified", "R2 cleaned  |  Google Drive verified"} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q: %q", want, output)
		}
	}
}

func TestUploadProgressRedraw(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	t.Setenv("COLUMNS", "80")
	stderr, interactive := os.Stderr, interactiveProgress
	os.Stderr, interactiveProgress = file, true
	defer func() {
		clearProgressLine()
		os.Stderr, interactiveProgress = stderr, interactive
	}()

	p := newUploadProgress("sample.bin", 8*mib)
	p.startR2(0)
	p.updateTask(task{State: "staged", Transferring: true, Offset: 2 * mib})
	p.updateTask(task{State: "done"})
	clearProgressLine()

	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	frames := strings.Split(string(data), "\r\x1b[7A\x1b[J")
	if len(frames) != 3 {
		t.Fatalf("expected three frames replacing a seven-line box: %q", data)
	}
	if final := frames[2]; !strings.Contains(final, "R2 cleaned") || !strings.Contains(final, "Google Drive verified") {
		t.Errorf("missing completion summary: %q", final)
	}
}
