// Пакет logging реалізує журналювання технічних подій із ротацією файлів.
//
// Шлях за замовчуванням: %LOCALAPPDATA%\PowerModeSwitch\Logs.
// Ротація: до 5 файлів по 2 МБ (розділ 9.1 ТЗ).
// Усі записи журналу ведуться українською мовою. Персональні дані, назви
// програм і документів, облікові дані до журналу не записуються (розділ 9.2 ТЗ).
package logging

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Level — рівень журналювання.
type Level int

// Рівні журналювання в порядку зростання деталізації.
const (
	LevelError Level = iota
	LevelWarning
	LevelInfo
	LevelDebug
)

const (
	maxFileSize = 2 * 1024 * 1024 // 2 МБ
	maxFiles    = 5
	baseName    = "powermode"
)

// ParseLevel перетворює назву рівня з конфігурації на значення Level.
func ParseLevel(s string) Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "error":
		return LevelError
	case "warning":
		return LevelWarning
	case "debug":
		return LevelDebug
	}
	return LevelInfo
}

func (l Level) label() string {
	switch l {
	case LevelError:
		return "ПОМИЛКА"
	case LevelWarning:
		return "ПОПЕРЕДЖЕННЯ"
	case LevelDebug:
		return "НАЛАГОДЖЕННЯ"
	}
	return "ІНФО"
}

// Logger — потокобезпечний журнал із ротацією.
type Logger struct {
	mu    sync.Mutex
	dir   string
	file  *os.File
	size  int64
	level Level
}

// DefaultDir повертає типовий каталог журналів.
func DefaultDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "PowerModeSwitch", "Logs")
}

// New створює журнал. Якщо каталог недоступний, журнал працює «вхолосту»
// і не перериває роботу застосунку (NFR-08).
func New(dir string, level Level) *Logger {
	l := &Logger{dir: dir, level: level}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return l
	}
	l.open()
	return l
}

func (l *Logger) path(i int) string {
	if i == 0 {
		return filepath.Join(l.dir, baseName+".log")
	}
	return filepath.Join(l.dir, fmt.Sprintf("%s.%d.log", baseName, i))
}

func (l *Logger) open() {
	f, err := os.OpenFile(l.path(0), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		l.file = nil
		return
	}
	l.file = f
	if st, err := f.Stat(); err == nil {
		l.size = st.Size()
	}
}

// rotate зсуває файли: powermode.log → powermode.1.log → … → powermode.4.log.
func (l *Logger) rotate() {
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
	_ = os.Remove(l.path(maxFiles - 1))
	for i := maxFiles - 2; i >= 0; i-- {
		_ = os.Rename(l.path(i), l.path(i+1))
	}
	l.size = 0
	l.open()
}

// SetLevel змінює рівень журналювання під час роботи.
func (l *Logger) SetLevel(level Level) {
	l.mu.Lock()
	l.level = level
	l.mu.Unlock()
}

func (l *Logger) write(level Level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if level > l.level || l.file == nil {
		return
	}
	line := fmt.Sprintf("%s [%s] %s\r\n", time.Now().Format("2006-01-02 15:04:05.000"),
		level.label(), fmt.Sprintf(format, args...))
	if l.size+int64(len(line)) > maxFileSize {
		l.rotate()
		if l.file == nil {
			return
		}
	}
	n, err := l.file.WriteString(line)
	if err == nil {
		l.size += int64(n)
	}
}

// Error записує помилку.
func (l *Logger) Error(format string, args ...any) { l.write(LevelError, format, args...) }

// Warning записує попередження.
func (l *Logger) Warning(format string, args ...any) { l.write(LevelWarning, format, args...) }

// Info записує інформаційне повідомлення.
func (l *Logger) Info(format string, args ...any) { l.write(LevelInfo, format, args...) }

// Debug записує налагоджувальне повідомлення.
func (l *Logger) Debug(format string, args ...any) { l.write(LevelDebug, format, args...) }

// Dir повертає каталог журналів.
func (l *Logger) Dir() string { return l.dir }

// Close закриває файл журналу.
func (l *Logger) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		l.file.Close()
		l.file = nil
	}
}
