//go:build windows

package winapi

import (
	"syscall"
	"unsafe"
)

// Функції керування службами Windows (advapi32.dll).
var (
	ProcOpenSCManagerW                 = advapi32.NewProc("OpenSCManagerW")
	ProcCreateServiceW                 = advapi32.NewProc("CreateServiceW")
	ProcOpenServiceW                   = advapi32.NewProc("OpenServiceW")
	ProcChangeServiceConfigW           = advapi32.NewProc("ChangeServiceConfigW")
	ProcChangeServiceConfig2W          = advapi32.NewProc("ChangeServiceConfig2W")
	ProcStartServiceW                  = advapi32.NewProc("StartServiceW")
	ProcControlService                 = advapi32.NewProc("ControlService")
	ProcQueryServiceStatus             = advapi32.NewProc("QueryServiceStatus")
	ProcDeleteService                  = advapi32.NewProc("DeleteService")
	ProcCloseServiceHandle             = advapi32.NewProc("CloseServiceHandle")
	ProcStartServiceCtrlDispatcherW    = advapi32.NewProc("StartServiceCtrlDispatcherW")
	ProcRegisterServiceCtrlHandlerExW  = advapi32.NewProc("RegisterServiceCtrlHandlerExW")
	ProcSetServiceStatus               = advapi32.NewProc("SetServiceStatus")
	ProcConvertStringSDToSDW           = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
)

// Функції іменованих каналів і консолі (kernel32.dll), а також ShowWindow (user32.dll).
var (
	ProcCreateNamedPipeW               = kernel32.NewProc("CreateNamedPipeW")
	ProcConnectNamedPipe               = kernel32.NewProc("ConnectNamedPipe")
	ProcDisconnectNamedPipe            = kernel32.NewProc("DisconnectNamedPipe")
	ProcFlushFileBuffers               = kernel32.NewProc("FlushFileBuffers")
	ProcGetNamedPipeClientProcessId    = kernel32.NewProc("GetNamedPipeClientProcessId")
	ProcGetConsoleWindow               = kernel32.NewProc("GetConsoleWindow")
	ProcGetConsoleProcessList          = kernel32.NewProc("GetConsoleProcessList")
	ProcFreeConsole                    = kernel32.NewProc("FreeConsole")
	ProcShowWindow                     = user32.NewProc("ShowWindow")
)

// Константи служб.
const (
	SC_MANAGER_CONNECT       = 0x0001
	SC_MANAGER_CREATE_SERVICE = 0x0002
	SC_MANAGER_ALL_ACCESS    = 0xF003F

	SERVICE_QUERY_STATUS = 0x0004
	SERVICE_START        = 0x0010
	SERVICE_STOP         = 0x0020
	SERVICE_ALL_ACCESS   = 0xF01FF
	DELETE               = 0x10000

	SERVICE_WIN32_OWN_PROCESS = 0x10
	SERVICE_AUTO_START        = 2
	SERVICE_ERROR_NORMAL      = 1
	SERVICE_NO_CHANGE         = 0xFFFFFFFF

	SERVICE_CONFIG_DESCRIPTION     = 1
	SERVICE_CONFIG_FAILURE_ACTIONS = 2
	SC_ACTION_RESTART              = 1

	SERVICE_CONTROL_STOP        = 1
	SERVICE_CONTROL_INTERROGATE = 4
	SERVICE_CONTROL_SHUTDOWN    = 5
	SERVICE_ACCEPT_STOP         = 1
	SERVICE_ACCEPT_SHUTDOWN     = 4

	SERVICE_STOPPED       = 1
	SERVICE_START_PENDING = 2
	SERVICE_STOP_PENDING  = 3
	SERVICE_RUNNING       = 4

	ERROR_ACCESS_DENIED                     = 5
	ERROR_CALL_NOT_IMPLEMENTED              = 120
	ERROR_SERVICE_ALREADY_RUNNING           = 1056
	ERROR_SERVICE_DOES_NOT_EXIST            = 1060
	ERROR_SERVICE_NOT_ACTIVE                = 1062
	ERROR_FAILED_SERVICE_CONTROLLER_CONNECT = 1063
	ERROR_SERVICE_EXISTS                    = 1073
	ERROR_PIPE_CONNECTED                    = 535
)

// Константи іменованих каналів.
const (
	PIPE_ACCESS_DUPLEX            = 0x3
	FILE_FLAG_FIRST_PIPE_INSTANCE = 0x00080000
	PIPE_TYPE_BYTE                = 0x0
	PIPE_READMODE_BYTE            = 0x0
	PIPE_WAIT                     = 0x0
	PIPE_REJECT_REMOTE_CLIENTS    = 0x8
	PIPE_UNLIMITED_INSTANCES      = 255
	SDDL_REVISION_1               = 1
	SW_HIDE                       = 0
)

// ServiceStatus відповідає структурі SERVICE_STATUS.
type ServiceStatus struct {
	ServiceType             uint32
	CurrentState            uint32
	ControlsAccepted        uint32
	Win32ExitCode           uint32
	ServiceSpecificExitCode uint32
	CheckPoint              uint32
	WaitHint                uint32
}

// ServiceTableEntry відповідає структурі SERVICE_TABLE_ENTRYW.
type ServiceTableEntry struct {
	ServiceName *uint16
	ServiceProc uintptr
}

// ServiceDescription відповідає структурі SERVICE_DESCRIPTIONW.
type ServiceDescription struct {
	Description *uint16
}

// SCAction відповідає структурі SC_ACTION.
type SCAction struct {
	Type  uint32
	Delay uint32
}

// ServiceFailureActions відповідає структурі SERVICE_FAILURE_ACTIONSW.
type ServiceFailureActions struct {
	ResetPeriod  uint32
	RebootMsg    *uint16
	Command      *uint16
	ActionsCount uint32
	Actions      *SCAction
}

// CloseServiceHandle закриває дескриптор диспетчера служб або служби.
func CloseServiceHandle(h uintptr) {
	if h != 0 {
		ProcCloseServiceHandle.Call(h)
	}
}

// SecurityAttributesFromSDDL створює атрибути безпеки з рядка SDDL.
// Пам'ять дескриптора навмисно не звільняється: він використовується весь час роботи служби.
func SecurityAttributesFromSDDL(sddl string) (*syscall.SecurityAttributes, error) {
	var sd uintptr
	r, _, err := ProcConvertStringSDToSDW.Call(uintptr(unsafe.Pointer(Str(sddl))), SDDL_REVISION_1,
		uintptr(unsafe.Pointer(&sd)), 0)
	if r == 0 {
		return nil, err
	}
	sa := &syscall.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return sa, nil
}

// HideOwnConsole ховає консольне вікно, якщо його створено саме для цього процесу
// (наприклад, програму зібрано без -H windowsgui і запущено подвійним клацанням),
// та від'єднується від консолі. Консоль батьківського процесу (cmd, PowerShell) не закривається.
func HideOwnConsole() {
	hwnd, _, _ := ProcGetConsoleWindow.Call()
	if hwnd == 0 {
		return
	}
	var pids [2]uint32
	n, _, _ := ProcGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), 2)
	if n == 1 {
		// Консоль належить лише нам — ховаємо вікно.
		ProcShowWindow.Call(hwnd, SW_HIDE)
	}
	ProcFreeConsole.Call()
}
