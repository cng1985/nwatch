package remote

import (
	"strings"
	"testing"
)

func TestParseStats(t *testing.T) {
	raw := strings.Join([]string{
		"HOST box",
		"NPROC 4",
		"CPU1 100 1000",
		"CPU2 150 1200",
		"MEM 1000000 400000 0 0",
		"LOAD 0.50 0.40 0.30",
		"UP 3600",
		"DISK / 100000 40000 ext4",
		"DISK /run 1000 10 tmpfs",
		"PROC 12 root 1.5 2.0 2048 systemd",
	}, "\n")
	view := parseStats(raw)
	if view.Hostname != "box" || view.CPUCount != 4 {
		t.Fatalf("host %+v", view)
	}
	if view.CPUPercent < 74 || view.CPUPercent > 76 {
		t.Fatalf("cpu %v", view.CPUPercent)
	}
	if view.MemPercent < 59 || view.MemPercent > 61 || view.MemUsed == 0 {
		t.Fatalf("mem used=%d percent=%v", view.MemUsed, view.MemPercent)
	}
	if len(view.Disks) != 1 || view.Disks[0].Path != "/" || view.Disks[0].FSType != "ext4" {
		t.Fatalf("disks %+v", view.Disks)
	}
	if len(view.Processes) != 1 || view.Processes[0].PID != 12 || view.Processes[0].Name != "systemd" {
		t.Fatalf("procs %+v", view.Processes)
	}
	if view.Message != "" {
		t.Fatal(view.Message)
	}
}

func TestParseStatsMissing(t *testing.T) {
	view := parseStats("nope\n")
	if view.Message == "" {
		t.Fatal("expected a message when the host has no stats")
	}
}
