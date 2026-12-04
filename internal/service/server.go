//go:build windows

package service

import (
	"errors"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/vgrebenetsky/powermode-tray/internal/config"
	"github.com/vgrebenetsky/powermode-tray/internal/logging"
	"github.com/vgrebenetsky/powermode-tray/internal/power"
	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// Права доступу до каналу: SYSTEM і адміністратори — повний доступ,
// інтерактивні користувачі — лише читання та запис даних (0x12018B = FILE_GENERIC_READ |
// FILE_WRITE_DATA | FILE_WRITE_ATTRIBUTES) без права FILE_CREATE_PIPE_INSTANCE,
// тобто користувач не може створити власний екземпляр каналу й підмінити службу.
const pipeSDDL = "D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x12018b;;;IU)"

const (
	maxClients    = 4               // одночасних запитів
	clientTimeout = 5 * time.Second // примусове від'єднання клієнта, що «завис»
)

// ErrNotService — програму запущено з параметром --service не диспетчером служб.
var ErrNotService = errors.New("параметр --service використовується лише диспетчером служб Windows")

// Стан запущеної служби (функції зворотного виклику Windows не мають контексту).
var (
	svcLog     *logging.Logger
	svcConfirm time.Duration
	svcStatusH uintptr
	svcStop    = make(chan struct{})
	stopOnce   sync.Once
	setModeMu  sync.Mutex
)

// RunService передає керування диспетчеру служб Windows. Повертає керування після зупинки служби.
func RunService(log *logging.Logger, confirmTimeout time.Duration) error {
	svcLog = log
	svcConfirm = confirmTimeout
	table := []winapi.ServiceTableEntry{
		{ServiceName: winapi.Str(Name), ServiceProc: syscall.NewCallback(serviceMain)},
		{},
	}
	r, _, err := winapi.ProcStartServiceCtrlDispatcherW.Call(uintptr(unsafe.Pointer(&table[0])))
	if r == 0 {
		if errno, ok := err.(syscall.Errno); ok && errno == winapi.ERROR_FAILED_SERVICE_CONTROLLER_CONNECT {
			return ErrNotService
		}
		return err
	}
	return nil
}

func setStatus(state, exitCode, waitHint uint32) {
	st := winapi.ServiceStatus{
		ServiceType:   winapi.SERVICE_WIN32_OWN_PROCESS,
		CurrentState:  state,
		Win32ExitCode: exitCode,
		WaitHint:      waitHint,
	}
	if state == winapi.SERVICE_RUNNING {
		st.ControlsAccepted = winapi.SERVICE_ACCEPT_STOP | winapi.SERVICE_ACCEPT_SHUTDOWN
	}
	winapi.ProcSetServiceStatus.Call(svcStatusH, uintptr(unsafe.Pointer(&st)))
}

// serviceMain — точка входу служби, яку викликає диспетчер служб.
func serviceMain(argc, argv uintptr) uintptr {
	h, _, err := winapi.ProcRegisterServiceCtrlHandlerExW.Call(uintptr(unsafe.Pointer(winapi.Str(Name))),
		syscall.NewCallback(controlHandler), 0)
	if h == 0 {
		svcLog.Error("Служба: не вдалося зареєструвати обробник керування: %v", err)
		return 0
	}
	svcStatusH = h
	setStatus(winapi.SERVICE_START_PENDING, 0, 3000)

	srv, err := newPipeServer()
	if err != nil {
		svcLog.Error("Служба: не вдалося створити канал зв'язку: %v", err)
		setStatus(winapi.SERVICE_STOPPED, 1, 0)
		return 0
	}
	go srv.serve()
	svcLog.Info("Служба запущена, канал %s", PipeName)
	setStatus(winapi.SERVICE_RUNNING, 0, 0)

	<-svcStop
	setStatus(winapi.SERVICE_STOP_PENDING, 0, 3000)
	srv.stop()
	svcLog.Info("Служба зупинена")
	setStatus(winapi.SERVICE_STOPPED, 0, 0)
	return 0
}

// controlHandler обробляє команди диспетчера служб.
func controlHandler(control, eventType, eventData, context uintptr) uintptr {
	switch uint32(control) {
	case winapi.SERVICE_CONTROL_STOP, winapi.SERVICE_CONTROL_SHUTDOWN:
		stopOnce.Do(func() { close(svcStop) })
		return 0
	case winapi.SERVICE_CONTROL_INTERROGATE:
		return 0
	}
	return winapi.ERROR_CALL_NOT_IMPLEMENTED
}

// pipeServer приймає запити від піктограм у сеансах користувачів.
type pipeServer struct {
	sa       *syscall.SecurityAttributes
	sem      chan struct{}
	mu       sync.Mutex
	stopping bool
}

func newPipeServer() (*pipeServer, error) {
	sa, err := winapi.SecurityAttributesFromSDDL(pipeSDDL)
	if err != nil {
		return nil, err
	}
	return &pipeServer{sa: sa, sem: make(chan struct{}, maxClients)}, nil
}

func (s *pipeServer) isStopping() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopping
}

func (s *pipeServer) createInstance(first bool) (syscall.Handle, error) {
	mode := uint32(winapi.PIPE_ACCESS_DUPLEX)
	if first {
		// Захист від підміни: якщо канал з такою назвою вже створив хтось інший, служба не стартує.
		mode |= winapi.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	h, _, err := winapi.ProcCreateNamedPipeW.Call(uintptr(unsafe.Pointer(winapi.Str(PipeName))), uintptr(mode),
		winapi.PIPE_TYPE_BYTE|winapi.PIPE_READMODE_BYTE|winapi.PIPE_WAIT|winapi.PIPE_REJECT_REMOTE_CLIENTS,
		winapi.PIPE_UNLIMITED_INSTANCES, 512, 512, 0, uintptr(unsafe.Pointer(s.sa)))
	if syscall.Handle(h) == syscall.InvalidHandle {
		return 0, err
	}
	return syscall.Handle(h), nil
}

func (s *pipeServer) serve() {
	first := true
	for !s.isStopping() {
		h, err := s.createInstance(first)
		if err != nil {
			svcLog.Error("Служба: CreateNamedPipe: %v", err)
			if first {
				stopOnce.Do(func() { close(svcStop) })
				return
			}
			time.Sleep(time.Second)
			continue
		}
		first = false
		r, _, err := winapi.ProcConnectNamedPipe.Call(uintptr(h), 0)
		if r == 0 {
			if errno, ok := err.(syscall.Errno); !ok || errno != winapi.ERROR_PIPE_CONNECTED {
				syscall.CloseHandle(h)
				continue
			}
		}
		if s.isStopping() {
			syscall.CloseHandle(h)
			return
		}
		select {
		case s.sem <- struct{}{}:
			go func() {
				defer func() { <-s.sem }()
				s.handle(h)
			}()
		default:
			svcLog.Warning("Служба: забагато одночасних запитів, з'єднання відхилено")
			winapi.ProcDisconnectNamedPipe.Call(uintptr(h))
			syscall.CloseHandle(h)
		}
	}
}

// stop зупиняє цикл прийому: підключаємося до власного каналу, щоб розблокувати очікування.
func (s *pipeServer) stop() {
	s.mu.Lock()
	s.stopping = true
	s.mu.Unlock()
	if f, err := os.OpenFile(PipeName, os.O_RDWR, 0); err == nil {
		f.Close()
	}
}

// handle обробляє одне з'єднання.
func (s *pipeServer) handle(h syscall.Handle) {
	var mu sync.Mutex
	closed := false
	disconnect := func() {
		mu.Lock()
		defer mu.Unlock()
		if !closed {
			closed = true
			winapi.ProcFlushFileBuffers.Call(uintptr(h))
			winapi.ProcDisconnectNamedPipe.Call(uintptr(h))
			syscall.CloseHandle(h)
		}
	}
	// Клієнт, який не надіслав запит вчасно, примусово від'єднується.
	timer := time.AfterFunc(clientTimeout, func() {
		svcLog.Warning("Служба: клієнт не надіслав запит вчасно, з'єднання розірвано")
		disconnect()
	})
	defer func() {
		timer.Stop()
		disconnect()
	}()

	var pid uint32
	winapi.ProcGetNamedPipeClientProcessId.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))

	line, ok := readLine(h, 128)
	if !ok {
		return
	}
	resp := s.process(line, pid)
	mu.Lock()
	if !closed {
		out := []byte(resp + "\n")
		_, _ = syscall.Write(h, out)
	}
	mu.Unlock()
}

// readLine читає з каналу один рядок довжиною не більше limit байтів.
// Дескриптор читається напряму (без os.File), щоб уникнути повторного закриття.
func readLine(h syscall.Handle, limit int) (string, bool) {
	buf := make([]byte, 0, limit)
	one := make([]byte, limit)
	for len(buf) < limit {
		n, err := syscall.Read(h, one[:limit-len(buf)])
		if n > 0 {
			buf = append(buf, one[:n]...)
			if i := strings.IndexByte(string(buf), '\n'); i >= 0 {
				return strings.TrimSpace(string(buf[:i])), true
			}
		}
		if err != nil || n == 0 {
			break
		}
	}
	return "", false
}

// process виконує запит і повертає рядок відповіді.
func (s *pipeServer) process(req string, pid uint32) string {
	f := strings.Fields(req)
	if len(f) != 2 || f[0] != "SET" {
		svcLog.Warning("Служба: некоректний запит від процесу %d", pid)
		return "ERR bad 0"
	}
	m, ok := power.ParseMode(f[1])
	if !ok || m.Key() != f[1] {
		svcLog.Warning("Служба: невідомий режим у запиті від процесу %d", pid)
		return "ERR bad 0"
	}

	// Політики перевіряє сама служба, щоб їх не можна було обійти прямим запитом.
	cfg := config.Load()
	st, _ := power.ReadStatus()
	ac := st.EffectiveSource() == power.SourceAC
	allowed := cfg.AllowUserChangeOnBattery
	if ac {
		allowed = cfg.AllowUserChangeOnAC
	}
	// Застосування режиму, якого вимагає політика ForceBestPerformanceOnAC, дозволено завжди.
	if ac && cfg.ForceBestPerformanceOnAC && m == power.ModeBestPerformance {
		allowed = true
	}
	if !allowed {
		svcLog.Warning("Служба: зміну режиму на «%s» (процес %d) відхилено політикою", m.UkName(), pid)
		return encodeError(ErrPolicy)
	}

	setModeMu.Lock()
	defer setModeMu.Unlock()
	start := time.Now()
	err := power.SetMode(m, svcConfirm)
	if err != nil {
		svcLog.Error("Служба: не вдалося змінити режим на «%s» (процес %d): %v", m.UkName(), pid, err)
	} else {
		svcLog.Info("Служба: режим «%s» застосовано за запитом процесу %d за %d мс", m.UkName(), pid,
			time.Since(start).Milliseconds())
	}
	return encodeError(err)
}
