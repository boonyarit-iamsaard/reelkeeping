//go:build windows

package player

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"reelkeeping-spike/internal/tools"
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procCreateWindowExW    = user32.NewProc("CreateWindowExW")
	procDestroyWindow      = user32.NewProc("DestroyWindow")
	procShowWindow         = user32.NewProc("ShowWindow")
	procSetWindowPos       = user32.NewProc("SetWindowPos")
	procClientToScreen     = user32.NewProc("ClientToScreen")
	procIsIconic           = user32.NewProc("IsIconic")
	procFindWindowW        = user32.NewProc("FindWindowW")
	procEnumWindows        = user32.NewProc("EnumWindows")
	procGetWindowThread    = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible    = user32.NewProc("IsWindowVisible")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procTranslateMessage   = user32.NewProc("TranslateMessage")
	procDispatchMessageW   = user32.NewProc("DispatchMessageW")
	procPostThreadMessageW = user32.NewProc("PostThreadMessageW")
	procGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
	procGetCurrentThreadId = kernel32.NewProc("GetCurrentThreadId")
)

const (
	wsPopup        = 0x80000000
	wsClipChildren = 0x02000000
	wsClipSiblings = 0x04000000
	ssBlackRect    = 0x00000004
	wsExToolWindow = 0x00000080
	wsExNoActivate = 0x08000000

	swHide = 0

	hwndTop       = 0
	swpNoActivate = 0x0010
	swpShowWindow = 0x0040
	wmQuit        = 0x0012
)

// mpv property names.
const (
	propLoopA = "ab-loop-a"
	propLoopB = "ab-loop-b"
)

type winPoint struct {
	X int32
	Y int32
}

type winMsg struct {
	HWND    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

// State represents the live playback snapshot emitted to the UI.
type State struct {
	Playing    bool    `json:"playing"`
	Paused     bool    `json:"paused"`
	PositionMs int64   `json:"positionMs"`
	DurationMs int64   `json:"durationMs"`
	Volume     float64 `json:"volume"`
	Muted      bool    `json:"muted"`
	Speed      float64 `json:"speed"`
	LoopA      *int64  `json:"loopA"`
	LoopB      *int64  `json:"loopB"`
	ItemID     string  `json:"itemId"`
	Error      string  `json:"error"`
}

// MPV hosts an embedded mpv.exe inside an owned borderless Win32 WS_POPUP window
// running a dedicated OS-locked message loop, locked to the Wails video slot.
type MPV struct {
	mpvBin   string
	pipePath string
	onState  func(State)

	mu       sync.Mutex
	cmd      *exec.Cmd
	conn     net.Conn
	hostHWND uintptr
	hostTID  uint32
	parent   uintptr
	state    State
	reqID    int
	pending  map[int]chan mpvResp
	stopPoll chan struct{}
	closed   bool

	// Tracked client rect relative to the Wails main window client area (physical px).
	clientX int32
	clientY int32
	width   int32
	height  int32
	visible bool
}

type mpvResp struct {
	RequestID int    `json:"request_id"`
	Error     string `json:"error"`
	Data      any    `json:"data"`
}

// NewMPV creates a player controller using the resolved mpv.exe binary.
func NewMPV(mpvBin string, onState func(State)) *MPV {
	return &MPV{
		mpvBin:   mpvBin,
		pipePath: fmt.Sprintf(`\\.\pipe\reelkeeping-mpv-%d`, os.Getpid()),
		onState:  onState,
		state:    State{Volume: 100, Speed: 1.0},
		pending:  map[int]chan mpvResp{},
	}
}

func (m *MPV) ensureHostWindow() error {
	if m.hostHWND != 0 {
		return nil
	}
	parent := findCurrentProcessMainWindow()
	if parent == 0 {
		return fmt.Errorf("could not locate main application window HWND")
	}
	m.parent = parent

	type hostResult struct {
		hwnd uintptr
		tid  uint32
		err  error
	}
	ready := make(chan hostResult, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		tid, _, _ := procGetCurrentThreadId.Call()
		cls, _ := syscall.UTF16PtrFromString("STATIC")
		title, _ := syscall.UTF16PtrFromString("")
		hInst, _, _ := procGetModuleHandleW.Call(0)

		exStyle := uintptr(wsExToolWindow | wsExNoActivate)
		style := uintptr(wsPopup | wsClipChildren | wsClipSiblings | ssBlackRect)
		hwnd, _, err := procCreateWindowExW.Call(
			exStyle,
			uintptr(unsafe.Pointer(cls)),
			uintptr(unsafe.Pointer(title)),
			style,
			0, 0, 1, 1,
			parent, // owner window keeps popup above WebView2 and tied to main window
			0,
			hInst,
			0,
		)
		if hwnd == 0 {
			ready <- hostResult{err: fmt.Errorf("CreateWindowExW failed: %v", err)}
			return
		}
		ready <- hostResult{hwnd: hwnd, tid: uint32(tid)}

		var msg winMsg
		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
		procDestroyWindow.Call(hwnd)
	}()

	res := <-ready
	if res.err != nil {
		return res.err
	}
	m.hostHWND = res.hwnd
	m.hostTID = res.tid
	return nil
}

func (m *MPV) ensureWindowAndProcess() error {
	if m.mpvBin == "" {
		return fmt.Errorf("mpv.exe not found in .tools/mpv or PATH")
	}
	if err := m.ensureHostWindow(); err != nil {
		return err
	}

	if m.cmd == nil {
		args := []string{
			fmt.Sprintf("--wid=%d", m.hostHWND),
			fmt.Sprintf("--input-ipc-server=%s", m.pipePath),
			// Ignore the user's own mpv config and key bindings: a stray "q" on the video would quit mpv.
			"--no-config",
			"--input-default-bindings=no",
			"--input-vo-keyboard=no",
			fmt.Sprintf("--volume=%g", m.state.Volume),
			"--mute=" + map[bool]string{true: "yes", false: "no"}[m.state.Muted],
			fmt.Sprintf("--speed=%g", m.state.Speed),
			"--idle=yes",
			"--keep-open=yes",
			"--hwdec=auto-safe",
			"--no-osc",
			"--no-osd-bar",
			"--keepaspect=yes",
			"--background=color",
			"--background-color=#000000",
			"--really-quiet",
		}
		cmd := exec.Command(m.mpvBin, args...)
		tools.HideConsole(cmd)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start mpv: %w", err)
		}
		m.cmd = cmd

		var conn net.Conn
		var dialErr error
		for range 50 {
			conn, dialErr = dialNamedPipe(m.pipePath)
			if dialErr == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if dialErr != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			m.cmd = nil
			return fmt.Errorf("connect mpv IPC pipe: %w", dialErr)
		}
		m.conn = conn
		m.stopPoll = make(chan struct{})
		go func() {
			m.readLoop(conn)
			m.reset(conn)
			_ = cmd.Wait()
		}()
		go m.pollLoop(m.stopPoll)
		go m.trackBoundsLoop(m.stopPoll)
	}
	return nil
}

func dialNamedPipe(pipePath string) (net.Conn, error) {
	p, err := windows.UTF16PtrFromString(pipePath)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		return nil, err
	}
	return &pipeConn{handle: h}, nil
}

type pipeConn struct {
	handle windows.Handle
	rmu    sync.Mutex
	wmu    sync.Mutex
}

func (c *pipeConn) Read(b []byte) (int, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	ov := windows.Overlapped{HEvent: ev}
	var n uint32
	err = windows.ReadFile(c.handle, b, &n, &ov)
	if err == windows.ERROR_IO_PENDING {
		err = windows.GetOverlappedResult(c.handle, &ov, &n, true)
	}
	return int(n), err
}

func (c *pipeConn) Write(b []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	ov := windows.Overlapped{HEvent: ev}
	var n uint32
	err = windows.WriteFile(c.handle, b, &n, &ov)
	if err == windows.ERROR_IO_PENDING {
		err = windows.GetOverlappedResult(c.handle, &ov, &n, true)
	}
	return int(n), err
}

func (c *pipeConn) Close() error {
	return windows.CloseHandle(c.handle)
}

func (c *pipeConn) LocalAddr() net.Addr                { return nil }
func (c *pipeConn) RemoteAddr() net.Addr               { return nil }
func (c *pipeConn) SetDeadline(t time.Time) error      { return nil }
func (c *pipeConn) SetReadDeadline(t time.Time) error  { return nil }
func (c *pipeConn) SetWriteDeadline(t time.Time) error { return nil }

func findCurrentProcessMainWindow() uintptr {
	title, err := syscall.UTF16PtrFromString("Reelkeeping (Spike)")
	if err == nil {
		hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(title)))
		if hwnd != 0 {
			return hwnd
		}
	}

	pid := os.Getpid()
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		var wpid uint32
		procGetWindowThread.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
		if int(wpid) == pid {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis != 0 {
				found = hwnd
				return 0 // stop enumerating
			}
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	return found
}

func (m *MPV) applyBoundsLocked() {
	if m.hostHWND == 0 || m.parent == 0 {
		return
	}
	if !m.visible || m.width <= 0 || m.height <= 0 {
		procShowWindow.Call(m.hostHWND, swHide)
		return
	}
	iconic, _, _ := procIsIconic.Call(m.parent)
	if iconic != 0 {
		procShowWindow.Call(m.hostHWND, swHide)
		return
	}
	pt := winPoint{X: m.clientX, Y: m.clientY}
	procClientToScreen.Call(m.parent, uintptr(unsafe.Pointer(&pt)))
	procSetWindowPos.Call(
		m.hostHWND,
		hwndTop,
		uintptr(pt.X),
		uintptr(pt.Y),
		uintptr(m.width),
		uintptr(m.height),
		swpNoActivate|swpShowWindow,
	)
}

func (m *MPV) trackBoundsLoop(stop chan struct{}) {
	t := time.NewTicker(33 * time.Millisecond)
	defer t.Stop()
	var lastPt winPoint
	var lastW, lastH int32
	var lastVis bool
	var lastIconic bool
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			m.mu.Lock()
			if m.hostHWND == 0 || m.parent == 0 {
				m.mu.Unlock()
				continue
			}
			iconicRaw, _, _ := procIsIconic.Call(m.parent)
			iconic := iconicRaw != 0
			pt := winPoint{X: m.clientX, Y: m.clientY}
			procClientToScreen.Call(m.parent, uintptr(unsafe.Pointer(&pt)))
			vis := m.visible && !iconic && m.width > 0 && m.height > 0
			if pt != lastPt || m.width != lastW || m.height != lastH || vis != lastVis || iconic != lastIconic {
				lastPt = pt
				lastW = m.width
				lastH = m.height
				lastVis = vis
				lastIconic = iconic
				m.applyBoundsLocked()
			}
			m.mu.Unlock()
		}
	}
}

func (m *MPV) readLoop(conn net.Conn) {
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var resp mpvResp
		if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
			continue
		}
		if resp.RequestID != 0 {
			m.mu.Lock()
			ch, ok := m.pending[resp.RequestID]
			if ok {
				delete(m.pending, resp.RequestID)
			}
			m.mu.Unlock()
			if ok {
				ch <- resp
			}
		}
	}
	if err := sc.Err(); err != nil {
		log.Printf("mpv pipe closed: %v", err)
	}
}

// reset forgets an mpv process that exited on its own so the next Load starts a new one.
func (m *MPV) reset(conn net.Conn) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn != conn {
		return // Close already took ownership
	}
	_ = conn.Close()
	_ = m.cmd.Process.Kill()
	close(m.stopPoll)
	m.conn, m.cmd, m.stopPoll = nil, nil, nil
	m.visible = false
	m.applyBoundsLocked()
}

func (m *MPV) sendCommand(cmd ...any) (mpvResp, error) {
	m.mu.Lock()
	if m.conn == nil {
		m.mu.Unlock()
		return mpvResp{}, fmt.Errorf("mpv not connected")
	}
	m.reqID++
	id := m.reqID
	ch := make(chan mpvResp, 1)
	m.pending[id] = ch
	conn := m.conn
	m.mu.Unlock()

	payload, _ := json.Marshal(map[string]any{
		"command":    cmd,
		"request_id": id,
	})
	payload = append(payload, '\n')
	if _, err := conn.Write(payload); err != nil {
		m.mu.Lock()
		delete(m.pending, id)
		m.mu.Unlock()
		return mpvResp{}, err
	}
	select {
	case resp := <-ch:
		if resp.Error != "success" {
			return resp, fmt.Errorf("mpv %v: %s", cmd[0], resp.Error)
		}
		return resp, nil
	case <-time.After(2 * time.Second):
		m.mu.Lock()
		delete(m.pending, id)
		m.mu.Unlock()
		return mpvResp{}, fmt.Errorf("mpv command timed out")
	}
}

func (m *MPV) pollLoop(stop chan struct{}) {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			m.pollOnce()
		}
	}
}

// pollOnce reads the playback position from mpv and publishes it.
func (m *MPV) pollOnce() {
	m.mu.Lock()
	itemID := m.state.ItemID
	m.mu.Unlock()
	if itemID == "" {
		return
	}
	posResp, err1 := m.sendCommand("get_property", "time-pos")
	durResp, err2 := m.sendCommand("get_property", "duration")
	pauseResp, _ := m.sendCommand("get_property", "pause")
	if err1 != nil && err2 != nil {
		return
	}
	m.mu.Lock()
	if m.state.ItemID != itemID {
		m.mu.Unlock()
		return // item changed mid-poll; this position belongs to the old one
	}
	if v, ok := posResp.Data.(float64); ok {
		m.state.PositionMs = int64(v * 1000)
	}
	if v, ok := durResp.Data.(float64); ok {
		m.state.DurationMs = int64(v * 1000)
	}
	if v, ok := pauseResp.Data.(bool); ok {
		m.state.Paused = v
	}
	st := m.state
	m.mu.Unlock()
	if m.onState != nil {
		m.onState(st)
	}
}

// Load starts playback of filePath at startMs for itemID.
func (m *MPV) Load(itemID, filePath string, startMs int64) error {
	m.mu.Lock()
	err := m.ensureWindowAndProcess()
	if err == nil {
		m.state.ItemID = itemID
		m.state.Playing = true
		m.state.Paused = false
		m.state.PositionMs = startMs
		m.state.LoopA = nil
		m.state.LoopB = nil
		m.state.Error = ""
		m.applyBoundsLocked() // SetBounds decides visibility, so a boss key during startup stays hidden
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}

	abs, err := filepath.Abs(filePath)
	if err == nil {
		filePath = abs
	}
	// Set before loading: seeking afterwards races with the file being opened.
	if _, err = m.sendCommand("set_property", "start", fmt.Sprintf("%.3f", float64(startMs)/1000.0)); err != nil {
		return err
	}
	_, err = m.sendCommand("loadfile", filePath, "replace")
	if err != nil {
		return err
	}
	_, _ = m.sendCommand("set_property", propLoopA, "no")
	_, _ = m.sendCommand("set_property", propLoopB, "no")
	_, _ = m.sendCommand("set_property", "pause", false)
	return nil
}

// SetBounds positions and shows the owned video popup window in physical client pixels.
func (m *MPV) SetBounds(x, y, w, h int32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clientX = x
	m.clientY = y
	m.width = w
	m.height = h
	m.visible = w > 0 && h > 0
	m.applyBoundsLocked()
}

// Hide conceals the video popup window (when returning to grid or boss key).
func (m *MPV) Hide() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.visible = false
	m.applyBoundsLocked()
}

// Command handles playback control actions from the UI.
func (m *MPV) Command(action string, value float64) error {
	switch strings.ToLower(action) {
	case "toggle-pause":
		_, err := m.sendCommand("cycle", "pause")
		return err
	case "pause":
		_, err := m.sendCommand("set_property", "pause", true)
		return err
	case "play":
		_, err := m.sendCommand("set_property", "pause", false)
		return err
	case "seek-abs":
		_, err := m.sendCommand("seek", value/1000.0, "absolute")
		return err
	case "seek-rel":
		_, err := m.sendCommand("seek", value/1000.0, "relative")
		return err
	case "volume":
		m.mu.Lock()
		m.state.Volume = value
		m.mu.Unlock()
		_, err := m.sendCommand("set_property", "volume", value)
		return err
	case "volume-rel":
		m.mu.Lock()
		vol := min(100, max(0, m.state.Volume+value))
		unmute := value > 0 && m.state.Muted
		m.state.Volume = vol
		if unmute {
			m.state.Muted = false
		}
		m.mu.Unlock()
		if unmute {
			if _, err := m.sendCommand("set_property", "mute", false); err != nil {
				return err
			}
		}
		_, err := m.sendCommand("set_property", "volume", vol)
		return err
	case "mute":
		muted := value > 0
		m.mu.Lock()
		m.state.Muted = muted
		m.mu.Unlock()
		_, err := m.sendCommand("set_property", "mute", muted)
		return err
	case "toggle-mute":
		m.mu.Lock()
		muted := !m.state.Muted
		m.state.Muted = muted
		m.mu.Unlock()
		_, err := m.sendCommand("set_property", "mute", muted)
		return err
	case "speed":
		m.mu.Lock()
		m.state.Speed = value
		m.mu.Unlock()
		_, err := m.sendCommand("set_property", "speed", value)
		return err
	case "ab-loop":
		m.mu.Lock()
		pos := m.state.PositionMs
		loopA := m.state.LoopA
		loopB := m.state.LoopB
		if loopA == nil {
			v := pos
			m.state.LoopA = &v
			m.mu.Unlock()
			_, err := m.sendCommand("set_property", propLoopA, float64(v)/1000.0)
			return err
		}
		if loopB == nil {
			v := pos
			m.state.LoopB = &v
			m.mu.Unlock()
			_, err := m.sendCommand("set_property", propLoopB, float64(v)/1000.0)
			return err
		}
		m.state.LoopA = nil
		m.state.LoopB = nil
		m.mu.Unlock()
		_, _ = m.sendCommand("set_property", propLoopA, "no")
		_, err := m.sendCommand("set_property", propLoopB, "no")
		return err
	case "frame-step":
		_, err := m.sendCommand("frame-step")
		return err
	case "stop":
		m.mu.Lock()
		m.state.Playing = false
		m.state.ItemID = ""
		m.visible = false
		m.applyBoundsLocked()
		m.mu.Unlock()
		_, err := m.sendCommand("stop")
		return err
	default:
		return fmt.Errorf("unknown player action: %s", action)
	}
}

// CaptureFrame saves the currently displayed video frame as a JPEG at destPath.
func (m *MPV) CaptureFrame(destPath string) (int64, error) {
	m.mu.Lock()
	pos := m.state.PositionMs
	m.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, err
	}
	_, err := m.sendCommand("screenshot-to-file", destPath, "video")
	return pos, err
}

// CurrentState returns the latest snapshot.
func (m *MPV) CurrentState() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// BossHide pauses, mutes, and hides the video window immediately.
func (m *MPV) BossHide() {
	m.Hide()
	m.mu.Lock()
	conn := m.conn
	m.state.Paused = true
	m.state.Muted = true
	m.mu.Unlock()
	if conn != nil {
		_, _ = m.sendCommand("set_property", "pause", true)
		_, _ = m.sendCommand("set_property", "mute", true)
	}
}

// Close shuts down mpv and exits the dedicated Win32 message-loop thread.
func (m *MPV) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	stop := m.stopPoll
	conn := m.conn
	cmd := m.cmd
	tid := m.hostTID
	m.conn = nil
	m.cmd = nil
	m.hostHWND = 0
	m.hostTID = 0
	m.visible = false
	m.mu.Unlock()

	if stop != nil {
		close(stop)
	}
	if conn != nil {
		_, _ = conn.Write([]byte("{\"command\":[\"quit\"]}\n"))
		_ = conn.Close()
	}
	if cmd != nil && cmd.Process != nil {
		time.Sleep(150 * time.Millisecond)
		_ = cmd.Process.Kill()
	}
	if tid != 0 {
		procPostThreadMessageW.Call(uintptr(tid), wmQuit, 0, 0)
	}
}
