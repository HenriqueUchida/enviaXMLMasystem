//go:build windows

package ui

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	// Estilos de janela e controles
	wsOverlapped   = 0x00000000
	wsCaption      = 0x00C00000
	wsSysMenu      = 0x00080000
	wsMinimizeBox  = 0x00020000
	wsVisible      = 0x10000000
	wsDisabled     = 0x08000000
	wsChild        = 0x40000000
	wsTabStop      = 0x00010000
	wsClipChildren = 0x02000000
	wsBorder       = 0x00800000
	wsVScroll      = 0x00200000
	wsGroup        = 0x00020000

	esAutohScroll = 0x0080
	esPassword    = 0x0020

	bsAutoCheckBox    = 0x00000003
	bsAutoRadioButton = 0x00000009
	bsOwnerDraw       = 0x0000000B

	bmGetCheck = 0x00F0
	bmSetCheck = 0x00F1
	bstChecked = 1
	bstUncheck = 0

	cbsDropDownList = 0x0003
	cbAddString     = 0x0143
	cbSetCurSel     = 0x014E
	cbGetCurSel     = 0x0147

	// Mensagens Win32
	wmCreate         = 0x0001
	wmDestroy        = 0x0002
	wmSize           = 0x0005
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmDrawItem       = 0x002B
	wmSetFont        = 0x0030
	wmSetIcon        = 0x0080
	wmCommand        = 0x0111
	wmTimer          = 0x0113
	wmCtlColorEdit   = 0x0133
	wmCtlColorStatic = 0x0138
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205

	wmApp           = 0x8000
	wmAppTray       = wmApp + 1
	wmAppReenvioFim = wmApp + 2
	wmAppMostrar    = wmApp + 3

	// Tray / Shell_NotifyIconW
	nimAdd        = 0x00000000
	nimModify     = 0x00000001
	nimDelete     = 0x00000002
	nifMessage    = 0x00000001
	nifIcon       = 0x00000002
	nifTip        = 0x00000004
	trayIconID    = 1
	timerRefresh  = 1001
	mutexNomeUnic = `Local\CPEnviaXML_SingleInstance`
	errAlreadyEx  = 183

	// Menu popup
	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfChecked   = 0x00000008
	mfUnchecked = 0x00000000
	tpmBottom   = 0x0020
	tpmRightBtn = 0x0002

	// Constantes diversas
	swHide                  = 0
	swShow                  = 5
	swRestore               = 9
	smCxScreen              = 0
	smCyScreen              = 1
	idcArrow                = 32512
	idiApplication          = 32512
	imageIcon               = 1
	lrLoadFromFile          = 0x00000010
	iconSmall               = 0
	iconBig                 = 1
	transparentMode         = 1
	odsSelected             = 0x0001
	odsDisabled             = 0x0004
	dtSingleLine            = 0x0020
	dtVCenter               = 0x0004
	dtCenter                = 0x0001
	dtRight                 = 0x0002
	dtNoPrefix              = 0x0800
	dtEndEllipsis           = 0x00008000
	dtWordBreak             = 0x00000010
	psSolid                 = 0
	logPixelsX              = 88
	cleartypeNaturalQuality = 6

	mbIconError   = 0x00000010
	mbIconWarning = 0x00000030
	mbIconInfo    = 0x00000040

	// IDs de menu da bandeja
	idMenuAbrir     = 9001
	idMenuConfig    = 9002
	idMenuAutostart = 9003
	idMenuSair      = 9004
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
	procRtlMoveMemory        = kernel32.NewProc("RtlMoveMemory")
	procCreateMutexW         = kernel32.NewProc("CreateMutexW")
	procCloseHandle          = kernel32.NewProc("CloseHandle")
	procSetProcessDPIAware   = user32.NewProc("SetProcessDPIAware")
	procGetDC                = user32.NewProc("GetDC")
	procReleaseDC            = user32.NewProc("ReleaseDC")
	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procShowWindow           = user32.NewProc("ShowWindow")
	procUpdateWindow         = user32.NewProc("UpdateWindow")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procFindWindowW          = user32.NewProc("FindWindowW")
	procEnableWindow         = user32.NewProc("EnableWindow")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procGetSystemMetrics     = user32.NewProc("GetSystemMetrics")
	procLoadCursorW          = user32.NewProc("LoadCursorW")
	procLoadIconW            = user32.NewProc("LoadIconW")
	procLoadImageW           = user32.NewProc("LoadImageW")
	procSendMessageW         = user32.NewProc("SendMessageW")
	procGetWindowTextLengthW = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW       = user32.NewProc("GetWindowTextW")
	procSetWindowTextW       = user32.NewProc("SetWindowTextW")
	procBeginPaint           = user32.NewProc("BeginPaint")
	procEndPaint             = user32.NewProc("EndPaint")
	procInvalidateRect       = user32.NewProc("InvalidateRect")
	procFillRect             = user32.NewProc("FillRect")
	procDrawTextW            = user32.NewProc("DrawTextW")
	procAdjustWindowRectEx   = user32.NewProc("AdjustWindowRectEx")
	procGetClientRect        = user32.NewProc("GetClientRect")
	procMessageBoxW          = user32.NewProc("MessageBoxW")
	procCreatePopupMenu      = user32.NewProc("CreatePopupMenu")
	procAppendMenuW          = user32.NewProc("AppendMenuW")
	procTrackPopupMenu       = user32.NewProc("TrackPopupMenu")
	procDestroyMenu          = user32.NewProc("DestroyMenu")
	procGetCursorPos         = user32.NewProc("GetCursorPos")
	procSetTimer             = user32.NewProc("SetTimer")
	procKillTimer            = user32.NewProc("KillTimer")

	procGetDeviceCaps    = gdi32.NewProc("GetDeviceCaps")
	procCreateFontW      = gdi32.NewProc("CreateFontW")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procSetBkColor       = gdi32.NewProc("SetBkColor")
	procSetTextColor     = gdi32.NewProc("SetTextColor")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procCreatePen        = gdi32.NewProc("CreatePen")
	procRoundRect        = gdi32.NewProc("RoundRect")

	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
)

type rectWin32 struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type pointWin32 struct {
	X int32
	Y int32
}

type msgWin32 struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      pointWin32
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rectWin32
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	HDC        uintptr
	RcItem     rectWin32
	ItemData   uintptr
}

type notifyIconDataW struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

func utf16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

func rgb(r, g, b uint8) uint32 {
	return uint32(r) | (uint32(g) << 8) | (uint32(b) << 16)
}

func obterDPISistema() int32 {
	procSetProcessDPIAware.Call()
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		return 96
	}
	dpi, _, _ := procGetDeviceCaps.Call(hdc, logPixelsX)
	procReleaseDC.Call(0, hdc)
	if dpi < 96 {
		return 96
	}
	return int32(dpi)
}

func escalarDPI(dpi int32, px int) int {
	if dpi <= 0 {
		return px
	}
	return (px*int(dpi) + 48) / 96
}

func criarFonteSegoeDPI(dpi int32, alturaLogica int32, peso int32) uintptr {
	alturaFisica := -(alturaLogica*dpi + 48) / 96
	hFont, _, _ := procCreateFontW.Call(
		uintptr(alturaFisica),
		0, 0, 0,
		uintptr(peso),
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0,
		cleartypeNaturalQuality,
		0,
		uintptr(unsafe.Pointer(utf16Ptr("Segoe UI"))),
	)
	return hFont
}

func criarBrushCor(cor uint32) uintptr {
	hBrush, _, _ := procCreateSolidBrush.Call(uintptr(cor))
	return hBrush
}

func criarPenCor(espessura int, cor uint32) uintptr {
	hPen, _, _ := procCreatePen.Call(psSolid, uintptr(espessura), uintptr(cor))
	return hPen
}

func criarControleFilho(classe, texto string, style uintptr, x, y, w, h int, hwndParent uintptr, id int, fonte uintptr) uintptr {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	var txtPtr uintptr
	if texto != "" {
		txtPtr = uintptr(unsafe.Pointer(utf16Ptr(texto)))
	}
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr(classe))),
		txtPtr,
		style,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		hwndParent,
		uintptr(id),
		hInst,
		0,
	)
	if hwnd != 0 && fonte != 0 {
		procSendMessageW.Call(hwnd, wmSetFont, fonte, 1)
	}
	return hwnd
}

func lerTextoControle(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	tam, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if tam == 0 {
		return ""
	}
	buf := make([]uint16, tam+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), tam+1)
	return syscall.UTF16ToString(buf)
}

func definirTextoControle(hwnd uintptr, texto string) {
	if hwnd == 0 {
		return
	}
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16Ptr(texto))))
}

func exibirCaixaMensagem(hwnd uintptr, titulo, mensagem string, icone uint32) {
	procMessageBoxW.Call(
		hwnd,
		uintptr(unsafe.Pointer(utf16Ptr(mensagem))),
		uintptr(unsafe.Pointer(utf16Ptr(titulo))),
		uintptr(icone),
	)
}

func desenharTextoRect(hdc, fonte uintptr, cor uint32, rc rectWin32, flags uintptr, texto string) {
	oldFont, _, _ := procSelectObject.Call(hdc, fonte)
	procSetTextColor.Call(hdc, uintptr(cor))
	procDrawTextW.Call(
		hdc,
		uintptr(unsafe.Pointer(utf16Ptr(texto))),
		^uintptr(0),
		uintptr(unsafe.Pointer(&rc)),
		flags,
	)
	procSelectObject.Call(hdc, oldFont)
}

func desenharTextoPos(hdc, fonte uintptr, cor uint32, x, y, larguraMax int, texto string) {
	rc := rectWin32{
		Left:   int32(x),
		Top:    int32(y),
		Right:  int32(x + larguraMax),
		Bottom: int32(y + 40),
	}
	desenharTextoRect(hdc, fonte, cor, rc, dtSingleLine|dtNoPrefix|dtEndEllipsis, texto)
}

func desenharCartaoBranco(hdc uintptr, brushBranco uintptr, dpi int32, left, top, right, bottom int) {
	pen := criarPenCor(1, rgb(208, 214, 222))
	oldBrush, _, _ := procSelectObject.Call(hdc, brushBranco)
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	raio := uintptr(escalarDPI(dpi, 8))
	procRoundRect.Call(hdc, uintptr(left), uintptr(top), uintptr(right), uintptr(bottom), raio, raio)
	procSelectObject.Call(hdc, oldBrush)
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(pen)
}

func desenharBotaoArredondado(dis *drawItemStruct, dpi int32, fonte uintptr, texto string, corFundo, corBorda, corTexto uint32) {
	pressionado := (dis.ItemState & odsSelected) != 0
	desabilitado := (dis.ItemState & odsDisabled) != 0
	if desabilitado {
		corFundo = rgb(210, 215, 222)
		corBorda = rgb(188, 194, 204)
		corTexto = rgb(120, 128, 140)
	} else if pressionado {
		corFundo = escurecerCor(corFundo, 22)
	}

	brush := criarBrushCor(corFundo)
	pen := criarPenCor(1, corBorda)
	oldBrush, _, _ := procSelectObject.Call(dis.HDC, brush)
	oldPen, _, _ := procSelectObject.Call(dis.HDC, pen)

	raio := uintptr(escalarDPI(dpi, 6))
	procRoundRect.Call(
		dis.HDC,
		uintptr(dis.RcItem.Left),
		uintptr(dis.RcItem.Top),
		uintptr(dis.RcItem.Right),
		uintptr(dis.RcItem.Bottom),
		raio, raio,
	)

	procSelectObject.Call(dis.HDC, oldBrush)
	procSelectObject.Call(dis.HDC, oldPen)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)

	procSetBkMode.Call(dis.HDC, transparentMode)
	desenharTextoRect(dis.HDC, fonte, corTexto, dis.RcItem, dtSingleLine|dtVCenter|dtCenter|dtNoPrefix, texto)
}

func escurecerCor(cor uint32, delta uint8) uint32 {
	r := uint8(cor & 0xFF)
	g := uint8((cor >> 8) & 0xFF)
	b := uint8((cor >> 16) & 0xFF)
	if r > delta {
		r -= delta
	} else {
		r = 0
	}
	if g > delta {
		g -= delta
	} else {
		g = 0
	}
	if b > delta {
		b -= delta
	} else {
		b = 0
	}
	return rgb(r, g, b)
}

func carregarIconeAplicacao(caminho string, dpi int32) uintptr {
	if caminho != "" {
		hIcon, _, _ := procLoadImageW.Call(
			0,
			uintptr(unsafe.Pointer(utf16Ptr(caminho))),
			imageIcon,
			uintptr(escalarDPI(dpi, 16)),
			uintptr(escalarDPI(dpi, 16)),
			lrLoadFromFile,
		)
		if hIcon != 0 {
			return hIcon
		}
	}
	hDefault, _, _ := procLoadIconW.Call(0, uintptr(idiApplication))
	return hDefault
}

func adicionarIconeBandeja(hwnd, hIcon uintptr, tooltip string) error {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.UID = trayIconID
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmAppTray
	nid.HIcon = hIcon

	tipUTF16, _ := syscall.UTF16FromString(tooltip)
	for i := 0; i < len(tipUTF16) && i < len(nid.SzTip)-1; i++ {
		nid.SzTip[i] = tipUTF16[i]
	}

	ret, _, err := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if ret == 0 {
		return fmt.Errorf("falha ao adicionar ícone na bandeja do Windows: %v", err)
	}
	return nil
}

func removerIconeBandeja(hwnd uintptr) {
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.Hwnd = hwnd
	nid.UID = trayIconID
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func exibirMenuBandeja(hwnd uintptr, autostartMarcado bool) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	procAppendMenuW.Call(hMenu, mfString, idMenuAbrir, uintptr(unsafe.Pointer(utf16Ptr("Abrir CPEnviaXML"))))
	procAppendMenuW.Call(hMenu, mfString, idMenuConfig, uintptr(unsafe.Pointer(utf16Ptr("⚙ Configuração"))))

	flagAuto := uintptr(mfString | mfUnchecked)
	if autostartMarcado {
		flagAuto = uintptr(mfString | mfChecked)
	}
	procAppendMenuW.Call(hMenu, flagAuto, idMenuAutostart, uintptr(unsafe.Pointer(utf16Ptr("Iniciar com o Windows"))))
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	procAppendMenuW.Call(hMenu, mfString, idMenuSair, uintptr(unsafe.Pointer(utf16Ptr("Sair"))))

	var pt pointWin32
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(hMenu, tpmBottom|tpmRightBtn, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, 0, 0, 0)
}

func adquirirInstanciaUnica(nomeClasseJanela string) (uintptr, bool) {
	hMutex, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(utf16Ptr(mutexNomeUnic))))
	if hMutex != 0 && lastErr == syscall.Errno(errAlreadyEx) {
		procCloseHandle.Call(hMutex)
		hwndExistente, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(utf16Ptr(nomeClasseJanela))), 0)
		if hwndExistente != 0 {
			procPostMessageW.Call(hwndExistente, wmAppMostrar, 0, 0)
		}
		return 0, false
	}
	return hMutex, true
}
