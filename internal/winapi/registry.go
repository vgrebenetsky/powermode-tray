//go:build windows

package winapi

import (
	"syscall"
	"unsafe"
)

// RegKey — дескриптор розділу реєстру.
type RegKey uintptr

// RegOpen відкриває розділ реєстру з вказаними правами доступу.
func RegOpen(root uintptr, path string, access uint32) (RegKey, uint32) {
	var k uintptr
	r, _, _ := ProcRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(Str(path))), 0,
		uintptr(access), uintptr(unsafe.Pointer(&k)))
	return RegKey(k), uint32(r)
}

// RegCreate відкриває або створює розділ реєстру для запису.
func RegCreate(root uintptr, path string) (RegKey, uint32) {
	var k uintptr
	r, _, _ := ProcRegCreateKeyExW.Call(root, uintptr(unsafe.Pointer(Str(path))), 0, 0, 0,
		uintptr(KEY_READ|KEY_WRITE), 0, uintptr(unsafe.Pointer(&k)), 0)
	return RegKey(k), uint32(r)
}

// Close закриває дескриптор розділу.
func (k RegKey) Close() {
	if k != 0 {
		ProcRegCloseKey.Call(uintptr(k))
	}
}

// ReadDWORD читає параметр типу DWORD. Другий результат — ознака наявності параметра.
func (k RegKey) ReadDWORD(name string) (uint32, bool, uint32) {
	var typ, val uint32
	size := uint32(4)
	r, _, _ := ProcRegQueryValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(Str(name))), 0,
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&val)), uintptr(unsafe.Pointer(&size)))
	if r != ERROR_SUCCESS {
		return 0, false, uint32(r)
	}
	if typ != REG_DWORD {
		// Параметр має неочікуваний тип — вважаємо його пошкодженим.
		return 0, false, 13 // ERROR_INVALID_DATA
	}
	return val, true, 0
}

// ReadString читає параметр типу REG_SZ або REG_EXPAND_SZ.
func (k RegKey) ReadString(name string) (string, bool, uint32) {
	var typ, size uint32
	namePtr := Str(name)
	r, _, _ := ProcRegQueryValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(namePtr)), 0,
		uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	if r != ERROR_SUCCESS {
		return "", false, uint32(r)
	}
	if typ != REG_SZ && typ != REG_EXPAND_SZ {
		return "", false, 13 // ERROR_INVALID_DATA
	}
	if size == 0 {
		return "", true, 0
	}
	buf := make([]uint16, size/2+1)
	r, _, _ = ProcRegQueryValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(namePtr)), 0,
		uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r != ERROR_SUCCESS {
		return "", false, uint32(r)
	}
	return syscall.UTF16ToString(buf), true, 0
}

// WriteString записує параметр типу REG_SZ.
func (k RegKey) WriteString(name, value string) uint32 {
	data, err := syscall.UTF16FromString(value)
	if err != nil {
		return 87 // ERROR_INVALID_PARAMETER: рядок містить символ NUL
	}
	r, _, _ := ProcRegSetValueExW.Call(uintptr(k), uintptr(unsafe.Pointer(Str(name))), 0, REG_SZ,
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	return uint32(r)
}

// DeleteValue видаляє параметр із розділу.
func (k RegKey) DeleteValue(name string) uint32 {
	r, _, _ := ProcRegDeleteValueW.Call(uintptr(k), uintptr(unsafe.Pointer(Str(name))))
	return uint32(r)
}
