//go:build windows

package player

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"reelkeeping/internal/tools"
)

func TestMPVNamedPipeIPC(t *testing.T) {
	mpvBin := tools.Resolve().MPV
	if mpvBin == "" {
		cand, err := filepath.Abs(filepath.Join("..", "..", ".tools", "mpv", "mpv.exe"))
		if err == nil {
			if _, statErr := os.Stat(cand); statErr == nil {
				mpvBin = cand
			}
		}
	}
	if mpvBin == "" {
		t.Skip("mpv.exe not found")
	}
	samplePath, err := filepath.Abs(filepath.Join("..", "..", "sample-media", "demo-h264.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(samplePath); err != nil {
		t.Skip("sample-media/demo-h264.mp4 not found")
	}

	pipePath := fmt.Sprintf(`\\.\pipe\reelkeeping-mpv-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	cmd := exec.Command(mpvBin,
		"--idle=yes",
		"--no-video",
		"--ao=null",
		fmt.Sprintf("--input-ipc-server=%s", pipePath),
		"--really-quiet",
	)
	tools.HideConsole(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start mpv: %v", err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	var m MPV
	m.pending = map[int]chan mpvResp{}

	var connErr error
	for range 40 {
		conn, err := dialNamedPipe(pipePath)
		if err == nil {
			m.conn = conn
			connErr = nil
			break
		}
		connErr = err
		time.Sleep(100 * time.Millisecond)
	}
	if connErr != nil {
		t.Fatalf("dialNamedPipe failed: %v", connErr)
	}
	defer m.conn.Close()

	go m.readLoop(m.conn)

	// Send loadfile while readLoop is concurrently blocked in Read().
	resp, err := m.sendCommand("loadfile", samplePath, "replace")
	if err != nil || resp.Error != "success" {
		t.Fatalf("loadfile failed: resp=%+v err=%v", resp, err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		durResp, err := m.sendCommand("get_property", "duration")
		if err == nil {
			if dur, ok := durResp.Data.(float64); ok && dur > 10.0 {
				t.Logf("mpv IPC verified: duration=%.2fs", dur)
				_, _ = m.sendCommand("quit")
				return
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for mpv duration > 10s")
}

// Starts mpv with the app's own arguments: mpv exits at once if any is invalid.
func TestMPVStartsWithAppArguments(t *testing.T) {
	mpvBin, err := filepath.Abs(filepath.Join("..", "..", ".tools", "mpv", "mpv.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mpvBin); err != nil {
		t.Skip("mpv.exe not found")
	}
	m := NewMPV(mpvBin, 10, nil)
	m.pipePath += "-args-test"
	m.hostHWND = 1 // idle mpv never draws, so no real window is needed
	m.state.Muted = true
	defer m.Close()
	m.mu.Lock()
	err = m.ensureWindowAndProcess()
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := m.sendCommand("get_property", "mute"); err != nil || resp.Data != true {
		t.Fatalf("mute not applied at startup: %+v err=%v", resp, err)
	}
	if resp, err := m.sendCommand("get_property", "volume"); err != nil || resp.Data != 10.0 {
		t.Fatalf("volume not applied at startup: %+v err=%v", resp, err)
	}

	// Lowering keeps mute, raising clears it, and the level stays within 0-100.
	for _, step := range []struct {
		delta, volume float64
		muted         bool
	}{{-5, 5, true}, {500, 100, false}, {-500, 0, false}} {
		if err := m.Command("volume-rel", step.delta); err != nil {
			t.Fatal(err)
		}
		vol, _ := m.sendCommand("get_property", "volume")
		mute, _ := m.sendCommand("get_property", "mute")
		if vol.Data != step.volume || mute.Data != step.muted {
			t.Fatalf("after %+v: volume=%v mute=%v", step, vol.Data, mute.Data)
		}
	}

	// Moving the slider while muted also clears mute.
	if err := m.Command("toggle-mute", 0); err != nil {
		t.Fatal(err)
	}
	if err := m.Command("volume", 40); err != nil {
		t.Fatal(err)
	}
	vol, _ := m.sendCommand("get_property", "volume")
	mute, _ := m.sendCommand("get_property", "mute")
	if vol.Data != 40.0 || mute.Data != false {
		t.Fatalf("after slider: volume=%v mute=%v", vol.Data, mute.Data)
	}
}
