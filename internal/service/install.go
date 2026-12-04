//go:build windows

package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// Автозапуск піктограми для всіх користувачів.
const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	RunValueName = "PowerModeSwitch"
)

// ErrNeedAdmin — для встановлення або видалення служби потрібні права адміністратора.
var ErrNeedAdmin = errors.New("потрібні права адміністратора (запустіть від імені адміністратора або через SCCM)")

// ErrUnsafeLocation — службу можна встановити лише з захищеного каталогу.
var ErrUnsafeLocation = errors.New("службу можна встановити лише з каталогу Program Files: " +
	"файл у каталозі, доступному для запису користувачам, міг би бути підмінений і запущений від імені SYSTEM")

// State — стан служби для діагностики.
type State int

// Можливі стани служби.
const (
	StateNotInstalled State = iota
	StateStopped
	StateRunning
	StateOther
	StateUnknown
)

// UkName повертає опис стану українською.
func (s State) UkName() string {
	switch s {
	case StateNotInstalled:
		return "не встановлена"
	case StateStopped:
		return "встановлена, зупинена"
	case StateRunning:
		return "працює"
	case StateOther:
		return "запускається або зупиняється"
	}
	return "не вдалося визначити"
}

func errnoOf(err error) syscall.Errno {
	var e syscall.Errno
	if errors.As(err, &e) {
		return e
	}
	return 0
}

// isProtectedPath перевіряє, що файл розташовано в Program Files.
func isProtectedPath(exe string) bool {
	exe = strings.ToLower(filepath.Clean(exe))
	for _, env := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		dir := os.Getenv(env)
		if dir == "" {
			continue
		}
		prefix := strings.ToLower(filepath.Clean(dir)) + `\`
		if strings.HasPrefix(exe, prefix) {
			return true
		}
	}
	return false
}

// Install встановлює (або оновлює) службу та автозапуск піктограми для всіх користувачів.
func Install() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("не вдалося визначити шлях до програми: %w", err)
	}
	if !isProtectedPath(exe) {
		return ErrUnsafeLocation
	}
	binPath := `"` + exe + `" --service`

	scm, _, err := winapi.ProcOpenSCManagerW.Call(0, 0, winapi.SC_MANAGER_ALL_ACCESS)
	if scm == 0 {
		if errnoOf(err) == winapi.ERROR_ACCESS_DENIED {
			return ErrNeedAdmin
		}
		return fmt.Errorf("OpenSCManager: %w", err)
	}
	defer winapi.CloseServiceHandle(scm)

	svc, _, err := winapi.ProcCreateServiceW.Call(scm, uintptr(unsafe.Pointer(winapi.Str(Name))),
		uintptr(unsafe.Pointer(winapi.Str(DisplayName))), winapi.SERVICE_ALL_ACCESS,
		winapi.SERVICE_WIN32_OWN_PROCESS, winapi.SERVICE_AUTO_START, winapi.SERVICE_ERROR_NORMAL,
		uintptr(unsafe.Pointer(winapi.Str(binPath))), 0, 0, 0, 0, 0)
	if svc == 0 {
		if errnoOf(err) != winapi.ERROR_SERVICE_EXISTS {
			return fmt.Errorf("CreateService: %w", err)
		}
		// Оновлення: служба вже існує — оновлюємо шлях і тип запуску.
		svc, _, err = winapi.ProcOpenServiceW.Call(scm, uintptr(unsafe.Pointer(winapi.Str(Name))), winapi.SERVICE_ALL_ACCESS)
		if svc == 0 {
			return fmt.Errorf("OpenService: %w", err)
		}
		r, _, err := winapi.ProcChangeServiceConfigW.Call(svc, winapi.SERVICE_WIN32_OWN_PROCESS,
			winapi.SERVICE_AUTO_START, winapi.SERVICE_ERROR_NORMAL, uintptr(unsafe.Pointer(winapi.Str(binPath))),
			0, 0, 0, 0, 0, uintptr(unsafe.Pointer(winapi.Str(DisplayName))))
		if r == 0 {
			winapi.CloseServiceHandle(svc)
			return fmt.Errorf("ChangeServiceConfig: %w", err)
		}
	}
	defer winapi.CloseServiceHandle(svc)

	desc := winapi.ServiceDescription{Description: winapi.Str(Description)}
	winapi.ProcChangeServiceConfig2W.Call(svc, winapi.SERVICE_CONFIG_DESCRIPTION, uintptr(unsafe.Pointer(&desc)))

	// Автоматичний перезапуск служби у разі збою: через 5 с, 10 с і 30 с.
	actions := []winapi.SCAction{
		{Type: winapi.SC_ACTION_RESTART, Delay: 5000},
		{Type: winapi.SC_ACTION_RESTART, Delay: 10000},
		{Type: winapi.SC_ACTION_RESTART, Delay: 30000},
	}
	fa := winapi.ServiceFailureActions{ResetPeriod: 86400, ActionsCount: uint32(len(actions)), Actions: &actions[0]}
	winapi.ProcChangeServiceConfig2W.Call(svc, winapi.SERVICE_CONFIG_FAILURE_ACTIONS, uintptr(unsafe.Pointer(&fa)))

	if r, _, err := winapi.ProcStartServiceW.Call(svc, 0, 0); r == 0 && errnoOf(err) != winapi.ERROR_SERVICE_ALREADY_RUNNING {
		return fmt.Errorf("службу встановлено, але не запущено: %w", err)
	}

	// Автозапуск піктограми для кожного користувача після входу (HKLM\...\Run).
	k, code := winapi.RegCreate(winapi.HKEY_LOCAL_MACHINE, runKeyPath)
	if code != 0 {
		return fmt.Errorf("службу встановлено, але не вдалося налаштувати автозапуск (код %d)", code)
	}
	defer k.Close()
	if c := k.WriteString(RunValueName, `"`+exe+`"`); c != 0 {
		return fmt.Errorf("службу встановлено, але не вдалося налаштувати автозапуск (код %d)", c)
	}
	return nil
}

// Uninstall зупиняє та видаляє службу, прибирає автозапуск піктограми.
func Uninstall() error {
	scm, _, err := winapi.ProcOpenSCManagerW.Call(0, 0, winapi.SC_MANAGER_ALL_ACCESS)
	if scm == 0 {
		if errnoOf(err) == winapi.ERROR_ACCESS_DENIED {
			return ErrNeedAdmin
		}
		return fmt.Errorf("OpenSCManager: %w", err)
	}
	defer winapi.CloseServiceHandle(scm)

	svc, _, err := winapi.ProcOpenServiceW.Call(scm, uintptr(unsafe.Pointer(winapi.Str(Name))),
		winapi.SERVICE_STOP|winapi.SERVICE_QUERY_STATUS|winapi.DELETE)
	if svc != 0 {
		var st winapi.ServiceStatus
		winapi.ProcControlService.Call(svc, winapi.SERVICE_CONTROL_STOP, uintptr(unsafe.Pointer(&st)))
		for i := 0; i < 50; i++ {
			r, _, _ := winapi.ProcQueryServiceStatus.Call(svc, uintptr(unsafe.Pointer(&st)))
			if r == 0 || st.CurrentState == winapi.SERVICE_STOPPED {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		r, _, derr := winapi.ProcDeleteService.Call(svc)
		winapi.CloseServiceHandle(svc)
		if r == 0 {
			return fmt.Errorf("DeleteService: %w", derr)
		}
	} else if errnoOf(err) != winapi.ERROR_SERVICE_DOES_NOT_EXIST {
		return fmt.Errorf("OpenService: %w", err)
	}

	// Автозапуск для всіх користувачів і для поточного користувача.
	for _, root := range []uintptr{winapi.HKEY_LOCAL_MACHINE, winapi.HKEY_CURRENT_USER} {
		if k, code := winapi.RegOpen(root, runKeyPath, winapi.KEY_SET_VALUE); code == 0 {
			k.DeleteValue(RunValueName)
			k.Close()
		}
	}
	return nil
}

// QueryState повертає стан служби. Не потребує прав адміністратора.
func QueryState() State {
	scm, _, _ := winapi.ProcOpenSCManagerW.Call(0, 0, winapi.SC_MANAGER_CONNECT)
	if scm == 0 {
		return StateUnknown
	}
	defer winapi.CloseServiceHandle(scm)
	svc, _, err := winapi.ProcOpenServiceW.Call(scm, uintptr(unsafe.Pointer(winapi.Str(Name))), winapi.SERVICE_QUERY_STATUS)
	if svc == 0 {
		if errnoOf(err) == winapi.ERROR_SERVICE_DOES_NOT_EXIST {
			return StateNotInstalled
		}
		return StateUnknown
	}
	defer winapi.CloseServiceHandle(svc)
	var st winapi.ServiceStatus
	if r, _, _ := winapi.ProcQueryServiceStatus.Call(svc, uintptr(unsafe.Pointer(&st))); r == 0 {
		return StateUnknown
	}
	switch st.CurrentState {
	case winapi.SERVICE_RUNNING:
		return StateRunning
	case winapi.SERVICE_STOPPED:
		return StateStopped
	}
	return StateOther
}
