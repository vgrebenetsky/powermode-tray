//go:build windows

// Пакет winapi містить мінімальний набір викликів Win32 API, потрібних застосунку.
// Використовується лише стандартна бібліотека Go (пакет syscall), щоб не додавати
// сторонніх залежностей, які потребували б окремої перевірки ліцензій та ІБ.
package winapi

import (
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Бібліотеки Windows, з яких завантажуються функції.
var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	powrprof = syscall.NewLazyDLL("powrprof.dll")
)

// Функції user32.dll.
var (
	ProcRegisterClassExW              = user32.NewProc("RegisterClassExW")
	ProcCreateWindowExW               = user32.NewProc("CreateWindowExW")
	ProcDefWindowProcW                = user32.NewProc("DefWindowProcW")
	ProcDestroyWindow                 = user32.NewProc("DestroyWindow")
	ProcGetMessageW                   = user32.NewProc("GetMessageW")
	ProcTranslateMessage              = user32.NewProc("TranslateMessage")
	ProcDispatchMessageW              = user32.NewProc("DispatchMessageW")
	ProcPostQuitMessage               = user32.NewProc("PostQuitMessage")
	ProcPostMessageW                  = user32.NewProc("PostMessageW")
	ProcCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	ProcAppendMenuW                   = user32.NewProc("AppendMenuW")
	ProcCheckMenuRadioItem            = user32.NewProc("CheckMenuRadioItem")
	ProcSetMenuDefaultItem            = user32.NewProc("SetMenuDefaultItem")
	ProcTrackPopupMenu                = user32.NewProc("TrackPopupMenu")
	ProcDestroyMenu                   = user32.NewProc("DestroyMenu")
	ProcSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	ProcGetCursorPos                  = user32.NewProc("GetCursorPos")
	ProcMessageBoxW                   = user32.NewProc("MessageBoxW")
	ProcRegisterWindowMessageW        = user32.NewProc("RegisterWindowMessageW")
	ProcCreateIconIndirect            = user32.NewProc("CreateIconIndirect")
	ProcDestroyIcon                   = user32.NewProc("DestroyIcon")
	ProcLoadCursorW                   = user32.NewProc("LoadCursorW")
	ProcSetCursor                     = user32.NewProc("SetCursor")
	ProcSetTimer                      = user32.NewProc("SetTimer")
	ProcKillTimer                     = user32.NewProc("KillTimer")
	ProcGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	ProcSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
)

// Функції shell32.dll.
var (
	ProcShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	ProcShellExecuteW    = shell32.NewProc("ShellExecuteW")
)

// Функції kernel32.dll.
var (
	ProcGetModuleHandleW          = kernel32.NewProc("GetModuleHandleW")
	ProcCreateMutexW              = kernel32.NewProc("CreateMutexW")
	ProcGetSystemPowerStatus      = kernel32.NewProc("GetSystemPowerStatus")
	ProcGetUserDefaultUILanguage  = kernel32.NewProc("GetUserDefaultUILanguage")
	ProcAttachConsole             = kernel32.NewProc("AttachConsole")
	ProcSetConsoleOutputCP        = kernel32.NewProc("SetConsoleOutputCP")
	ProcLocalFree                 = kernel32.NewProc("LocalFree")
)

// Функції gdi32.dll.
var (
	ProcCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	ProcCreateBitmap     = gdi32.NewProc("CreateBitmap")
	ProcDeleteObject     = gdi32.NewProc("DeleteObject")
)

// Функції advapi32.dll (реєстр).
var (
	ProcRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	ProcRegCreateKeyExW  = advapi32.NewProc("RegCreateKeyExW")
	ProcRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	ProcRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	ProcRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	ProcRegCloseKey      = advapi32.NewProc("RegCloseKey")
)

// Функції powrprof.dll (керування живленням).
var (
	ProcPowerGetEffectiveOverlayScheme = powrprof.NewProc("PowerGetEffectiveOverlayScheme")
	ProcPowerGetActualOverlayScheme    = powrprof.NewProc("PowerGetActualOverlayScheme")
	ProcPowerSetActiveOverlayScheme    = powrprof.NewProc("PowerSetActiveOverlayScheme")
	ProcPowerGetActiveScheme           = powrprof.NewProc("PowerGetActiveScheme")
	ProcPowerReadFriendlyName          = powrprof.NewProc("PowerReadFriendlyName")
)

// Константи повідомлень вікон.
const (
	WM_NULL            = 0x0000
	WM_DESTROY         = 0x0002
	WM_CLOSE           = 0x0010
	WM_QUERYENDSESSION = 0x0011
	WM_ENDSESSION      = 0x0016
	WM_CONTEXTMENU     = 0x007B
	WM_TIMER           = 0x0113
	WM_POWERBROADCAST  = 0x0218
	WM_USER            = 0x0400
	WM_APP             = 0x8000
)

// Події WM_POWERBROADCAST.
const (
	PBT_APMSUSPEND          = 0x0004
	PBT_APMRESUMESUSPEND    = 0x0007
	PBT_APMPOWERSTATUSCHANGE = 0x000A
	PBT_APMRESUMEAUTOMATIC  = 0x0012
)

// Константи піктограми в системній області (Shell_NotifyIcon).
const (
	NIM_ADD        = 0x0
	NIM_MODIFY     = 0x1
	NIM_DELETE     = 0x2
	NIM_SETVERSION = 0x4

	NIF_MESSAGE  = 0x01
	NIF_ICON     = 0x02
	NIF_TIP      = 0x04
	NIF_INFO     = 0x10
	NIF_SHOWTIP  = 0x80

	NIIF_INFO    = 0x1
	NIIF_WARNING = 0x2
	NIIF_NOSOUND = 0x10

	NOTIFYICON_VERSION_4 = 4

	NIN_SELECT    = WM_USER + 0
	NIN_KEYSELECT = WM_USER + 1
)

// Константи меню.
const (
	MF_STRING    = 0x0000
	MF_GRAYED    = 0x0001
	MF_CHECKED   = 0x0008
	MF_POPUP     = 0x0010
	MF_SEPARATOR = 0x0800
	MF_BYCOMMAND = 0x0000

	TPM_RIGHTBUTTON = 0x0002
	TPM_RIGHTALIGN  = 0x0008
	TPM_BOTTOMALIGN = 0x0020
	TPM_NONOTIFY    = 0x0080
	TPM_RETURNCMD   = 0x0100
	TPM_WORKAREA    = 0x10000
)

// Константи MessageBox.
const (
	MB_OK              = 0x00000000
	MB_RETRYCANCEL     = 0x00000005
	MB_ICONERROR       = 0x00000010
	MB_ICONWARNING     = 0x00000030
	MB_ICONINFORMATION = 0x00000040
	MB_SETFOREGROUND   = 0x00010000
	MB_TOPMOST         = 0x00040000

	IDRETRY = 4
)

// Інші константи.
const (
	SW_SHOWNORMAL          = 1
	IDC_ARROW              = 32512
	IDC_WAIT               = 32514
	SM_CXSMICON            = 49
	ERROR_ALREADY_EXISTS   = 183
	ATTACH_PARENT_PROCESS  = ^uint32(0)
	CP_UTF8                = 65001
	DIB_RGB_COLORS         = 0
	BI_RGB                 = 0
)

// Константи реєстру.
const (
	HKEY_CURRENT_USER  = 0x80000001
	HKEY_LOCAL_MACHINE = 0x80000002

	KEY_QUERY_VALUE = 0x0001
	KEY_SET_VALUE   = 0x0002
	KEY_READ        = 0x20019
	KEY_WRITE       = 0x20006

	REG_SZ        = 1
	REG_EXPAND_SZ = 2
	REG_DWORD     = 4

	ERROR_SUCCESS        = 0
	ERROR_FILE_NOT_FOUND = 2
)

// Point відповідає структурі POINT.
type Point struct {
	X, Y int32
}

// Msg відповідає структурі MSG.
type Msg struct {
	Hwnd     syscall.Handle
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       Point
	LPrivate uint32
}

// WndClassEx відповідає структурі WNDCLASSEXW.
type WndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     syscall.Handle
	HIcon         syscall.Handle
	HCursor       syscall.Handle
	HbrBackground syscall.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       syscall.Handle
}

// NotifyIconData відповідає структурі NOTIFYICONDATAW (повна версія для Windows Vista+).
type NotifyIconData struct {
	CbSize           uint32
	HWnd             syscall.Handle
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            syscall.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32 // об'єднання з uTimeout
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         syscall.GUID
	HBalloonIcon     syscall.Handle
}

// SystemPowerStatus відповідає структурі SYSTEM_POWER_STATUS.
type SystemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

// IconInfo відповідає структурі ICONINFO.
type IconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  syscall.Handle
	HbmColor syscall.Handle
}

// BitmapInfoHeader відповідає структурі BITMAPINFOHEADER.
type BitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// BitmapInfo відповідає структурі BITMAPINFO.
type BitmapInfo struct {
	Header BitmapInfoHeader
	Colors [1]uint32
}

// Str перетворює рядок Go на вказівник UTF-16 із завершальним нулем.
// Символи NUL усередині рядка відкидаються, щоб виклик ніколи не панікував.
func Str(s string) *uint16 {
	clean := make([]rune, 0, len(s))
	for _, r := range s {
		if r != 0 {
			clean = append(clean, r)
		}
	}
	buf := utf16.Encode(clean)
	buf = append(buf, 0)
	return &buf[0]
}

// CopyToUTF16 копіює рядок у фіксований буфер UTF-16 з обрізанням і завершальним нулем.
func CopyToUTF16(dst []uint16, s string) {
	src := utf16.Encode([]rune(s))
	n := len(src)
	if n > len(dst)-1 {
		n = len(dst) - 1
	}
	copy(dst, src[:n])
	dst[n] = 0
}

// LoWord повертає молодше слово значення.
func LoWord(v uintptr) uint16 { return uint16(v & 0xFFFF) }

// HiWord повертає старше слово значення.
func HiWord(v uintptr) uint16 { return uint16((v >> 16) & 0xFFFF) }

// GetXParam повертає знакову координату X із параметра повідомлення.
func GetXParam(v uintptr) int32 { return int32(int16(LoWord(v))) }

// GetYParam повертає знакову координату Y із параметра повідомлення.
func GetYParam(v uintptr) int32 { return int32(int16(HiWord(v))) }

// MessageBox показує стандартне діалогове вікно та повертає код натиснутої кнопки.
func MessageBox(hwnd syscall.Handle, text, caption string, flags uint32) int {
	r, _, _ := ProcMessageBoxW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(Str(text))),
		uintptr(unsafe.Pointer(Str(caption))), uintptr(flags))
	return int(r)
}

// ShellOpen відкриває URI або шлях через оболонку Windows. Повертає true у разі успіху.
func ShellOpen(target string) bool {
	r, _, _ := ProcShellExecuteW.Call(0, uintptr(unsafe.Pointer(Str("open"))),
		uintptr(unsafe.Pointer(Str(target))), 0, 0, SW_SHOWNORMAL)
	// Згідно з документацією значення понад 32 означає успіх.
	return r > 32
}

// GetPowerStatus читає стан живлення системи.
func GetPowerStatus() (SystemPowerStatus, error) {
	var s SystemPowerStatus
	r, _, err := ProcGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s)))
	if r == 0 {
		return s, err
	}
	return s, nil
}

// UserUILanguage повертає ідентифікатор мови інтерфейсу користувача (LANGID).
func UserUILanguage() uint16 {
	r, _, _ := ProcGetUserDefaultUILanguage.Call()
	return uint16(r)
}

// SetCursorWait перемикає курсор на «очікування» або повертає звичайний.
func SetCursorWait(wait bool) {
	id := uintptr(IDC_ARROW)
	if wait {
		id = IDC_WAIT
	}
	c, _, _ := ProcLoadCursorW.Call(0, id)
	if c != 0 {
		ProcSetCursor.Call(c)
	}
}
