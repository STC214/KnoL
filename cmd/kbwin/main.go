package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unsafe"
)

const (
	appIconID      = 101
	buttonSaveID   = 1001
	buttonUpdateID = 1002
	buttonTransID  = 1003
	buttonModelsID = 1004
	statusID       = 1005
	proxyEditID    = 1006
	apiKeyBaseID   = 1200
	modelBaseID    = 1300

	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsBorder           = 0x00800000
	wsVScroll          = 0x00200000
	bsPushButton       = 0x00000000
	bsGroupBox         = 0x00000007
	ssLeft             = 0x00000000
	esAutoHScroll      = 0x00000080
	esAutoVScroll      = 0x00000040
	esMultiline        = 0x00000004
	cbsDropdown        = 0x00000002
	cwUseDefault       = 0x80000000
	colorWindow        = 5
	gclpHbrBackground  = -10

	wmCreate     = 0x0001
	wmCommand    = 0x0111
	wmDestroy    = 0x0002
	wmGetText    = 0x000D
	wmSetIcon    = 0x0080
	wmSetText    = 0x000C
	wmGetTextLen = 0x000E
	wmSetFont    = 0x0030
	wmAppStatus  = 0x8001
	wmAppModels  = 0x8002
	cbAddString  = 0x0143
	cbReset      = 0x014B

	iconSmall = 0
	iconBig   = 1
	imageIcon = 1
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	gdi32                = syscall.NewLazyDLL("gdi32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procLoadCursorW      = user32.NewProc("LoadCursorW")
	procLoadImageW       = user32.NewProc("LoadImageW")
	procPostMessageW     = user32.NewProc("PostMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procSendMessageW     = user32.NewProc("SendMessageW")
	procSetWindowTextW   = user32.NewProc("SetWindowTextW")
	procShowWindow       = user32.NewProc("ShowWindow")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procCreateFontW      = gdi32.NewProc("CreateFontW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")

	statusHandle   uintptr
	proxyEdit      uintptr
	apiKeyEdits    map[string]uintptr
	modelEdits     map[string]uintptr
	rootDir        string
	mainHwnd       uintptr
	statusMu       sync.Mutex
	statusQueue    []string
	catalogMu      sync.Mutex
	pendingCatalog *modelCatalog
	proxyMu        sync.RWMutex
	activeProxyURL string
	taskBusy       int32
	uiFont         uintptr
	titleFont      uintptr
	hintFont       uintptr
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}
type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}
type sourceConfig struct {
	Topics []topicSources `json:"topics"`
}
type topicSources struct {
	Name    string       `json:"name"`
	Output  string       `json:"output"`
	Sources []feedSource `json:"sources"`
}
type feedSource struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Type string `json:"type"`
}
type aiConfig struct {
	Providers map[string]aiProviderConfig `json:"providers"`
	ProxyURL  string                      `json:"proxy_url,omitempty"`
}
type aiProviderConfig struct {
	Keys  []string `json:"keys"`
	Model string   `json:"model"`
}
type modelCatalog struct {
	UpdatedAt string              `json:"updated_at"`
	Providers map[string][]string `json:"providers"`
}
type providerInfo struct{ ID, Label, Hint, DefaultModel, URL, EnvKey string }
type rssDoc struct {
	Channel struct {
		Title string    `xml:"title"`
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	Entries []rssItem `xml:"entry"`
}
type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	Summary     string `xml:"summary"`
	Published   string `xml:"pubDate"`
	Updated     string `xml:"updated"`
}
type translator interface {
	Translate(text, source, target string) (string, error)
	Name() string
}

func main() {
	var err error
	rootDir, err = findProjectRoot()
	if err != nil {
		rootDir = "."
	}
	_ = ensureDefaultConfig(rootDir)
	runWindow()
}

func runWindow() {
	instance, _, _ := procGetModuleHandleW.Call(0)
	className := utf16Ptr("KBWin32Window")
	cursor, _, _ := procLoadCursorW.Call(0, uintptr(32512))
	bigIcon := loadAppIcon(instance, 32)
	smallIcon := loadAppIcon(instance, 16)
	wc := wndClassEx{Size: uint32(unsafe.Sizeof(wndClassEx{})), WndProc: syscall.NewCallback(windowProc), Instance: instance, Cursor: cursor, Background: 6, ClassName: className, Icon: bigIcon, IconSm: smallIcon}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(utf16Ptr(z("e585ace5bc80e7a791e68a80e79fa5e8af86e5ba93")))), wsOverlappedWindow|wsVisible, cwUseDefault, cwUseDefault, 1040, 700, 0, 0, instance, 0)
	mainHwnd = hwnd
	if bigIcon != 0 {
		sendMessage(hwnd, wmSetIcon, iconBig, bigIcon)
	}
	if smallIcon != 0 {
		sendMessage(hwnd, wmSetIcon, iconSmall, smallIcon)
	}
	procShowWindow.Call(hwnd, 1)
	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func loadAppIcon(instance uintptr, size int32) uintptr {
	h, _, _ := procLoadImageW.Call(instance, uintptr(appIconID), imageIcon, uintptr(size), uintptr(size), 0)
	return h
}

func windowProc(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	switch message {
	case wmAppStatus:
		if text, ok := popStatus(); ok {
			setStatusDirect(text)
		}
		return 0
	case wmAppModels:
		if catalog, ok := popPendingCatalog(); ok {
			applyModelCatalog(catalog)
		}
		return 0
	case wmCreate:
		createFonts()
		buildUI(hwnd)
		setStatusDirect(z("e7aa97e58fa3e5b7b2e590afe58aa8e38082e5a682e99c80e8bdbde585a5e9858de7bdaeefbc8ce8afb7e782b9e4bf9de5ad98e9858de7bdaeefbc9be6a8a1e59e8be98089e9a1b9e58fafe782b9e588b7e696b0e6a8a1e59e8be38082"))
		return 0
	case wmCommand:
		id := int(wparam & 0xffff)
		switch id {
		case buttonSaveID:
			if err := saveAIConfigFromUI(); err != nil {
				setStatusDirect(z("e4bf9de5ad98e5a4b1e8b4a53a20") + err.Error())
			} else {
				setStatusDirect(z("414920e9858de7bdaee5b7b2e4bf9de5ad98e38082"))
			}
		case buttonUpdateID:
			if !beginTask() {
				setStatusDirect(z("e5b7b2e69c89e4bbbb e58aa1e6ada3e59ca8e8bf90e8a18cefbc8ce8afb7e7a88de7ad89e38082"))
				return 0
			}
			setActiveProxyFromUI()
			go func() {
				defer endTask()
				postStatus(z("e6ada3e59ca8e69bb4e696b0e585ace5bc80e69da5e6ba902e2e2e"))
				out, err := runUpdate(rootDir)
				if err != nil {
					postStatus(z("e69bb4e696b0e5a4b1e8b4a53a20") + err.Error())
					return
				}
				postStatus(z("e69bb4e696b0e5ae8ce688903a20") + out)
			}()
		case buttonModelsID:
			if !beginTask() {
				setStatusDirect(z("e5b7b2e69c89e4bbbb e58aa1e6ada3e59ca8e8bf90e8a18cefbc8ce8afb7e7a88de7ad89e38082"))
				return 0
			}
			cfg := configFromUI()
			setActiveProxy(cfg.ProxyURL)
			go func() {
				defer endTask()
				postStatus(z("e6ada3e59ca8e68ea2e6b58be585ace5bc80e69c80e696b0e6a8a1e59e8b2e2e2e"))
				catalog, err := refreshModelCatalog(rootDir, cfg)
				if err != nil {
					postStatus(z("e588b7e696b0e6a8a1e59e8be5a4b1e8b4a53a20") + err.Error())
					return
				}
				postModelCatalog(catalog)
				postStatus(z("e6a8a1e59e8be98089e9a1b9e5b7b2e69bb4e696b0e38082"))
			}()
		case buttonTransID:
			if !beginTask() {
				setStatusDirect(z("e5b7b2e69c89e4bbbb e58aa1e6ada3e59ca8e8bf90e8a18cefbc8ce8afb7e7a88de7ad89e38082"))
				return 0
			}
			setActiveProxyFromUI()
			go func() {
				defer endTask()
				postStatus(z("e6ada3e59ca8e68c89e9a286e59f9fe98089e68ba94149efbc8ce5b9b6e7949fe68890e4b8ade88bb1e69687e5afb9e785a7e7bfbbe8af912e2e2e"))
				out, err := runTranslate(rootDir)
				if err != nil {
					postStatus(z("e7bfbbe8af91e5a4b1e8b4a53a20") + err.Error())
					return
				}
				postStatus(z("e7bfbbe8af91e5ae8ce688903a20") + out)
			}()
		}
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wparam, lparam)
	return ret
}

func buildUI(hwnd uintptr) {
	title := createStatic(hwnd, z("e585ace5bc80e7a791e68a80e79fa5e8af86e5ba93"), 0, 32, 18, 430, 36)
	setControlFont(title, titleFont)
	subtitle := createStatic(hwnd, z("e6af8fe4b8aae69c8de58aa1e58fafe5a1abe58699e5a49ae4b8aa415049204b6579efbc8ce4b880e8a18ce4b880e4b8aae38082e7bfbbe8af91e697b6e68c89e9a286e59f9fe887aae58aa8e98089e68ba9e69c8de58aa1efbc8ce9990e9a29de68896e9990e6b581e4bc9ae887aae58aa8e58887e68da2e38082"), 0, 32, 58, 920, 24)
	setControlFont(subtitle, hintFont)
	proxyLabel := createStatic(hwnd, z("e4bba3e79086e69c8de58aa1"), 0, 32, 90, 82, 24)
	setControlFont(proxyLabel, hintFont)
	proxyEdit = createEdit(hwnd, "", proxyEditID, 118, 86, 390, 26)
	proxyHint := createStatic(hwnd, "e.g. http://127.0.0.1:7890  /  socks5://127.0.0.1:1080", 0, 524, 90, 430, 22)
	setControlFont(proxyHint, hintFont)
	createProviderCards(hwnd)
	createButton(hwnd, z("e4bf9de5ad98e9858de7bdae"), buttonSaveID, 86, 544, 170, 42)
	createButton(hwnd, z("e588b7e696b0e6a8a1e59e8b"), buttonModelsID, 314, 544, 170, 42)
	createButton(hwnd, z("e69bb4e696b0e79fa5e8af86e5ba93"), buttonUpdateID, 542, 544, 170, 42)
	createButton(hwnd, z("e887aae58aa8e7bfbbe8af91"), buttonTransID, 770, 544, 170, 42)
	statusHandle = createStatic(hwnd, z("e5b0b1e7bbaae38082415049204b657920e4bc9ae4bf9de5ad98e588b0206b6e6f776c656467655f626173652f61695f636f6e6669672e6a736f6ee38082"), statusID, 32, 608, 930, 36)
	setControlFont(statusHandle, hintFont)
}

func createProviderCards(hwnd uintptr) {
	apiKeyEdits = map[string]uintptr{}
	modelEdits = map[string]uintptr{}
	positions := [][2]int32{{32, 124}, {526, 124}, {32, 330}, {526, 330}}
	for i, p := range freeQuotaProviders() {
		x, y := positions[i][0], positions[i][1]
		group := createGroup(hwnd, p.Label, 0, x, y, 456, 188)
		setControlFont(group, uiFont)
		hint := createStatic(hwnd, p.Hint, 0, x+20, y+30, 410, 22)
		setControlFont(hint, hintFont)
		modelLabel := createStatic(hwnd, z("e6a8a1e59e8b"), 0, x+20, y+64, 52, 22)
		setControlFont(modelLabel, hintFont)
		modelEdits[p.ID] = createCombo(hwnd, p.DefaultModel, modelBaseID+i, x+78, y+60, 348, 168)
		keysLabel := createStatic(hwnd, z("415049204b657973efbc88e4b880e8a18ce4b880e4b8aaefbc8ce9a29de5baa6e6bba1e4bc9ae887aae58aa8e68da2efbc89"), 0, x+20, y+98, 370, 22)
		setControlFont(keysLabel, hintFont)
		apiKeyEdits[p.ID] = createMultilineEdit(hwnd, "", apiKeyBaseID+i, x+20, y+122, 406, 48)
	}
}
func createButton(parent uintptr, text string, id int, x, y, w, h int32) uintptr {
	return createControl(parent, "BUTTON", text, wsChild|wsVisible|bsPushButton, id, x, y, w, h)
}
func createGroup(parent uintptr, text string, id int, x, y, w, h int32) uintptr {
	return createControl(parent, "BUTTON", text, wsChild|wsVisible|bsGroupBox, id, x, y, w, h)
}
func createStatic(parent uintptr, text string, id int, x, y, w, h int32) uintptr {
	return createControl(parent, "STATIC", text, wsChild|wsVisible|ssLeft, id, x, y, w, h)
}
func createEdit(parent uintptr, text string, id int, x, y, w, h int32) uintptr {
	return createControl(parent, "EDIT", text, wsChild|wsVisible|wsBorder|esAutoHScroll, id, x, y, w, h)
}
func createCombo(parent uintptr, text string, id int, x, y, w, h int32) uintptr {
	hwnd := createControl(parent, "COMBOBOX", "", wsChild|wsVisible|wsBorder|wsVScroll|cbsDropdown, id, x, y, w, h)
	setWindowText(hwnd, text)
	return hwnd
}
func createMultilineEdit(parent uintptr, text string, id int, x, y, w, h int32) uintptr {
	return createControl(parent, "EDIT", text, wsChild|wsVisible|wsBorder|wsVScroll|esMultiline|esAutoVScroll, id, x, y, w, h)
}
func createControl(parent uintptr, class, text string, style uintptr, id int, x, y, width, height int32) uintptr {
	h, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(utf16Ptr(class))), uintptr(unsafe.Pointer(utf16Ptr(text))), style, uintptr(x), uintptr(y), uintptr(width), uintptr(height), parent, uintptr(id), 0, 0)
	setControlFont(h, uiFont)
	return h
}
func createFonts() {
	if uiFont != 0 {
		return
	}
	uiFont = createFont(-17, 400)
	titleFont = createFont(-28, 600)
	hintFont = createFont(-15, 400)
}
func createFont(height, weight int32) uintptr {
	font, _, _ := procCreateFontW.Call(
		uintptr(uint32(height)),
		0,
		0,
		0,
		uintptr(uint32(weight)),
		0,
		0,
		0,
		1,
		0,
		0,
		5,
		0,
		uintptr(unsafe.Pointer(utf16Ptr("Microsoft YaHei UI"))),
	)
	return font
}
func setControlFont(handle, font uintptr) {
	if handle != 0 && font != 0 {
		sendMessage(handle, wmSetFont, font, 1)
	}
}
func setStatusDirect(text string) {
	if statusHandle != 0 {
		procSetWindowTextW.Call(statusHandle, uintptr(unsafe.Pointer(utf16Ptr(text))))
	}
}
func postStatus(text string) {
	statusMu.Lock()
	statusQueue = append(statusQueue, text)
	statusMu.Unlock()
	if mainHwnd != 0 {
		procPostMessageW.Call(mainHwnd, wmAppStatus, 0, 0)
	}
}
func postModelCatalog(catalog modelCatalog) {
	catalogMu.Lock()
	pendingCatalog = &catalog
	catalogMu.Unlock()
	if mainHwnd != 0 {
		procPostMessageW.Call(mainHwnd, wmAppModels, 0, 0)
	}
}

func popPendingCatalog() (modelCatalog, bool) {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	if pendingCatalog == nil {
		return modelCatalog{}, false
	}
	catalog := *pendingCatalog
	pendingCatalog = nil
	return catalog, true
}
func popStatus() (string, bool) {
	statusMu.Lock()
	defer statusMu.Unlock()
	if len(statusQueue) == 0 {
		return "", false
	}
	text := statusQueue[0]
	statusQueue = statusQueue[1:]
	return text, true
}
func beginTask() bool { return atomic.CompareAndSwapInt32(&taskBusy, 0, 1) }
func endTask()        { atomic.StoreInt32(&taskBusy, 0) }
func setWindowText(handle uintptr, text string) {
	procSendMessageW.Call(handle, wmSetText, 0, uintptr(unsafe.Pointer(utf16Ptr(text))))
}
func getWindowText(handle uintptr) string {
	n, _, _ := procSendMessageW.Call(handle, wmGetTextLen, 0, 0)
	buf := make([]uint16, int(n)+1)
	procSendMessageW.Call(handle, wmGetText, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	return syscall.UTF16ToString(buf)
}
func sendMessage(handle uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	ret, _, _ := procSendMessageW.Call(handle, uintptr(msg), wparam, lparam)
	return ret
}
func utf16Ptr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func z(h string) string {
	key := strings.ReplaceAll(h, " ", "")
	if text, ok := zhText[key]; ok {
		return text
	}
	if text, ok := zhText[h]; ok {
		return text
	}
	b, err := hex.DecodeString(key)
	if err != nil {
		return h
	}
	return string(b)
}

var zhText = map[string]string{
	"e585ace5bc80e7a791e68a80e79fa5e8af86e5ba93": "\u516c\u5f00\u79d1\u6280\u77e5\u8bc6\u5e93",
	"e6af8fe4b8aae69c8de58aa1e58fafe5a1abe58699e5a49ae4b8aa415049204b6579efbc8ce4b880e8a18ce4b880e4b8aae38082e7bfbbe8af91e697b6e68c89e9a286e59f9fe887aae58aa8e98089e68ba9e69c8de58aa1efbc8ce9990e9a29de68896e9990e6b581e4bc9ae887aae58aa8e58887e68da2e38082": "\u6bcf\u4e2a\u670d\u52a1\u53ef\u586b\u5199\u591a\u4e2a API Key\uff0c\u4e00\u884c\u4e00\u4e2a\u3002\u7ffb\u8bd1\u65f6\u6309\u9886\u57df\u81ea\u52a8\u9009\u62e9\u670d\u52a1\uff0c\u9047\u5230\u9650\u989d\u6216\u9650\u6d41\u4f1a\u81ea\u52a8\u5207\u6362\u3002",
	"e4bba3e79086e69c8de58aa1":       "\u4ee3\u7406\u670d\u52a1",
	"e4bf9de5ad98e9858de7bdae":       "\u4fdd\u5b58\u914d\u7f6e",
	"e588b7e696b0e6a8a1e59e8b":       "\u5237\u65b0\u6a21\u578b",
	"e69bb4e696b0e79fa5e8af86e5ba93": "\u66f4\u65b0\u77e5\u8bc6\u5e93",
	"e887aae58aa8e7bfbbe8af91":       "\u81ea\u52a8\u7ffb\u8bd1",
	"e5b0b1e7bbaae38082415049204b657920e4bc9ae4bf9de5ad98e588b0206b6e6f776c656467655f626173652f61695f636f6e6669672e6a736f6ee38082":                                                               "\u5c31\u7eea\u3002API Key \u4f1a\u4fdd\u5b58\u5230 knowledge_base/ai_config.json\u3002",
	"e7aa97e58fa3e5b7b2e590afe58aa8e38082e5a682e99c80e8bdbde585a5e9858de7bdaeefbc8ce8afb7e782b9e4bf9de5ad98e9858de7bdaeefbc9be6a8a1e59e8be98089e9a1b9e58fafe782b9e588b7e696b0e6a8a1e59e8be38082": "\u7a97\u53e3\u5df2\u542f\u52a8\u3002\u5982\u9700\u8f7d\u5165\u914d\u7f6e\uff0c\u8bf7\u70b9\u4fdd\u5b58\u914d\u7f6e\uff1b\u6a21\u578b\u9009\u9879\u53ef\u70b9\u5237\u65b0\u6a21\u578b\u3002",
	"e4bf9de5ad98e5a4b1e8b4a53a20":                                                   "\u4fdd\u5b58\u5931\u8d25: ",
	"414920e9858de7bdaee5b7b2e4bf9de5ad98e38082":                                     "AI \u914d\u7f6e\u5df2\u4fdd\u5b58\u3002",
	"e5b7b2e69c89e4bbbbe58aa1e6ada3e59ca8e8bf90e8a18cefbc8ce8afb7e7a88de7ad89e38082": "\u5df2\u6709\u4efb\u52a1\u6b63\u5728\u8fd0\u884c\uff0c\u8bf7\u7a0d\u7b49\u3002",
	"e6ada3e59ca8e69bb4e696b0e585ace5bc80e69da5e6ba902e2e2e":                         "\u6b63\u5728\u66f4\u65b0\u516c\u5f00\u6765\u6e90...",
	"e69bb4e696b0e5a4b1e8b4a53a20":                                                   "\u66f4\u65b0\u5931\u8d25: ",
	"e69bb4e696b0e5ae8ce688903a20":                                                   "\u66f4\u65b0\u5b8c\u6210: ",
	"e6ada3e59ca8e68ea2e6b58be585ace5bc80e69c80e696b0e6a8a1e59e8b2e2e2e":             "\u6b63\u5728\u63a2\u6d4b\u516c\u5f00\u6700\u65b0\u6a21\u578b...",
	"e588b7e696b0e6a8a1e59e8be5a4b1e8b4a53a20":                                       "\u5237\u65b0\u6a21\u578b\u5931\u8d25: ",
	"e6a8a1e59e8be98089e9a1b9e5b7b2e69bb4e696b0e38082":                               "\u6a21\u578b\u9009\u9879\u5df2\u66f4\u65b0\u3002",
	"e6ada3e59ca8e68c89e9a286e59f9fe98089e68ba94149efbc8ce5b9b6e7949fe68890e4b8ade88bb1e69687e5afb9e785a7e7bfbbe8af912e2e2e": "\u6b63\u5728\u6309\u9886\u57df\u9009\u62e9 AI\uff0c\u5e76\u751f\u6210\u4e2d\u82f1\u6587\u5bf9\u7167\u7ffb\u8bd1...",
	"e7bfbbe8af91e5a4b1e8b4a53a20": "\u7ffb\u8bd1\u5931\u8d25: ",
	"e7bfbbe8af91e5ae8ce688903a20": "\u7ffb\u8bd1\u5b8c\u6210: ",
	"e6a8a1e59e8b":                 "\u6a21\u578b",
	"415049204b657973efbc88e4b880e8a18ce4b880e4b8aaefbc8ce9a29de5baa6e6bba1e4bc9ae887aae58aa8e68da2efbc89": "API Keys\uff08\u4e00\u884c\u4e00\u4e2a\uff0c\u989d\u5ea6\u6ee1\u4f1a\u81ea\u52a8\u6362\uff09",
	"e9809ae4b989e58d83e997ae202f20e998bfe9878ce799bee782bc":                                               "\u901a\u4e49\u5343\u95ee / \u963f\u91cc\u767e\u70bc",
	"e4b8ade69687e68a80e69cafe69687e6a1a3e5928ce69cafe8afade4b880e887b4e680a7e4bc98e58588":                 "\u4e2d\u6587\u6280\u672f\u6587\u6863\u548c\u672f\u8bed\u4e00\u81f4\u6027\u4f18\u5148",
	"e699bae8b0b120474c4d20466c617368":                                                                     "\u667a\u8c31 GLM Flash",
	"e4b8ade69687e8a1a8e8bebeefbc8ce6a682e5bfb5e8a7a3e9878ae5928ce8bdbbe9878fe4bbbbe58aa1":                 "\u4e2d\u6587\u8868\u8fbe\u3001\u6982\u5ff5\u89e3\u91ca\u548c\u8f7b\u91cf\u4efb\u52a1",
	"4f70656e526f7574657220e5858de8b4b9e6a8a1e59e8b":                                                       "OpenRouter \u514d\u8d39\u6a21\u578b",
	"e58fafe68ea5e5858de8b4b9e6a8a1e59e8befbc8ce98082e59088e8a1a5e4bd8de5928ce5859ce5ba95":                 "\u53ef\u63a5\u514d\u8d39\u6a21\u578b\uff0c\u9002\u5408\u8865\u4f4d\u548c\u515c\u5e95",
	"476f6f676c652047656d696e6920e5858de8b4b9e9a29de5baa6":                                                 "Google Gemini \u514d\u8d39\u989d\u5ea6",
	"e88bb1e69687e7a791e68a80e69d90e69699efbc8ce58cbbe5ada6e5928ce995bfe69687e69cace4bc98e58588":           "\u82f1\u6587\u79d1\u6280\u6750\u6599\u3001\u533b\u5b66\u548c\u957f\u6587\u672c\u4f18\u5148",
	"e9858de7bdae4b8bae7a9ba":                                    "\u914d\u7f6e\u4e3a\u7a7a",
	"e8afb7e887b3e5b091e5a1abe58699e4b880e4b8aa20415049204b6579": "\u8bf7\u81f3\u5c11\u586b\u5199\u4e00\u4e2a API Key",
}

func freeQuotaProviders() []providerInfo {
	return []providerInfo{
		{ID: "dashscope", Label: z("e9809ae4b989e58d83e997ae202f20e998bfe9878ce799bee782bc"), Hint: z("e4b8ade69687e68a80e69cafe69687e6a1a3e5928ce69cafe8afade4b880e887b4e680a7e4bc98e58588"), DefaultModel: "qwen3.6-plus", URL: "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions", EnvKey: "DASHSCOPE_API_KEY"},
		{ID: "zhipu", Label: z("e699bae8b0b120474c4d20466c617368"), Hint: z("e4b8ade69687e8a1a8e8bebeefbc8ce6a682e5bfb5e8a7a3e9878ae5928ce8bdbbe9878fe4bbbb e58aa1"), DefaultModel: "glm-5.1-flash", URL: "https://open.bigmodel.cn/api/paas/v4/chat/completions", EnvKey: "ZHIPU_API_KEY"},
		{ID: "openrouter", Label: z("4f70656e526f7574657220e5858de8b4b9e6a8a1e59e8b"), Hint: z("e58fafe68ea5e5858de8b4b9e6a8a1e59e8befbc8ce98082e59088e8a1a5e4bd8de5928ce5859ce5ba95"), DefaultModel: "openrouter/free", URL: "https://openrouter.ai/api/v1/chat/completions", EnvKey: "OPENROUTER_API_KEY"},
		{ID: "gemini", Label: z("476f6f676c652047656d696e6920e5858de8b4b9e9a29de5baa6"), Hint: z("e88bb1e69687e7a791e68a80e69d90e69699efbc8ce58cbbe5ada6e5928ce995bfe69687e69cace4bc98e58588"), DefaultModel: "gemini-3.1-flash-lite", EnvKey: "GEMINI_API_KEY"},
	}
}

func builtinModelOptions(providerID string) []string {
	switch providerID {
	case "dashscope":
		return []string{
			"qwen3.6-plus",
			"qwen3.6-max",
			"qwen3.6-flash",
			"qwen-plus",
			"qwen-max",
			"qwen-turbo",
			"qwen-long",
		}
	case "zhipu":
		return []string{
			"glm-5.1-flash",
			"glm-5.1",
			"glm-4.5",
			"glm-4.5-air",
			"glm-4-plus",
			"glm-4-flash",
		}
	case "openrouter":
		return []string{
			"openrouter/free",
			"google/gemini-3.1-flash-lite:free",
			"qwen/qwen3.5-vl-32b-instruct:free",
			"z-ai/glm-5.1-air:free",
		}
	case "gemini":
		return []string{
			"gemini-3.1-flash-lite",
			"gemini-3.1-pro",
			"gemini-3-flash-preview",
			"gemini-3-pro",
			"gemini-2.5-pro",
			"gemini-2.5-flash",
			"gemini-2.5-flash-lite",
		}
	default:
		if p, ok := providerByID(providerID); ok {
			return []string{p.DefaultModel}
		}
		return nil
	}
}
func providerByID(id string) (providerInfo, bool) {
	for _, p := range freeQuotaProviders() {
		if p.ID == id {
			return p, true
		}
	}
	return providerInfo{}, false
}
func aiConfigPath(root string) string { return filepath.Join(root, "knowledge_base", "ai_config.json") }
func loadAIConfig(root string) (aiConfig, error) {
	data, err := os.ReadFile(aiConfigPath(root))
	if err != nil {
		return aiConfig{}, err
	}
	var cfg aiConfig
	if err := json.Unmarshal(data, &cfg); err == nil && len(cfg.Providers) > 0 {
		return cfg, nil
	}
	var old struct {
		Provider string `json:"provider"`
		APIKey   string `json:"api_key"`
		Model    string `json:"model"`
	}
	if err := json.Unmarshal(data, &old); err != nil {
		return aiConfig{}, err
	}
	if old.Provider == "" || old.APIKey == "" {
		return aiConfig{}, errors.New(z("e9858de7bdae4b8bae7a9ba"))
	}
	return aiConfig{Providers: map[string]aiProviderConfig{old.Provider: {Keys: []string{old.APIKey}, Model: old.Model}}}, nil
}
func saveAIConfig(root string, cfg aiConfig) error {
	if len(cfg.Providers) == 0 {
		return errors.New(z("e8afb7e887b3e5b091e5a1abe58699e4b880e4b8aa20415049204b6579"))
	}
	if cfg.ProxyURL != "" {
		if _, err := url.ParseRequestURI(cfg.ProxyURL); err != nil {
			return fmt.Errorf("proxy_url invalid: %w", err)
		}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(aiConfigPath(root), data, 0600)
}
func loadAIConfigIntoUI() {
	cfg, err := loadAIConfig(rootDir)
	if err != nil {
		loadEnvKeysIntoUI()
		return
	}
	for id, c := range cfg.Providers {
		if h := apiKeyEdits[id]; h != 0 {
			setWindowText(h, strings.Join(c.Keys, "\r\n"))
		}
		if h := modelEdits[id]; h != 0 && c.Model != "" {
			setWindowText(h, c.Model)
		}
	}
	if proxyEdit != 0 {
		setWindowText(proxyEdit, cfg.ProxyURL)
	}
}
func loadEnvKeysIntoUI() {
	for _, p := range freeQuotaProviders() {
		if key := strings.TrimSpace(os.Getenv(p.EnvKey)); key != "" {
			setWindowText(apiKeyEdits[p.ID], key)
		}
	}
}
func saveAIConfigFromUI() error {
	cfg := configFromUI()
	setActiveProxy(cfg.ProxyURL)
	return saveAIConfig(rootDir, cfg)
}

func configFromUI() aiConfig {
	cfg := aiConfig{Providers: map[string]aiProviderConfig{}}
	if proxyEdit != 0 {
		cfg.ProxyURL = strings.TrimSpace(getWindowText(proxyEdit))
	}
	for _, p := range freeQuotaProviders() {
		keys := parseKeys(getWindowText(apiKeyEdits[p.ID]))
		if len(keys) == 0 {
			continue
		}
		model := strings.TrimSpace(getWindowText(modelEdits[p.ID]))
		if model == "" {
			model = p.DefaultModel
		}
		cfg.Providers[p.ID] = aiProviderConfig{Keys: keys, Model: model}
	}
	return cfg
}
func parseKeys(s string) []string {
	s = strings.ReplaceAll(s, ",", "\n")
	lines := strings.Split(s, "\n")
	seen := map[string]bool{}
	var keys []string
	for _, line := range lines {
		key := strings.TrimSpace(line)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	return keys
}

func modelCatalogPath(root string) string {
	return filepath.Join(root, "knowledge_base", "model_catalog.json")
}

func loadModelCatalog(root string) (modelCatalog, error) {
	data, err := os.ReadFile(modelCatalogPath(root))
	if err != nil {
		return modelCatalog{}, err
	}
	var catalog modelCatalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		return modelCatalog{}, err
	}
	return catalog, nil
}

func saveModelCatalog(root string, catalog modelCatalog) error {
	data, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(modelCatalogPath(root), data, 0644)
}

func applyModelCatalog(catalog modelCatalog) {
	for _, p := range freeQuotaProviders() {
		options := append(builtinModelOptions(p.ID), catalog.Providers[p.ID]...)
		addModelOptions(p.ID, uniqueStrings(options))
	}
}

func addModelOptions(providerID string, models []string) {
	h := modelEdits[providerID]
	if h == 0 {
		return
	}
	current := strings.TrimSpace(getWindowText(h))
	sendMessage(h, cbReset, 0, 0)
	for i, model := range models {
		if i >= 80 {
			break
		}
		model = strings.TrimSpace(model)
		if model == "" {
			continue
		}
		sendMessage(h, cbAddString, 0, uintptr(unsafe.Pointer(utf16Ptr(model))))
	}
	if current != "" {
		setWindowText(h, current)
	} else if len(models) > 0 {
		setWindowText(h, models[0])
	}
}

func refreshModelCatalog(root string, cfg aiConfig) (modelCatalog, error) {
	catalog := modelCatalog{UpdatedAt: time.Now().Format(time.RFC3339), Providers: map[string][]string{}}
	var errs []string
	for _, p := range freeQuotaProviders() {
		models, err := fetchProviderModels(p, cfg.Providers[p.ID])
		if err != nil {
			errs = append(errs, p.ID+": "+err.Error())
		}
		catalog.Providers[p.ID] = uniqueStrings(append(builtinModelOptions(p.ID), models...))
	}
	if err := saveModelCatalog(root, catalog); err != nil {
		return catalog, err
	}
	if len(errs) > 0 {
		return catalog, nil
	}
	return catalog, nil
}

func fetchProviderModels(p providerInfo, cfg aiProviderConfig) ([]string, error) {
	switch p.ID {
	case "gemini":
		key := firstKey(cfg.Keys)
		if key == "" {
			return builtinModelOptions(p.ID), nil
		}
		return fetchGeminiModels(key)
	case "openrouter":
		return fetchOpenRouterModels()
	default:
		key := firstKey(cfg.Keys)
		if key == "" {
			return builtinModelOptions(p.ID), nil
		}
		return fetchOpenAICompatibleModels(strings.TrimSuffix(strings.Replace(p.URL, "/chat/completions", "", 1), "/"), key)
	}
}

func fetchOpenRouterModels() ([]string, error) {
	return fetchModelsJSON("https://openrouter.ai/api/v1/models", "")
}

func fetchOpenAICompatibleModels(baseURL, key string) ([]string, error) {
	return fetchModelsJSON(baseURL+"/models", key)
}

func fetchModelsJSON(url, key string) ([]string, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PerSearchKnowledgeBase/1.0")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := newHTTPClient(20 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(data))
	}
	var parsed struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	var models []string
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			id = strings.TrimSpace(item.Name)
		}
		if id != "" {
			models = append(models, id)
		}
	}
	return models, nil
}

func fetchGeminiModels(key string) ([]string, error) {
	req, err := http.NewRequest(http.MethodGet, "https://generativelanguage.googleapis.com/v1beta/models?key="+key, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PerSearchKnowledgeBase/1.0")
	resp, err := newHTTPClient(20 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(data))
	}
	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, err
	}
	var models []string
	for _, item := range parsed.Models {
		name := strings.TrimPrefix(strings.TrimSpace(item.Name), "models/")
		if name != "" {
			models = append(models, name)
		}
	}
	return models, nil
}

func firstKey(keys []string) string {
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key != "" {
			return key
		}
	}
	return ""
}

func setActiveProxyFromUI() {
	if proxyEdit != 0 {
		setActiveProxy(strings.TrimSpace(getWindowText(proxyEdit)))
		return
	}
	if cfg, err := loadAIConfig(rootDir); err == nil {
		setActiveProxy(cfg.ProxyURL)
	}
}

func setActiveProxy(proxy string) {
	proxyMu.Lock()
	activeProxyURL = strings.TrimSpace(proxy)
	proxyMu.Unlock()
}

func configuredProxyURL() string {
	proxyMu.RLock()
	defer proxyMu.RUnlock()
	return activeProxyURL
}

func newHTTPClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy := configuredProxyURL(); proxy != "" {
		if u, err := url.Parse(proxy); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}

func uniqueStrings(items []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}
func findProjectRoot() (string, error) {
	if wd, err := os.Getwd(); err == nil && exists(filepath.Join(wd, "knowledge_base")) {
		return wd, nil
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if exists(filepath.Join(dir, "knowledge_base")) {
			return dir, nil
		}
	}
	return "", errors.New("knowledge_base directory not found")
}
func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func ensureDefaultConfig(root string) error {
	path := filepath.Join(root, "knowledge_base", "update_sources.json")
	if exists(path) {
		return nil
	}
	cfg := sourceConfig{Topics: []topicSources{{Name: "Controlled Fusion", Output: "topics/controlled_fusion.md", Sources: []feedSource{{Name: "DOE Fusion Energy", URL: "https://www.energy.gov/fusion-energy", Type: "html"}, {Name: "NIF Annual Report FY2025", URL: "https://annual.llnl.gov/fy-2025/national-ignition-facility-2025", Type: "html"}, {Name: "ITER", URL: "https://www.iter.org/", Type: "html"}, {Name: "PPPL News", URL: "https://www.pppl.gov/news", Type: "html"}}}, {Name: "Biomedicine", Output: "topics/biomedicine.md", Sources: []feedSource{{Name: "FDA Novel Drug Approvals", URL: "https://www.fda.gov/drugs/novel-drug-approvals-fda/novel-drug-approvals-2026", Type: "html"}, {Name: "FDA Biological Approvals", URL: "https://www.fda.gov/vaccines-blood-biologics/development-approval-process-cber/2026-biological-approvals", Type: "html"}, {Name: "NIH News Releases", URL: "https://www.nih.gov/news-events/news-releases", Type: "html"}, {Name: "arXiv Quantitative Biology", URL: "https://rss.arxiv.org/rss/q-bio", Type: "rss"}}}, {Name: "Artificial Intelligence", Output: "topics/artificial_intelligence.md", Sources: []feedSource{{Name: "Stanford AI Index", URL: "https://hai.stanford.edu/ai-index/2026-ai-index-report", Type: "html"}, {Name: "NIST CAISI", URL: "https://www.nist.gov/caisi", Type: "html"}, {Name: "NIST GenAI", URL: "https://ai-challenges.nist.gov/genai", Type: "html"}, {Name: "arXiv Artificial Intelligence", URL: "https://rss.arxiv.org/rss/cs.AI", Type: "rss"}}}}}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func runUpdate(root string) (string, error) {
	cfgPath := filepath.Join(root, "knowledge_base", "update_sources.json")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return "", err
	}
	var cfg sourceConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return "", err
	}
	client := newHTTPClient(20 * time.Second)
	now := time.Now()
	var b strings.Builder
	b.WriteString("# Knowledge Base Update Candidates\n\n")
	b.WriteString("Generated: " + now.Format("2006-01-02 15:04:05") + "\n\n")
	b.WriteString("This file is generated automatically from public sources. Review original sources before merging.\n\n")
	b.WriteString("Each source now includes a detailed snapshot: source URL, detected title, extended page summary, visible headings, or recent feed item abstracts when available.\n\n")
	for _, topic := range cfg.Topics {
		b.WriteString("## " + topic.Name + "\n\n")
		for _, src := range topic.Sources {
			entry, err := fetchSource(client, src)
			if err != nil {
				b.WriteString(fmt.Sprintf("### %s\n\n- Type: `%s`\n- Source: %s\n- Status: fetch failed: %s\n\n", src.Name, sourceType(src), src.URL, err.Error()))
				continue
			}
			b.WriteString(entry)
		}
		b.WriteString("\n")
	}
	outDir := filepath.Join(root, "knowledge_base", "updates")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", err
	}
	out := filepath.Join(outDir, now.Format("2006-01-02_150405")+"_update_candidates.md")
	if err := os.WriteFile(out, []byte(b.String()), 0644); err != nil {
		return "", err
	}
	appendUpdateLog(root, now, out)
	return rel(root, out), nil
}
func fetchSource(client *http.Client, src feedSource) (string, error) {
	req, err := http.NewRequest(http.MethodGet, src.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "PerSearchKnowledgeBase/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2_000_000))
	if err != nil {
		return "", err
	}
	head := body[:min(len(body), 200)]
	if src.Type == "rss" || bytes.Contains(head, []byte("<rss")) || bytes.Contains(head, []byte("<feed")) {
		return parseRSS(src, body), nil
	}
	page := string(body)
	title := extractHTMLTitle(page)
	if title == "" {
		title = "page reachable"
	}
	description := extractHTMLDescription(page)
	headings := extractHTMLHeadings(page, 10)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("### %s\n\n", src.Name))
	b.WriteString(fmt.Sprintf("- Type: `%s`\n", sourceType(src)))
	b.WriteString(fmt.Sprintf("- Source: %s\n", src.URL))
	b.WriteString(fmt.Sprintf("- Title: %s\n", title))
	if description != "" {
		b.WriteString(fmt.Sprintf("- Summary: %s\n", trimForMarkdown(description, 1800)))
	}
	if len(headings) > 0 {
		b.WriteString("- Visible sections / update cues:\n")
		for _, heading := range headings {
			b.WriteString(fmt.Sprintf("  - %s\n", trimForMarkdown(heading, 240)))
		}
	}
	b.WriteString("\n")
	return b.String(), nil
}
func parseRSS(src feedSource, body []byte) string {
	var doc rssDoc
	if err := xml.Unmarshal(body, &doc); err != nil {
		return fmt.Sprintf("### %s\n\n- Type: `%s`\n- Source: %s\n- Status: RSS parse failed, page reachable\n\n", src.Name, sourceType(src), src.URL)
	}
	items := doc.Channel.Items
	if len(items) == 0 {
		items = doc.Entries
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("### %s\n\n", src.Name))
	b.WriteString(fmt.Sprintf("- Type: `%s`\n", sourceType(src)))
	b.WriteString(fmt.Sprintf("- Source: %s\n", src.URL))
	b.WriteString("- Latest public items:\n")
	for i := 0; i < min(len(items), 8); i++ {
		link := cleanText(items[i].Link)
		if link == "" {
			link = src.URL
		}
		title := cleanText(items[i].Title)
		date := firstNonEmpty(cleanText(items[i].Published), cleanText(items[i].Updated))
		summary := trimForMarkdown(firstNonEmpty(cleanText(items[i].Description), cleanText(items[i].Summary)), 1400)
		b.WriteString(fmt.Sprintf("  - **%s**\n", title))
		if date != "" {
			b.WriteString(fmt.Sprintf("    - Date: %s\n", date))
		}
		if summary != "" {
			b.WriteString(fmt.Sprintf("    - Summary: %s\n", summary))
		}
		b.WriteString(fmt.Sprintf("    - Link: %s\n", link))
	}
	if len(items) == 0 {
		b.WriteString("  - no items found: " + src.URL + "\n")
	}
	b.WriteString("\n")
	return b.String()
}
func extractHTMLTitle(s string) string {
	re := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return cleanText(m[1])
}
func extractHTMLDescription(s string) string {
	patterns := []string{
		`(?is)<meta[^>]+name=["']description["'][^>]+content=["']([^"']+)["'][^>]*>`,
		`(?is)<meta[^>]+content=["']([^"']+)["'][^>]+name=["']description["'][^>]*>`,
		`(?is)<meta[^>]+property=["']og:description["'][^>]+content=["']([^"']+)["'][^>]*>`,
		`(?is)<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:description["'][^>]*>`,
	}
	for _, pattern := range patterns {
		m := regexp.MustCompile(pattern).FindStringSubmatch(s)
		if len(m) >= 2 {
			return cleanText(m[1])
		}
	}
	return ""
}
func extractHTMLHeadings(s string, limit int) []string {
	re := regexp.MustCompile(`(?is)<h[12][^>]*>(.*?)</h[12]>`)
	matches := re.FindAllStringSubmatch(s, -1)
	var headings []string
	seen := map[string]bool{}
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		text := cleanText(m[1])
		if text == "" || seen[strings.ToLower(text)] {
			continue
		}
		seen[strings.ToLower(text)] = true
		headings = append(headings, text)
		if len(headings) >= limit {
			break
		}
	}
	return headings
}
func cleanText(s string) string {
	s = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}
func sourceType(src feedSource) string {
	if strings.TrimSpace(src.Type) == "" {
		return "html"
	}
	return strings.ToLower(strings.TrimSpace(src.Type))
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
func trimForMarkdown(s string, limit int) string {
	s = cleanText(s)
	if limit <= 0 || len([]rune(s)) <= limit {
		return s
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:limit])) + "..."
}
func appendUpdateLog(root string, now time.Time, out string) {
	path := filepath.Join(root, "knowledge_base", "update_log.md")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "\n## %s\n\n- Auto-generated update candidates: `%s`\n", now.Format("2006-01-02"), rel(root, out))
}

func runTranslate(root string) (string, error) {
	kb := filepath.Join(root, "knowledge_base")
	files, err := markdownFiles(filepath.Join(kb, "topics"))
	if err != nil {
		return "", err
	}
	files = append(files, filepath.Join(kb, "README.md"))
	sort.Strings(files)
	cfg, err := loadAIConfig(root)
	if err != nil {
		return "", err
	}
	outDir := filepath.Join(kb, "translations")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", err
	}
	for _, file := range files {
		t := autoTranslator{Config: cfg, Topic: topicForFile(file)}
		if _, err := translateMarkdown(root, file, outDir, t); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("generated %d files in %s", len(files), filepath.ToSlash(rel(root, outDir))), nil
}
func markdownFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".md") {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}
func topicForFile(path string) string {
	name := strings.ToLower(filepath.Base(path))
	switch {
	case strings.Contains(name, "fusion"):
		return "fusion"
	case strings.Contains(name, "biomed"):
		return "biomedicine"
	case strings.Contains(name, "artificial") || strings.Contains(name, "intelligence"):
		return "ai"
	default:
		return "general"
	}
}

type autoTranslator struct {
	Config aiConfig
	Topic  string
}

func (a autoTranslator) Name() string { return "auto AI route / " + a.Topic }
func (a autoTranslator) Translate(text, source, target string) (string, error) {
	var failures []string
	for _, providerID := range providerPriority(a.Topic) {
		p, ok := providerByID(providerID)
		if !ok {
			continue
		}
		pc, ok := a.Config.Providers[providerID]
		if !ok || len(pc.Keys) == 0 {
			continue
		}
		model := strings.TrimSpace(pc.Model)
		if model == "" {
			model = p.DefaultModel
		}
		for i, key := range pc.Keys {
			translated, err := translateWithProvider(p, key, model, text, source, target)
			if err == nil {
				return translated, nil
			}
			failures = append(failures, fmt.Sprintf("%s key#%d: %v", p.ID, i+1, err))
			if isQuotaLikeError(err) {
				continue
			}
		}
	}
	if len(failures) == 0 {
		return "", errors.New("no available AI key")
	}
	return "", errors.New(strings.Join(failures, "; "))
}
func providerPriority(topic string) []string {
	switch topic {
	case "biomedicine":
		return []string{"gemini", "dashscope", "zhipu", "openrouter"}
	case "fusion":
		return []string{"gemini", "dashscope", "openrouter", "zhipu"}
	case "ai":
		return []string{"dashscope", "gemini", "openrouter", "zhipu"}
	default:
		return []string{"dashscope", "gemini", "zhipu", "openrouter"}
	}
}
func translateWithProvider(p providerInfo, key, model, text, source, target string) (string, error) {
	if p.ID == "gemini" {
		return geminiTranslator{APIKey: key, Model: model}.Translate(text, source, target)
	}
	return chatTranslator{Provider: p.Label, URL: p.URL, APIKey: key, Model: model}.Translate(text, source, target)
}
func isQuotaLikeError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, token := range []string{"429", "402", "quota", "rate", "limit", "insufficient", "??", "??", "??", "??"} {
		if strings.Contains(s, token) {
			return true
		}
	}
	return false
}

type chatTranslator struct{ Provider, URL, APIKey, Model string }

func (c chatTranslator) Name() string { return c.Provider + " / " + c.Model }
func (c chatTranslator) Translate(text, source, target string) (string, error) {
	payload := map[string]any{"model": c.Model, "temperature": 0.2, "messages": []map[string]string{{"role": "system", "content": translationSystemPrompt()}, {"role": "user", "content": translationUserPrompt(text, source, target)}}}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PerSearchKnowledgeBase/1.0")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	if strings.Contains(c.URL, "openrouter.ai") {
		req.Header.Set("HTTP-Referer", "https://localhost/per-search")
		req.Header.Set("X-Title", "Per Search Knowledge Base")
	}
	resp, err := newHTTPClient(45 * time.Second).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1_000_000))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s HTTP %d: %s", c.Provider, resp.StatusCode, string(data))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", errors.New("AI returned no content")
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), nil
}

type geminiTranslator struct{ APIKey, Model string }

func (g geminiTranslator) Name() string { return "Gemini / " + g.Model }
func (g geminiTranslator) Translate(text, source, target string) (string, error) {
	payload := map[string]any{"contents": []map[string]any{{"role": "user", "parts": []map[string]string{{"text": translationSystemPrompt() + "\n\n" + translationUserPrompt(text, source, target)}}}}, "generationConfig": map[string]any{"temperature": 0.2}}
	body, _ := json.Marshal(payload)
	endpoint := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", g.Model, g.APIKey)
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PerSearchKnowledgeBase/1.0")
	resp, err := newHTTPClient(45 * time.Second).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1_000_000))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Gemini HTTP %d: %s", resp.StatusCode, string(data))
	}
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", errors.New("Gemini returned no content")
	}
	return strings.TrimSpace(parsed.Candidates[0].Content.Parts[0].Text), nil
}
func translationSystemPrompt() string {
	return "You are a careful technical translator. Translate accurately between Chinese and English. Preserve Markdown links, code spans, URLs, numbers, units, proper nouns, paper titles, model names, and institution names where appropriate. Return only the translated text, with no notes."
}
func translationUserPrompt(text, source, target string) string {
	names := map[string]string{"zh": "Chinese", "en": "English"}
	return fmt.Sprintf("Translate the following %s text into %s:\n\n%s", names[source], names[target], text)
}
func translateMarkdown(root, file, outDir string, t translator) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	blocks := splitMarkdownBlocks(string(data))
	var b strings.Builder
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	b.WriteString("# Bilingual Translation: " + filepath.ToSlash(rel(root, file)) + "\n\n")
	b.WriteString("Generated: " + time.Now().Format("2006-01-02 15:04:05") + "\n\n")
	b.WriteString("Translator: " + t.Name() + "\n\n")
	for _, block := range blocks {
		trimmed := strings.TrimSpace(block)
		if trimmed == "" {
			continue
		}
		if isMarkdownStructural(trimmed) {
			b.WriteString(trimmed + "\n\n")
			continue
		}
		source, target, srcLabel, tgtLabel := "zh", "en", "Chinese original", "English translation"
		if mostlyASCII(trimmed) {
			source, target, srcLabel, tgtLabel = "en", "zh", "English original", "Chinese translation"
		}
		translated, err := t.Translate(stripMarkdownPrefix(trimmed), source, target)
		if err != nil {
			return "", fmt.Errorf("%s: %w", filepath.Base(file), err)
		}
		b.WriteString("### Parallel Paragraph\n\n**" + srcLabel + "**\n\n" + trimmed + "\n\n**" + tgtLabel + "**\n\n" + translated + "\n\n")
	}
	out := filepath.Join(outDir, name+"_bilingual.md")
	return out, os.WriteFile(out, []byte(b.String()), 0644)
}
func splitMarkdownBlocks(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	parts := regexp.MustCompile(`\n{2,}`).Split(s, -1)
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}
func isMarkdownStructural(s string) bool {
	return strings.HasPrefix(s, "#") || strings.HasPrefix(s, "```")
}
func stripMarkdownPrefix(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "- "), "* "))
	}
	return strings.Join(lines, "\n")
}
func mostlyASCII(s string) bool {
	letters, ascii := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if r <= unicode.MaxASCII {
				ascii++
			}
		}
	}
	return letters > 0 && ascii*2 >= letters
}
func rel(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return r
}
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
