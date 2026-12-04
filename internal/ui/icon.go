//go:build windows

package ui

import (
	"syscall"
	"unsafe"

	"github.com/vgrebenetsky/powermode-tray/internal/power"
	"github.com/vgrebenetsky/powermode-tray/internal/winapi"
)

// rgb — колір у форматі червоний, зелений, синій.
type rgb struct{ r, g, b byte }

// modeColor повертає колір піктограми для режиму, щоб стан був помітний з першого погляду.
func modeColor(m power.Mode) rgb {
	switch m {
	case power.ModeBestPerformance:
		return rgb{0xE8, 0x7A, 0x12} // помаранчевий
	case power.ModeBalanced:
		return rgb{0x1E, 0x6F, 0xC0} // синій
	case power.ModeBestEfficiency:
		return rgb{0x23, 0x8F, 0x3E} // зелений
	}
	return rgb{0x75, 0x75, 0x75} // сірий — режим не визначено
}

// boltPolygon — контур блискавки (позначка роботи від мережі) у нормованих координатах.
var boltPolygon = [][2]float64{
	{0.60, 0.14}, {0.30, 0.56}, {0.48, 0.56}, {0.40, 0.88},
	{0.72, 0.42}, {0.53, 0.42}, {0.64, 0.14},
}

// insidePolygon перевіряє належність точки многокутнику (правило парності).
func insidePolygon(x, y float64, poly [][2]float64) bool {
	in := false
	j := len(poly) - 1
	for i := 0; i < len(poly); i++ {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			in = !in
		}
		j = i
	}
	return in
}

// createIcon малює піктограму програмно: кольорове коло за режимом,
// а за роботи від мережі — біла блискавка. Використовується згладжування 4×4.
func createIcon(size int, m power.Mode, ac bool) (syscall.Handle, error) {
	if size < 16 {
		size = 16
	}
	bi := winapi.BitmapInfo{Header: winapi.BitmapInfoHeader{
		BiWidth:       int32(size),
		BiHeight:      -int32(size), // від'ємна висота — рядки зверху вниз
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: winapi.BI_RGB,
	}}
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))

	var bits unsafe.Pointer
	hbm, _, err := winapi.ProcCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)),
		winapi.DIB_RGB_COLORS, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		return 0, err
	}
	defer winapi.ProcDeleteObject.Call(hbm)

	pix := unsafe.Slice((*uint32)(bits), size*size)
	col := modeColor(m)
	const ss = 4 // кількість підвибірок на вісь
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var circle, bolt int
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/ss) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/ss) / float64(size)
					dx, dy := x-0.5, y-0.5
					if dx*dx+dy*dy <= 0.47*0.47 {
						circle++
						if ac && insidePolygon(x, y, boltPolygon) {
							bolt++
						}
					}
				}
			}
			total := ss * ss
			if circle == 0 {
				pix[py*size+px] = 0
				continue
			}
			// Змішування білого кольору блискавки з кольором кола.
			t := float64(bolt) / float64(circle)
			r := byte(float64(col.r)*(1-t) + 255*t)
			g := byte(float64(col.g)*(1-t) + 255*t)
			b := byte(float64(col.b)*(1-t) + 255*t)
			a := byte(255 * circle / total)
			pix[py*size+px] = uint32(a)<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
		}
	}

	// Монохромна маска (заповнена нулями); прозорість визначає альфа-канал.
	stride := ((size + 15) / 16) * 2
	maskBits := make([]byte, stride*size)
	mask, _, _ := winapi.ProcCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1,
		uintptr(unsafe.Pointer(&maskBits[0])))
	if mask == 0 {
		return 0, syscall.EINVAL
	}
	defer winapi.ProcDeleteObject.Call(mask)

	ii := winapi.IconInfo{FIcon: 1, HbmMask: syscall.Handle(mask), HbmColor: syscall.Handle(hbm)}
	h, _, err := winapi.ProcCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	if h == 0 {
		return 0, err
	}
	return syscall.Handle(h), nil
}
