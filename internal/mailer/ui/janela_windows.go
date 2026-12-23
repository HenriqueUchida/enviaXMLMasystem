//go:build windows

package ui

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"acw-agentes/internal/mailer/job"
	"acw-agentes/internal/mailer/scheduler"
	"acw-agentes/internal/mailer/state"
	"acw-agentes/internal/shared/config"
)

const (
	nomeClasseJanelaPrincipal = "CPEnviaXMLMainWindowClass"

	abaStatus  = 0
	abaReenvio = 1

	idBtnAbaStatus     = 301
	idBtnAbaReenvio    = 302
	idBtnConfiguracao  = 303
	idChkAutostart     = 304
	idBtnAtualizar     = 305
	idBtnMinimizar     = 306
	idRadioUltimo      = 307
	idRadioEspecifico  = 308
	idEditPeriodo      = 309
	idBtnReenviarAgora = 310
)

type resultadoReenvioAsync struct {
	res job.ResultadoEnvio
	err error
}

type estadoJanelaPrincipal struct {
	opcoes OpcoesApp
	hwnd   uintptr
	dpi    int32
	hIcon  uintptr

	abaAtual        int
	resumo          ResumoStatus
	autostartAtivo  bool
	reenvioEmCurso  bool
	statusReenvio   string
	modoEspecifico  bool
	muAsync         sync.Mutex
	ultimoResultado *resultadoReenvioAsync

	hwndBtnAbaStatus    uintptr
	hwndBtnAbaReenvio   uintptr
	hwndBtnConfig       uintptr
	hwndChkAutostart    uintptr
	hwndBtnAtualizar    uintptr
	hwndBtnMinimizar    uintptr
	hwndRadioUltimo     uintptr
	hwndRadioEspecifico uintptr
	hwndEditPeriodo     uintptr
	hwndBtnReenviar     uintptr

	fonteHeaderTop uintptr
	fonteSecaoAzul uintptr
	fonteSubtitulo uintptr
	fontePadrao    uintptr
	fonteNegrito   uintptr
	fonteGrande    uintptr
	brushFundo     uintptr
	brushBranco    uintptr
}

var instanciaPrincipalAtiva *estadoJanelaPrincipal

func (e *estadoJanelaPrincipal) S(px int) int {
	return escalarDPI(e.dpi, px)
}

// ExecutarAppBandeja inicia o CPEnviaXML minimizado na bandeja do Windows e mantém o loop de mensagens Win32.
func ExecutarAppBandeja(opcoes OpcoesApp) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hMutex, unico := adquirirInstanciaUnica(nomeClasseJanelaPrincipal)
	if !unico {
		return nil
	}
	if hMutex != 0 {
		defer procCloseHandle.Call(hMutex)
	}

	dpi := obterDPISistema()
	if opcoes.Versao == "" {
		opcoes.Versao = VersaoPadrao
	}

	estado := &estadoJanelaPrincipal{
		opcoes:   opcoes,
		dpi:      dpi,
		abaAtual: abaStatus,
	}
	estado.recarregarDados()

	instanciaPrincipalAtiva = estado
	defer func() {
		estado.destruirRecursosGDI()
		instanciaPrincipalAtiva = nil
	}()

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	cursorArrow, _, _ := procLoadCursorW.Call(0, uintptr(idcArrow))
	estado.hIcon = carregarIconeAplicacao(opcoes.CaminhoIcone, dpi)
	estado.brushFundo = criarBrushCor(rgb(245, 246, 248))
	estado.brushBranco = criarBrushCor(rgb(255, 255, 255))

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         0x0003, // CS_HREDRAW | CS_VREDRAW
		LpfnWndProc:   syscall.NewCallback(wndProcPrincipal),
		HInstance:     hInstance,
		HIcon:         estado.hIcon,
		HIconSm:       estado.hIcon,
		HCursor:       cursorArrow,
		HbrBackground: estado.brushFundo,
		LpszClassName: utf16Ptr(nomeClasseJanelaPrincipal),
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	larguraCliente := int32(estado.S(760))
	alturaCliente := int32(estado.S(500))
	estiloJanela := uintptr(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox | wsClipChildren)

	rcJanela := rectWin32{Left: 0, Top: 0, Right: larguraCliente, Bottom: alturaCliente}
	procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rcJanela)), estiloJanela, 0, 0)
	larguraTotal := int(rcJanela.Right - rcJanela.Left)
	alturaTotal := int(rcJanela.Bottom - rcJanela.Top)

	largTela, _, _ := procGetSystemMetrics.Call(smCxScreen)
	altTela, _, _ := procGetSystemMetrics.Call(smCyScreen)
	posX := (int(largTela) - larguraTotal) / 2
	posY := (int(altTela) - alturaTotal) / 2
	if posX < 0 {
		posX = 0
	}
	if posY < 0 {
		posY = 0
	}

	hwnd, _, errCreate := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr(nomeClasseJanelaPrincipal))),
		uintptr(unsafe.Pointer(utf16Ptr("CPEnviaXML — Envio de XMLs NFC-e"))),
		estiloJanela,
		uintptr(posX), uintptr(posY), uintptr(larguraTotal), uintptr(alturaTotal),
		0, 0, hInstance, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("falha ao criar janela principal: %v", errCreate)
	}

	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, estado.hIcon)
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, estado.hIcon)

	if err := adicionarIconeBandeja(hwnd, estado.hIcon, "CPEnviaXML — Clique duplo para abrir"); err != nil {
		procDestroyWindow.Call(hwnd)
		return err
	}
	defer removerIconeBandeja(hwnd)

	// Atualiza o painel de status periodicamente enquanto a janela estiver aberta (30s).
	procSetTimer.Call(hwnd, timerRefresh, 30000, 0)
	defer procKillTimer.Call(hwnd, timerRefresh)

	if opcoes.AbrirConfigInicio {
		estado.mostrarJanela()
		estado.abrirTelaConfiguracao()
	}

	var m msgWin32
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	return nil
}

func wndProcPrincipal(hwnd uintptr, msgID uint32, wParam, lParam uintptr) uintptr {
	estado := instanciaPrincipalAtiva
	if estado == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msgID), wParam, lParam)
		return ret
	}

	switch msgID {
	case wmCreate:
		estado.hwnd = hwnd
		estado.inicializarControles(hwnd)
		return 0

	case wmClose:
		// Fechar no 'X' apenas oculta para a bandeja mantendo o agendador ativo.
		procShowWindow.Call(hwnd, swHide)
		return 0

	case wmTimer:
		if wParam == timerRefresh {
			estado.recarregarDados()
			estado.atualizarControlesEstado()
			procInvalidateRect.Call(hwnd, 0, 1)
		}
		return 0

	case wmAppMostrar:
		estado.recarregarDados()
		estado.atualizarControlesEstado()
		estado.mostrarJanela()
		return 0

	case wmAppTray:
		switch uint32(lParam & 0xFFFF) {
		case wmLButtonDblClk:
			estado.recarregarDados()
			estado.atualizarControlesEstado()
			estado.mostrarJanela()
		case wmRButtonUp:
			estado.recarregarDados()
			exibirMenuBandeja(hwnd, estado.autostartAtivo)
		}
		return 0

	case wmAppReenvioFim:
		estado.finalizarReenvioAsync()
		return 0

	case wmCtlColorStatic:
		hdc := wParam
		procSetBkMode.Call(hdc, transparentMode)
		procSetTextColor.Call(hdc, uintptr(rgb(25, 30, 38)))
		if lParam == estado.hwndChkAutostart {
			return estado.brushFundo
		}
		return estado.brushBranco

	case wmCtlColorEdit:
		hdc := wParam
		procSetBkColor.Call(hdc, uintptr(rgb(255, 255, 255)))
		procSetTextColor.Call(hdc, uintptr(rgb(20, 26, 34)))
		return estado.brushBranco

	case wmPaint:
		estado.pintarJanela(hwnd)
		return 0

	case wmDrawItem:
		if lParam != 0 {
			var dis drawItemStruct
			procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&dis)), lParam, unsafe.Sizeof(dis))
			estado.desenharBotao(&dis)
			return 1
		}

	case wmCommand:
		id := int(wParam & 0xFFFF)
		switch id {
		case idMenuAbrir:
			estado.recarregarDados()
			estado.atualizarControlesEstado()
			estado.mostrarJanela()
		case idMenuConfig, idBtnConfiguracao:
			estado.mostrarJanela()
			estado.abrirTelaConfiguracao()
		case idMenuAutostart:
			estado.alternarAutostart(!estado.autostartAtivo)
		case idMenuSair:
			estado.encerrarAplicacao()
		case idBtnAbaStatus:
			estado.trocarAba(abaStatus)
		case idBtnAbaReenvio:
			estado.trocarAba(abaReenvio)
		case idChkAutostart:
			marc, _, _ := procSendMessageW.Call(estado.hwndChkAutostart, bmGetCheck, 0, 0)
			estado.alternarAutostart(marc == bstChecked)
		case idBtnAtualizar:
			estado.recarregarDados()
			estado.atualizarControlesEstado()
			procInvalidateRect.Call(hwnd, 0, 1)
		case idBtnMinimizar:
			procShowWindow.Call(hwnd, swHide)
		case idRadioUltimo:
			estado.modoEspecifico = false
			procEnableWindow.Call(estado.hwndEditPeriodo, 0)
		case idRadioEspecifico:
			estado.modoEspecifico = true
			procEnableWindow.Call(estado.hwndEditPeriodo, 1)
		case idBtnReenviarAgora:
			estado.iniciarReenvioAsync()
		}
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msgID), wParam, lParam)
	return ret
}

func (e *estadoJanelaPrincipal) inicializarControles(hwnd uintptr) {
	e.fonteHeaderTop = criarFonteSegoeDPI(e.dpi, 18, 700)
	e.fonteSecaoAzul = criarFonteSegoeDPI(e.dpi, 15, 600)
	e.fonteSubtitulo = criarFonteSegoeDPI(e.dpi, 14, 700)
	e.fontePadrao = criarFonteSegoeDPI(e.dpi, 14, 400)
	e.fonteNegrito = criarFonteSegoeDPI(e.dpi, 14, 700)
	e.fonteGrande = criarFonteSegoeDPI(e.dpi, 18, 700)

	// Abas + Botão ⚙ Configuração (padrão visual integradorTagsell)
	e.hwndBtnAbaStatus = criarControleFilho("BUTTON", "Status", wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		e.S(12), e.S(44), e.S(118), e.S(28), hwnd, idBtnAbaStatus, e.fonteNegrito)
	e.hwndBtnAbaReenvio = criarControleFilho("BUTTON", "Reenvio", wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		e.S(134), e.S(44), e.S(118), e.S(28), hwnd, idBtnAbaReenvio, e.fonteNegrito)
	e.hwndBtnConfig = criarControleFilho("BUTTON", "⚙ Configuração", wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		e.S(604), e.S(42), e.S(144), e.S(28), hwnd, idBtnConfiguracao, e.fonteNegrito)

	// Controles da Aba Status
	e.hwndChkAutostart = criarControleFilho("BUTTON", "Iniciar automaticamente com o Windows",
		wsChild|wsVisible|wsTabStop|bsAutoCheckBox,
		e.S(24), e.S(410), e.S(340), e.S(24), hwnd, idChkAutostart, e.fontePadrao)

	e.hwndBtnAtualizar = criarControleFilho("BUTTON", "Atualizar Status",
		wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		e.S(428), e.S(448), e.S(148), e.S(34), hwnd, idBtnAtualizar, e.fonteNegrito)
	e.hwndBtnMinimizar = criarControleFilho("BUTTON", "Minimizar p/ Bandeja",
		wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		e.S(586), e.S(448), e.S(156), e.S(34), hwnd, idBtnMinimizar, e.fonteNegrito)

	// Controles da Aba Reenvio (inicialmente ocultos)
	textoUltimo := fmt.Sprintf("Reenviar último período (%s)", e.resumo.UltimoPeriodoSugerido)
	e.hwndRadioUltimo = criarControleFilho("BUTTON", textoUltimo,
		wsChild|wsTabStop|wsGroup|bsAutoRadioButton,
		e.S(40), e.S(160), e.S(360), e.S(26), hwnd, idRadioUltimo, e.fontePadrao)
	e.hwndRadioEspecifico = criarControleFilho("BUTTON", "Reenviar período específico (MM/AAAA ou AAAAMM):",
		wsChild|wsTabStop|bsAutoRadioButton,
		e.S(40), e.S(200), e.S(360), e.S(26), hwnd, idRadioEspecifico, e.fontePadrao)
	e.hwndEditPeriodo = criarControleFilho("EDIT", e.resumo.UltimoPeriodoSugerido,
		wsChild|wsTabStop|wsBorder|esAutohScroll,
		e.S(410), e.S(198), e.S(130), e.S(28), hwnd, idEditPeriodo, e.fontePadrao)
	e.hwndBtnReenviar = criarControleFilho("BUTTON", "Reenviar XMLs",
		wsChild|wsTabStop|bsOwnerDraw,
		e.S(40), e.S(300), e.S(180), e.S(38), hwnd, idBtnReenviarAgora, e.fonteNegrito)

	procSendMessageW.Call(e.hwndRadioUltimo, bmSetCheck, bstChecked, 0)
	procEnableWindow.Call(e.hwndEditPeriodo, 0)

	e.atualizarControlesEstado()
	e.aplicarVisibilidadeAbas()
}

func (e *estadoJanelaPrincipal) recarregarDados() {
	var est, errEst = func() (*state.Estado, error) {
		if e.opcoes.ObterEstado != nil {
			return e.opcoes.ObterEstado()
		}
		return nil, nil
	}()
	_ = errEst

	var cfg = func() *config.Config {
		if e.opcoes.ObterConfig != nil {
			return e.opcoes.ObterConfig()
		}
		return nil
	}()

	e.resumo = MontarResumoStatus(est, cfg, time.Now())

	if e.opcoes.AutostartAtivo != nil {
		if ativo, err := e.opcoes.AutostartAtivo(); err == nil {
			e.autostartAtivo = ativo
		}
	}
}

func (e *estadoJanelaPrincipal) atualizarControlesEstado() {
	if e.hwndChkAutostart != 0 {
		if e.autostartAtivo {
			procSendMessageW.Call(e.hwndChkAutostart, bmSetCheck, bstChecked, 0)
		} else {
			procSendMessageW.Call(e.hwndChkAutostart, bmSetCheck, bstUncheck, 0)
		}
	}
	if e.hwndRadioUltimo != 0 {
		definirTextoControle(e.hwndRadioUltimo, fmt.Sprintf("Reenviar último período (%s)", e.resumo.UltimoPeriodoSugerido))
	}
}

func (e *estadoJanelaPrincipal) trocarAba(novaAba int) {
	if e.abaAtual == novaAba {
		return
	}
	e.abaAtual = novaAba
	e.recarregarDados()
	e.atualizarControlesEstado()
	e.aplicarVisibilidadeAbas()
	procInvalidateRect.Call(e.hwnd, 0, 1)
}

func (e *estadoJanelaPrincipal) aplicarVisibilidadeAbas() {
	visStatus := uintptr(swHide)
	visReenvio := uintptr(swHide)
	if e.abaAtual == abaStatus {
		visStatus = swShow
	} else {
		visReenvio = swShow
	}

	procShowWindow.Call(e.hwndChkAutostart, visStatus)
	procShowWindow.Call(e.hwndBtnAtualizar, visStatus)
	procShowWindow.Call(e.hwndBtnMinimizar, visStatus)

	procShowWindow.Call(e.hwndRadioUltimo, visReenvio)
	procShowWindow.Call(e.hwndRadioEspecifico, visReenvio)
	procShowWindow.Call(e.hwndEditPeriodo, visReenvio)
	procShowWindow.Call(e.hwndBtnReenviar, visReenvio)
}

func (e *estadoJanelaPrincipal) mostrarJanela() {
	procShowWindow.Call(e.hwnd, swRestore)
	procShowWindow.Call(e.hwnd, swShow)
	procSetForegroundWindow.Call(e.hwnd)
	procUpdateWindow.Call(e.hwnd)
}

func (e *estadoJanelaPrincipal) alternarAutostart(novoValor bool) {
	if e.opcoes.DefinirAutostart == nil {
		return
	}
	if err := e.opcoes.DefinirAutostart(novoValor); err != nil {
		exibirCaixaMensagem(e.hwnd, "Iniciar com o Windows", fmt.Sprintf("Não foi possível alterar a opção:\n%v", err), mbIconError)
	} else {
		e.autostartAtivo = novoValor
	}
	e.atualizarControlesEstado()
}

func (e *estadoJanelaPrincipal) abrirTelaConfiguracao() {
	var cfgAtual *config.Config
	if e.opcoes.ObterConfig != nil {
		cfgAtual = e.opcoes.ObterConfig()
	}

	salvou := exibirDialogConfiguracao(e.hwnd, e.dpi, e.hIcon, cfgAtual, e.opcoes.CifrarSenha, e.opcoes.SalvarConfig)
	if salvou {
		e.recarregarDados()
		e.atualizarControlesEstado()
		procInvalidateRect.Call(e.hwnd, 0, 1)
	}
}

func (e *estadoJanelaPrincipal) iniciarReenvioAsync() {
	if e.reenvioEmCurso {
		return
	}
	if !e.resumo.Configurada {
		exibirCaixaMensagem(e.hwnd, "Configuração necessária", "Configure os parâmetros do sistema clicando em ⚙ Configuração antes de reenviar XMLs.", mbIconWarning)
		return
	}

	var periodoEspecifico scheduler.Periodo
	if e.modoEspecifico {
		texto := lerTextoControle(e.hwndEditPeriodo)
		p, err := ValidarPeriodoReenvio(texto)
		if err != nil {
			exibirCaixaMensagem(e.hwnd, "Período inválido", err.Error(), mbIconWarning)
			return
		}
		periodoEspecifico = p
	}

	e.reenvioEmCurso = true
	e.statusReenvio = "Consultando contingências e preparando envio..."
	procEnableWindow.Call(e.hwndBtnReenviar, 0)
	procInvalidateRect.Call(e.hwnd, 0, 1)

	modoEsp := e.modoEspecifico
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		var res job.ResultadoEnvio
		var err error
		if modoEsp {
			if e.opcoes.ReenviarPeriodo != nil {
				res, err = e.opcoes.ReenviarPeriodo(ctx, periodoEspecifico)
			} else {
				err = errors.New("serviço de reenvio indisponível")
			}
		} else {
			if e.opcoes.ReenviarUltimo != nil {
				res, err = e.opcoes.ReenviarUltimo(ctx)
			} else {
				err = errors.New("serviço de reenvio indisponível")
			}
		}

		e.muAsync.Lock()
		e.ultimoResultado = &resultadoReenvioAsync{res: res, err: err}
		e.muAsync.Unlock()

		procPostMessageW.Call(e.hwnd, wmAppReenvioFim, 0, 0)
	}()
}

func (e *estadoJanelaPrincipal) finalizarReenvioAsync() {
	e.muAsync.Lock()
	r := e.ultimoResultado
	e.ultimoResultado = nil
	e.muAsync.Unlock()

	e.reenvioEmCurso = false
	procEnableWindow.Call(e.hwndBtnReenviar, 1)
	e.recarregarDados()
	e.atualizarControlesEstado()

	if r == nil {
		e.statusReenvio = ""
		procInvalidateRect.Call(e.hwnd, 0, 1)
		return
	}

	if r.err != nil {
		var errCont *job.ErroContingenciaPendente
		if errors.As(r.err, &errCont) {
			e.statusReenvio = fmt.Sprintf("Envio bloqueado: %d cupom(ns) em contingência pendente(s).", len(errCont.Cupons))
			procInvalidateRect.Call(e.hwnd, 0, 1)
			exibirCaixaMensagem(
				e.hwnd,
				"Reenvio bloqueado por contingência",
				fmt.Sprintf("%s\n\nTransmita as contingências pendentes no PDV antes de reenviar os XMLs.", errCont.Error()),
				mbIconWarning,
			)
			return
		}
		e.statusReenvio = fmt.Sprintf("Erro no reenvio: %v", r.err)
		procInvalidateRect.Call(e.hwnd, 0, 1)
		exibirCaixaMensagem(e.hwnd, "Falha no reenvio", r.err.Error(), mbIconError)
		return
	}

	e.statusReenvio = fmt.Sprintf("Último reenvio concluído (%s).", r.res.Periodo.MMAAAA())
	procInvalidateRect.Call(e.hwnd, 0, 1)
	exibirCaixaMensagem(e.hwnd, "Reenvio concluído", FormatarResultadoReenvio(r.res), mbIconInfo)
}

func (e *estadoJanelaPrincipal) encerrarAplicacao() {
	removerIconeBandeja(e.hwnd)
	if e.opcoes.AoEncerrar != nil {
		e.opcoes.AoEncerrar()
	}
	procDestroyWindow.Call(e.hwnd)
}

func (e *estadoJanelaPrincipal) pintarJanela(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	var rc rectWin32
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	larg := int(rc.Right - rc.Left)

	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), e.brushFundo)
	procSetBkMode.Call(hdc, transparentMode)

	// 1. Barra Superior Cinza Escuro (#6E6E6E) — padrão integradorTagsell
	rcTop := rectWin32{Left: 0, Top: 0, Right: rc.Right, Bottom: int32(e.S(38))}
	brushTop := criarBrushCor(rgb(110, 110, 110))
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcTop)), brushTop)
	procDeleteObject.Call(brushTop)

	desenharTextoPos(hdc, e.fontePadrao, rgb(235, 235, 235), e.S(16), e.S(10), e.S(460), e.resumo.PDVTexto)

	rcTituloTop := rectWin32{Left: int32(e.S(480)), Top: 0, Right: rc.Right - int32(e.S(16)), Bottom: int32(e.S(38))}
	desenharTextoRect(hdc, e.fonteHeaderTop, rgb(255, 255, 255), rcTituloTop, dtSingleLine|dtVCenter|dtRight|dtNoPrefix,
		fmt.Sprintf("CPEnviaXML v%s", e.opcoes.Versao))

	// 2. Faixa Azul Institucional (#0054A6)
	rcAzul := rectWin32{Left: int32(e.S(12)), Top: int32(e.S(72)), Right: rc.Right - int32(e.S(12)), Bottom: int32(e.S(102))}
	brushAzul := criarBrushCor(rgb(0, 84, 166))
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcAzul)), brushAzul)
	procDeleteObject.Call(brushAzul)

	tituloSecao := "Status do serviço e último e-mail enviado"
	if e.abaAtual == abaReenvio {
		tituloSecao = "Reenvio manual de XMLs NFC-e"
	}
	desenharTextoPos(hdc, e.fonteSecaoAzul, rgb(255, 255, 255), e.S(24), e.S(79), larg-e.S(48), tituloSecao)

	if e.abaAtual == abaStatus {
		e.pintarConteudoStatus(hdc, larg)
	} else {
		e.pintarConteudoReenvio(hdc, larg)
	}
}

func (e *estadoJanelaPrincipal) pintarConteudoStatus(hdc uintptr, larg int) {
	// Card 1: Último E-mail Enviado
	desenharCartaoBranco(hdc, e.brushBranco, e.dpi, e.S(16), e.S(116), larg-e.S(16), e.S(280))
	desenharTextoPos(hdc, e.fonteSubtitulo, rgb(0, 84, 166), e.S(32), e.S(128), e.S(400), "Último E-mail Enviado")

	desenharTextoPos(hdc, e.fonteNegrito, rgb(52, 64, 84), e.S(32), e.S(158), e.S(140), "Data / Hora:")
	desenharTextoPos(hdc, e.fonteGrande, rgb(0, 84, 166), e.S(160), e.S(155), larg-e.S(190), e.resumo.UltimoEmailData)

	desenharTextoPos(hdc, e.fonteNegrito, rgb(52, 64, 84), e.S(32), e.S(188), e.S(140), "Tipo:")
	desenharTextoPos(hdc, e.fontePadrao, rgb(25, 30, 38), e.S(160), e.S(188), larg-e.S(190), e.resumo.UltimoEmailTipo)

	desenharTextoPos(hdc, e.fonteNegrito, rgb(52, 64, 84), e.S(32), e.S(212), e.S(140), "Período:")
	desenharTextoPos(hdc, e.fontePadrao, rgb(25, 30, 38), e.S(160), e.S(212), larg-e.S(190), e.resumo.UltimoEmailPeriodo)

	desenharTextoPos(hdc, e.fonteNegrito, rgb(52, 64, 84), e.S(32), e.S(236), e.S(140), "Destinatários:")
	desenharTextoPos(hdc, e.fontePadrao, rgb(25, 30, 38), e.S(160), e.S(236), larg-e.S(190), e.resumo.UltimoEmailDestino)

	desenharTextoPos(hdc, e.fonteNegrito, rgb(52, 64, 84), e.S(32), e.S(258), e.S(140), "Resumo:")
	desenharTextoPos(hdc, e.fontePadrao, rgb(25, 30, 38), e.S(160), e.S(258), larg-e.S(190), e.resumo.UltimoEmailResumo)

	// Card 2: Situação do Agendador e Histórico
	desenharCartaoBranco(hdc, e.brushBranco, e.dpi, e.S(16), e.S(294), larg-e.S(16), e.S(396))
	desenharTextoPos(hdc, e.fonteSubtitulo, rgb(0, 84, 166), e.S(32), e.S(306), e.S(400), "Situação das Rotinas")

	desenharTextoPos(hdc, e.fonteNegrito, rgb(52, 64, 84), e.S(32), e.S(332), e.S(170), "Agendador:")
	desenharTextoPos(hdc, e.fontePadrao, rgb(25, 30, 38), e.S(200), e.S(332), larg-e.S(228), e.resumo.AgendadorTexto)

	desenharTextoPos(hdc, e.fonteNegrito, rgb(52, 64, 84), e.S(32), e.S(354), e.S(170), "Último período XML:")
	desenharTextoPos(hdc, e.fontePadrao, rgb(25, 30, 38), e.S(200), e.S(354), larg-e.S(228), e.resumo.UltimoPeriodoTexto)

	desenharTextoPos(hdc, e.fonteNegrito, rgb(52, 64, 84), e.S(32), e.S(374), e.S(170), "Última checagem:")
	desenharTextoPos(hdc, e.fontePadrao, rgb(25, 30, 38), e.S(200), e.S(374), larg-e.S(228), e.resumo.UltimaChecagemTexto)
}

func (e *estadoJanelaPrincipal) pintarConteudoReenvio(hdc uintptr, larg int) {
	desenharCartaoBranco(hdc, e.brushBranco, e.dpi, e.S(16), e.S(116), larg-e.S(16), e.S(410))
	desenharTextoPos(hdc, e.fonteSubtitulo, rgb(0, 84, 166), e.S(32), e.S(130), e.S(480), "Escolha o período para reenvio dos XMLs à contabilidade")

	rcAviso := rectWin32{
		Left:   int32(e.S(40)),
		Top:    int32(e.S(244)),
		Right:  int32(larg - e.S(40)),
		Bottom: int32(e.S(290)),
	}
	desenharTextoRect(hdc, e.fontePadrao, rgb(102, 112, 133), rcAviso, dtWordBreak|dtNoPrefix,
		"Antes de enviar, o sistema consulta o Firebird em busca de cupons em contingência pendentes. Se houver pendência, o reenvio é bloqueado e o motivo é exibido na tela.")

	if e.statusReenvio != "" {
		desenharTextoPos(hdc, e.fonteNegrito, rgb(0, 84, 166), e.S(40), e.S(356), larg-e.S(80), e.statusReenvio)
	}
}

func (e *estadoJanelaPrincipal) desenharBotao(dis *drawItemStruct) {
	switch dis.CtlID {
	case idBtnAbaStatus:
		if e.abaAtual == abaStatus {
			desenharBotaoArredondado(dis, e.dpi, e.fonteNegrito, "Status", rgb(255, 255, 255), rgb(0, 84, 166), rgb(0, 102, 204))
		} else {
			desenharBotaoArredondado(dis, e.dpi, e.fontePadrao, "Status", rgb(230, 234, 240), rgb(198, 205, 214), rgb(60, 70, 82))
		}
	case idBtnAbaReenvio:
		if e.abaAtual == abaReenvio {
			desenharBotaoArredondado(dis, e.dpi, e.fonteNegrito, "Reenvio", rgb(255, 255, 255), rgb(0, 84, 166), rgb(0, 102, 204))
		} else {
			desenharBotaoArredondado(dis, e.dpi, e.fontePadrao, "Reenvio", rgb(230, 234, 240), rgb(198, 205, 214), rgb(60, 70, 82))
		}
	case idBtnConfiguracao:
		desenharBotaoArredondado(dis, e.dpi, e.fonteNegrito, "⚙ Configuração", rgb(255, 255, 255), rgb(0, 84, 166), rgb(0, 84, 166))
	case idBtnAtualizar:
		desenharBotaoArredondado(dis, e.dpi, e.fonteNegrito, "Atualizar Status", rgb(0, 84, 166), rgb(0, 68, 136), rgb(255, 255, 255))
	case idBtnMinimizar:
		desenharBotaoArredondado(dis, e.dpi, e.fontePadrao, "Minimizar p/ Bandeja", rgb(236, 239, 244), rgb(185, 192, 202), rgb(40, 48, 58))
	case idBtnReenviarAgora:
		label := "Reenviar XMLs"
		if e.reenvioEmCurso {
			label = "Enviando..."
		}
		desenharBotaoArredondado(dis, e.dpi, e.fonteNegrito, label, rgb(0, 84, 166), rgb(0, 68, 136), rgb(255, 255, 255))
	}
}

func (e *estadoJanelaPrincipal) destruirRecursosGDI() {
	for _, h := range []uintptr{
		e.fonteHeaderTop, e.fonteSecaoAzul, e.fonteSubtitulo,
		e.fontePadrao, e.fonteNegrito, e.fonteGrande,
		e.brushFundo, e.brushBranco,
	} {
		if h != 0 {
			procDeleteObject.Call(h)
		}
	}
}
