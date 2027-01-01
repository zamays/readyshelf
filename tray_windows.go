package main

// The icon beside the clock, with Windows's own functions. Windows wants the
// icon, its menu and its questions all handled by one thread, which is run's.

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const trayPlace = "beside the clock (it may be behind the ^ arrow)"

var (
	user32  = syscall.NewLazyDLL("user32.dll")
	shell32 = syscall.NewLazyDLL("shell32.dll")

	getModuleHandle       = kernel32.NewProc("GetModuleHandleW")
	registerClassEx       = user32.NewProc("RegisterClassExW")
	registerWindowMessage = user32.NewProc("RegisterWindowMessageW")
	createWindowEx        = user32.NewProc("CreateWindowExW")
	destroyWindow         = user32.NewProc("DestroyWindow")
	defWindowProc         = user32.NewProc("DefWindowProcW")
	getMessage            = user32.NewProc("GetMessageW")
	dispatchMessage       = user32.NewProc("DispatchMessageW")
	postMessage           = user32.NewProc("PostMessageW")
	postQuitMessage       = user32.NewProc("PostQuitMessage")
	setForegroundWindow   = user32.NewProc("SetForegroundWindow")
	getSystemMetrics      = user32.NewProc("GetSystemMetrics")
	loadImage             = user32.NewProc("LoadImageW")
	loadIcon              = user32.NewProc("LoadIconW")
	createPopupMenu       = user32.NewProc("CreatePopupMenu")
	appendMenu            = user32.NewProc("AppendMenuW")
	trackPopupMenu        = user32.NewProc("TrackPopupMenu")
	destroyMenu           = user32.NewProc("DestroyMenu")
	messageBoxW           = user32.NewProc("MessageBoxW")
	shellNotifyIcon       = shell32.NewProc("Shell_NotifyIconW")
)

// Messages and flags, by Windows's names for them.
const (
	wmNull        = 0
	wmDestroy     = 0x02
	wmClose       = 0x10
	wmContextMenu = 0x7b
	wmUser        = 0x400
	wmIcon        = 0x8000 + 1 // ours: something happened to the icon
	wmAsk         = 0x8000 + 2 // ours: ask the question in winTray.why

	ninSelect    = wmUser     // pressed
	ninKeySelect = wmUser + 1 // chosen with the keyboard

	nimAdd, nimDelete, nimSetVersion = 0, 2, 4
	nifMessage, nifIcon, nifTip      = 1, 2, 4
	nifShowTip                       = 0x80

	mfGrayed, mfSeparator = 1, 0x800

	mbYesNo, mbIconError, mbIconQuestion = 4, 0x10, 0x20
	mbDefaultNo                          = 0x100
	mbForeground, mbTopmost              = 0x10000, 0x40000
	answerYes                            = 6
)

type windowClass struct {
	size, style                        uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	smallIcon                          uintptr
}

type windowMessage struct {
	window  uintptr
	message uint32
	w, l    uintptr
	time    uint32
	x, y    int32
	private uint32
}

// notifyIcon is NOTIFYICONDATAW.
type notifyIcon struct {
	size         uint32
	window       uintptr
	id, flags    uint32
	message      uint32
	icon         uintptr
	tip          [128]uint16
	state, mask  uint32
	info         [256]uint16
	version      uint32
	infoTitle    [64]uint16
	infoFlags    uint32
	guid         [4]uint32
	balloonImage uintptr
}

type winTray struct {
	picked func(string)
	window uintptr
	done   chan struct{}

	// Used only by the icon's thread.
	icon      uintptr
	restarted uint32 // the message that the taskbar has started again
	open      bool   // the menu
	asking    bool

	mu            sync.Mutex
	menu          []menuItem
	question, why string
}

// tray is the one icon there is, for windowProc.
var tray *winTray

// Windows allows only so many callbacks, and a class only once.
var (
	windowProc   = sync.OnceValue(func() uintptr { return syscall.NewCallback(handleMessage) })
	trayClass, _ = syscall.UTF16PtrFromString("ReadyShelfIcon")
)

func newTray(picked func(string)) (trayIcon, error) {
	t := &winTray{picked: picked, done: make(chan struct{})}
	started := make(chan error)
	go t.run(started)
	if err := <-started; err != nil {
		return nil, err
	}
	return t, nil
}

// run owns the icon until close.
func (t *winTray) run(started chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.done)
	tray = t
	instance, _, _ := getModuleHandle.Call(0)
	class := windowClass{proc: windowProc(), instance: instance, className: trayClass}
	class.size = uint32(unsafe.Sizeof(class))
	registerClassEx.Call(uintptr(unsafe.Pointer(&class))) // fails harmlessly the second time
	name, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	restarted, _, _ := registerWindowMessage.Call(uintptr(unsafe.Pointer(name)))
	t.restarted = uint32(restarted)
	t.icon = smallIcon(instance)
	// Never shown, but an ordinary window, as others do not hear of the taskbar.
	var err error
	t.window, _, err = createWindowEx.Call(0, uintptr(unsafe.Pointer(trayClass)), uintptr(unsafe.Pointer(trayClass)), 0, 0, 0, 0, 0, 0, 0, instance, 0)
	if t.window == 0 {
		started <- err
		return
	}
	// Without a taskbar yet, it is added when there is one.
	t.add()
	started <- nil
	var m windowMessage
	for {
		if more, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(more) <= 0 {
			return
		}
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// smallIcon is the program's own icon, or Windows's plain one in test programs.
func smallIcon(instance uintptr) uintptr {
	const smallWidth, smallHeight, imageIcon, plain = 49, 50, 1, 32512
	w, _, _ := getSystemMetrics.Call(smallWidth)
	h, _, _ := getSystemMetrics.Call(smallHeight)
	icon, _, _ := loadImage.Call(instance, 1, imageIcon, w, h, 0)
	if icon == 0 {
		icon, _, _ = loadIcon.Call(0, plain)
	}
	return icon
}

func (t *winTray) data() *notifyIcon {
	d := &notifyIcon{window: t.window, id: 1, flags: nifMessage | nifIcon | nifTip | nifShowTip, message: wmIcon, icon: t.icon, version: 4}
	d.size = uint32(unsafe.Sizeof(*d))
	tip, _ := syscall.UTF16FromString("ReadyShelf is running")
	copy(d.tip[:], tip)
	return d
}

func (t *winTray) add() {
	d := t.data()
	shellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(d)))
	shellNotifyIcon.Call(nimSetVersion, uintptr(unsafe.Pointer(d)))
}

func handleMessage(window, message, w, l uintptr) uintptr {
	t := tray
	switch uint32(message) {
	case t.restarted:
		t.add()
	case wmIcon:
		switch l & 0xffff {
		case ninSelect, ninKeySelect, wmContextMenu:
			t.showMenu(window, int16(w), int16(w>>16))
		}
	case wmAsk:
		t.askNow(window)
	case wmClose:
		shellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(t.data())))
		destroyWindow.Call(window)
	case wmDestroy:
		postQuitMessage.Call(0)
	default:
		r, _, _ := defWindowProc.Call(window, message, w, l)
		return r
	}
	return 0
}

// showMenu opens the menu at a place on the screen and waits for a choice.
func (t *winTray) showMenu(window uintptr, x, y int16) {
	if t.open || t.asking {
		return
	}
	t.open = true
	defer func() { t.open = false }()
	t.mu.Lock()
	items := t.menu
	t.mu.Unlock()
	menu, _, _ := createPopupMenu.Call()
	defer destroyMenu.Call(menu)
	for i, item := range items {
		flags := uintptr(0)
		switch {
		case item.Title == "":
			flags = mfSeparator
		case item.Action == "":
			flags = mfGrayed
		}
		// A single & would underline the next letter.
		title, err := syscall.UTF16PtrFromString(strings.ReplaceAll(item.Title, "&", "&&"))
		if err != nil {
			continue
		}
		appendMenu.Call(menu, flags, uintptr(i+1), uintptr(unsafe.Pointer(title)))
	}
	// Windows closes the menu on a click elsewhere only if this is in front.
	setForegroundWindow.Call(window)
	const rightButton, bottomAlign, noNotify, returnChoice = 2, 0x20, 0x80, 0x100
	chosen, _, _ := trackPopupMenu.Call(menu, rightButton|bottomAlign|noNotify|returnChoice, uintptr(x), uintptr(y), 0, window, 0)
	postMessage.Call(window, wmNull, 0, 0)
	if i := int(chosen) - 1; i >= 0 && i < len(items) && items[i].Action != "" {
		t.picked(items[i].Action)
	}
}

func (t *winTray) askNow(window uintptr) {
	if t.asking {
		return
	}
	t.asking = true
	defer func() { t.asking = false }()
	t.mu.Lock()
	question, why := t.question, t.why
	t.mu.Unlock()
	if messageBox(window, question, why+"\n\nQuit anyway?", mbYesNo|mbIconQuestion|mbDefaultNo) == answerYes {
		t.picked(pickQuitSure)
	}
}

func messageBox(window uintptr, title, text string, flags uintptr) uintptr {
	a, errA := syscall.UTF16PtrFromString(title)
	b, errB := syscall.UTF16PtrFromString(text)
	if errors.Join(errA, errB) != nil {
		return 0
	}
	answer, _, _ := messageBoxW.Call(window, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(a)), flags|mbForeground|mbTopmost)
	return answer
}

func (t *winTray) show(menu []menuItem) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.menu = menu
}

func (t *winTray) askQuit(question, why string) {
	t.mu.Lock()
	t.question, t.why = question, why
	t.mu.Unlock()
	postMessage.Call(t.window, wmAsk, 0, 0)
}

func (t *winTray) gone() <-chan struct{} { return t.done }

func (t *winTray) close() {
	postMessage.Call(t.window, wmClose, 0, 0)
	select {
	case <-t.done:
	case <-time.After(2 * time.Second): // it goes when the program does
	}
}
