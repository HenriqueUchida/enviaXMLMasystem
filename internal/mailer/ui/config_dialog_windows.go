//go:build windows

package ui

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"acw-agentes/internal/shared/config"
)

const (
	nomeClasseDialogConfig = "CPEnviaXMLConfigDialogClass"

	idBtnSalvarConfig   = 401
	idBtnCancelarConfig = 402
)

type estadoDialogConfig struct {
	hwnd         uintptr
	hwndPai      uintptr
	dpi          int32
	formInicial  FormularioConfig
	cifrarSenha  func(string) (string, error)
	salvarConfig func(*config.Config) error
	salvou       bool
	fechado      bool

	fonteHeader    uintptr
	fonteSecao     uintptr
	fontePadrao    uintptr
	fonteNegrito   uintptr
	brushFundo     uintptr
	brushBranco    uintptr

	// Controles Coluna Esquerda
	edPDVNumero   uintptr
	edPDVRazao    uintptr
	edPDVPastaXML uintptr

	edFBHost    uintptr
	edFBPorta   uintptr
	edFBBanco   uintptr
	edFBCharset uintptr

	edSMTPHost      uintptr
	edSMTPPorta     uintptr
	cbSMTPTLS       uintptr
	edSMTPUsuario   uintptr
	edSMTPNovaSenha uintptr
	edSMTPRemetente uintptr

	// Controles Coluna Direita
	edDestContabil uintptr
	edDestSuporte  uintptr

	edHorChecagem   uintptr
	edJanelaDias    uintptr
	edReenviarCada  uintptr
	edDiaMes        uintptr
	edHorEnvio      uintptr
	edAssunto       uintptr
	edSufixoParte   uintptr
	edLimiteMB      uintptr
	cbSemMovimento  uintptr
	edIntervaloVer  uintptr
	edPastaDados    uintptr

	btnSalvar   uintptr
	btnCancelar uintptr
}

var dialogConfigAtivo *estadoDialogConfig

func (d *estadoDialogConfig) S(px int) int {
	return escalarDPI(d.dpi, px)
}

func exibirDialogConfiguracao(
	hwndPai uintptr,
	dpi int32,
	hIcon uintptr,
	cfgAtual *config.Config,
	cifrarSenha func(string) (string, error),
	salvarConfig func(*config.Config) error,
) bool {
	if dialogConfigAtivo != nil {
		procSetForegroundWindow.Call(dialogConfigAtivo.hwnd)
		return false
	}

	dlg := &estadoDialogConfig{
		hwndPai:      hwndPai,
		dpi:          dpi,
		formInicial:  FormularioDeConfig(cfgAtual),
		cifrarSenha:  cifrarSenha,
		salvarConfig: salvarConfig,
		brushFundo:   criarBrushCor(rgb(245, 246, 248)),
		brushBranco:  criarBrushCor(rgb(255, 255, 255)),
	}
	dialogConfigAtivo = dlg
	defer func() {
		dlg.destruirRecursos()
		dialogConfigAtivo = nil
		if hwndPai != 0 {
			procEnableWindow.Call(hwndPai, 1)
			procSetForegroundWindow.Call(hwndPai)
		}
	}()

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	cursorArrow, _, _ := procLoadCursorW.Call(0, uintptr(idcArrow))

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         0x0003,
		LpfnWndProc:   syscall.NewCallback(wndProcDialogConfig),
		HInstance:     hInstance,
		HIcon:         hIcon,
		HIconSm:       hIcon,
		HCursor:       cursorArrow,
		HbrBackground: dlg.brushFundo,
		LpszClassName: utf16Ptr(nomeClasseDialogConfig),
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	larguraCliente := int32(dlg.S(860))
	alturaCliente := int32(dlg.S(610))
	estilo := uintptr(wsOverlapped | wsCaption | wsSysMenu | wsClipChildren)

	rc := rectWin32{Left: 0, Top: 0, Right: larguraCliente, Bottom: alturaCliente}
	procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), estilo, 0, 0)
	largTotal := int(rc.Right - rc.Left)
	altTotal := int(rc.Bottom - rc.Top)

	largTela, _, _ := procGetSystemMetrics.Call(smCxScreen)
	altTela, _, _ := procGetSystemMetrics.Call(smCyScreen)
	posX := (int(largTela) - largTotal) / 2
	posY := (int(altTela) - altTotal) / 2
	if posX < 0 {
		posX = 0
	}
	if posY < 0 {
		posY = 0
	}

	if hwndPai != 0 {
		procEnableWindow.Call(hwndPai, 0)
	}

	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr(nomeClasseDialogConfig))),
		uintptr(unsafe.Pointer(utf16Ptr("⚙ Configuração — CPEnviaXML"))),
		estilo,
		uintptr(posX), uintptr(posY), uintptr(largTotal), uintptr(altTotal),
		hwndPai, 0, hInstance, 0,
	)
	if hwnd == 0 {
		return false
	}

	procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIcon)
	procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hIcon)
	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)

	var m msgWin32
	for !dlg.fechado {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	return dlg.salvou
}

func wndProcDialogConfig(hwnd uintptr, msgID uint32, wParam, lParam uintptr) uintptr {
	dlg := dialogConfigAtivo
	if dlg == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msgID), wParam, lParam)
		return ret
	}

	switch msgID {
	case wmCreate:
		dlg.hwnd = hwnd
		dlg.inicializarControles(hwnd)
		return 0

	case wmCtlColorEdit:
		hdc := wParam
		procSetBkColor.Call(hdc, uintptr(rgb(255, 255, 255)))
		procSetTextColor.Call(hdc, uintptr(rgb(20, 26, 34)))
		return dlg.brushBranco

	case wmPaint:
		dlg.pintar(hwnd)
		return 0

	case wmDrawItem:
		if lParam != 0 {
			var dis drawItemStruct
			procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&dis)), lParam, unsafe.Sizeof(dis))
			switch dis.CtlID {
			case idBtnSalvarConfig:
				desenharBotaoArredondado(&dis, dlg.dpi, dlg.fonteNegrito, "Salvar Configuração", rgb(0, 84, 166), rgb(0, 68, 136), rgb(255, 255, 255))
			case idBtnCancelarConfig:
				desenharBotaoArredondado(&dis, dlg.dpi, dlg.fontePadrao, "Cancelar", rgb(236, 239, 244), rgb(185, 192, 202), rgb(40, 48, 58))
			}
			return 1
		}

	case wmCommand:
		switch int(wParam & 0xFFFF) {
		case idBtnSalvarConfig:
			dlg.aoClicarSalvar()
		case idBtnCancelarConfig:
			dlg.fechado = true
			procDestroyWindow.Call(hwnd)
		}
		return 0

	case wmClose:
		dlg.fechado = true
		procDestroyWindow.Call(hwnd)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msgID), wParam, lParam)
	return ret
}

func (d *estadoDialogConfig) criarEdit(hwnd uintptr, valor string, extraStyle uintptr, x, y, w int) uintptr {
	return criarControleFilho("EDIT", valor, wsChild|wsVisible|wsTabStop|wsBorder|esAutohScroll|extraStyle,
		d.S(x), d.S(y), d.S(w), d.S(24), hwnd, 0, d.fontePadrao)
}

func (d *estadoDialogConfig) criarCombo(hwnd uintptr, itens []string, selecionado string, x, y, w int) uintptr {
	cb := criarControleFilho("COMBOBOX", "", wsChild|wsVisible|wsTabStop|cbsDropDownList|wsVScroll,
		d.S(x), d.S(y), d.S(w), d.S(120), hwnd, 0, d.fontePadrao)
	idxSel := 0
	for i, item := range itens {
		procSendMessageW.Call(cb, cbAddString, 0, uintptr(unsafe.Pointer(utf16Ptr(item))))
		if strings.EqualFold(item, selecionado) {
			idxSel = i
		}
	}
	procSendMessageW.Call(cb, cbSetCurSel, uintptr(idxSel), 0)
	return cb
}

func (d *estadoDialogConfig) inicializarControles(hwnd uintptr) {
	d.fonteHeader = criarFonteSegoeDPI(d.dpi, 16, 700)
	d.fonteSecao = criarFonteSegoeDPI(d.dpi, 14, 700)
	d.fontePadrao = criarFonteSegoeDPI(d.dpi, 13, 400)
	d.fonteNegrito = criarFonteSegoeDPI(d.dpi, 13, 700)

	f := d.formInicial

	// Coluna Esquerda — PDV (x=150, w=256)
	d.edPDVNumero = d.criarEdit(hwnd, f.PDVNumero, 0, 148, 108, 258)
	d.edPDVRazao = d.criarEdit(hwnd, f.PDVRazaoSocial, 0, 148, 138, 258)
	d.edPDVPastaXML = d.criarEdit(hwnd, f.PDVPastaXML, 0, 148, 168, 258)

	// Coluna Esquerda — Firebird
	d.edFBHost = d.criarEdit(hwnd, f.FirebirdHost, 0, 148, 240, 166)
	d.edFBPorta = d.criarEdit(hwnd, f.FirebirdPorta, 0, 344, 240, 62)
	d.edFBBanco = d.criarEdit(hwnd, f.FirebirdBanco, 0, 148, 270, 258)
	d.edFBCharset = d.criarEdit(hwnd, f.FirebirdCharset, 0, 148, 300, 110)

	// Coluna Esquerda — SMTP
	d.edSMTPHost = d.criarEdit(hwnd, f.SMTPHost, 0, 148, 372, 166)
	d.edSMTPPorta = d.criarEdit(hwnd, f.SMTPPorta, 0, 344, 372, 62)
	d.cbSMTPTLS = d.criarCombo(hwnd, []string{config.TLSStartTLS, config.TLSSSL, config.TLSNenhum}, f.SMTPTLS, 148, 402, 110)
	d.edSMTPUsuario = d.criarEdit(hwnd, f.SMTPUsuario, 0, 148, 434, 258)
	d.edSMTPNovaSenha = d.criarEdit(hwnd, "", esPassword, 148, 464, 258)
	d.edSMTPRemetente = d.criarEdit(hwnd, f.SMTPRemetente, 0, 148, 494, 258)

	// Coluna Direita — Destinatários (x=594, w=234)
	d.edDestContabil = d.criarEdit(hwnd, f.DestContabilidade, 0, 588, 108, 242)
	d.edDestSuporte = d.criarEdit(hwnd, f.DestLojaSuporte, 0, 588, 138, 242)

	// Coluna Direita — Rotinas e Envio
	d.edHorChecagem = d.criarEdit(hwnd, f.HorarioChecagem, 0, 588, 210, 80)
	d.edJanelaDias = d.criarEdit(hwnd, f.JanelaDias, 0, 766, 210, 64)
	d.edReenviarCada = d.criarEdit(hwnd, f.ReenviarAlertaACada, 0, 588, 240, 80)
	d.edDiaMes = d.criarEdit(hwnd, f.DiaMesEnvio, 0, 766, 240, 64)
	d.edHorEnvio = d.criarEdit(hwnd, f.HorarioEnvio, 0, 588, 270, 80)
	d.edLimiteMB = d.criarEdit(hwnd, f.LimiteEmailMB, 0, 766, 270, 64)
	d.edAssunto = d.criarEdit(hwnd, f.AssuntoEnvio, 0, 588, 300, 242)
	d.edSufixoParte = d.criarEdit(hwnd, f.SufixoParte, 0, 588, 330, 242)
	d.cbSemMovimento = d.criarCombo(hwnd, []string{config.SemMovimentoAvisar, config.SemMovimentoIgnorar}, f.SemMovimento, 588, 360, 120)
	d.edIntervaloVer = d.criarEdit(hwnd, f.IntervaloVerificacao, 0, 588, 392, 100)
	d.edPastaDados = d.criarEdit(hwnd, f.PastaDados, 0, 588, 422, 242)

	// Rodapé — Botões
	d.btnSalvar = criarControleFilho("BUTTON", "Salvar Configuração",
		wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		d.S(548), d.S(556), d.S(168), d.S(36), hwnd, idBtnSalvarConfig, d.fonteNegrito)
	d.btnCancelar = criarControleFilho("BUTTON", "Cancelar",
		wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		d.S(726), d.S(556), d.S(118), d.S(36), hwnd, idBtnCancelarConfig, d.fontePadrao)
}

func (d *estadoDialogConfig) lerCombo(cb uintptr, itens []string) string {
	idx, _, _ := procSendMessageW.Call(cb, cbGetCurSel, 0, 0)
	i := int(int32(idx))
	if i >= 0 && i < len(itens) {
		return itens[i]
	}
	return itens[0]
}

func (d *estadoDialogConfig) aoClicarSalvar() {
	form := FormularioConfig{
		PDVNumero:            lerTextoControle(d.edPDVNumero),
		PDVRazaoSocial:       lerTextoControle(d.edPDVRazao),
		PDVPastaXML:          lerTextoControle(d.edPDVPastaXML),
		FirebirdHost:         lerTextoControle(d.edFBHost),
		FirebirdPorta:        lerTextoControle(d.edFBPorta),
		FirebirdBanco:        lerTextoControle(d.edFBBanco),
		FirebirdCharset:      lerTextoControle(d.edFBCharset),
		SMTPHost:             lerTextoControle(d.edSMTPHost),
		SMTPPorta:            lerTextoControle(d.edSMTPPorta),
		SMTPTLS:              d.lerCombo(d.cbSMTPTLS, []string{config.TLSStartTLS, config.TLSSSL, config.TLSNenhum}),
		SMTPUsuario:          lerTextoControle(d.edSMTPUsuario),
		SMTPNovaSenha:        lerTextoControle(d.edSMTPNovaSenha),
		SMTPSenhaCifradaAnt:  d.formInicial.SMTPSenhaCifradaAnt,
		SMTPRemetente:        lerTextoControle(d.edSMTPRemetente),
		DestContabilidade:    lerTextoControle(d.edDestContabil),
		DestLojaSuporte:      lerTextoControle(d.edDestSuporte),
		HorarioChecagem:      lerTextoControle(d.edHorChecagem),
		JanelaDias:           lerTextoControle(d.edJanelaDias),
		ReenviarAlertaACada:  lerTextoControle(d.edReenviarCada),
		DiaMesEnvio:          lerTextoControle(d.edDiaMes),
		HorarioEnvio:         lerTextoControle(d.edHorEnvio),
		AssuntoEnvio:         lerTextoControle(d.edAssunto),
		SufixoParte:          lerTextoControle(d.edSufixoParte),
		LimiteEmailMB:        lerTextoControle(d.edLimiteMB),
		SemMovimento:         d.lerCombo(d.cbSemMovimento, []string{config.SemMovimentoAvisar, config.SemMovimentoIgnorar}),
		IntervaloVerificacao: lerTextoControle(d.edIntervaloVer),
		PastaDados:           lerTextoControle(d.edPastaDados),
	}

	cfg, err := form.ParaConfig(d.cifrarSenha)
	if err != nil {
		exibirCaixaMensagem(d.hwnd, "Validação da Configuração", err.Error(), mbIconWarning)
		return
	}

	if d.salvarConfig != nil {
		if err := d.salvarConfig(cfg); err != nil {
			exibirCaixaMensagem(d.hwnd, "Erro ao Salvar", err.Error(), mbIconError)
			return
		}
	}

	d.salvou = true
	exibirCaixaMensagem(d.hwnd, "Configuração Salva", "As configurações foram salvas e aplicadas com sucesso.", mbIconInfo)
	d.fechado = true
	procDestroyWindow.Call(d.hwnd)
}

func (d *estadoDialogConfig) pintar(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	var rc rectWin32
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), d.brushFundo)
	procSetBkMode.Call(hdc, transparentMode)

	// Barra superior cinza (#6E6E6E) + faixa azul (#0054A6)
	rcTop := rectWin32{Left: 0, Top: 0, Right: rc.Right, Bottom: int32(d.S(34))}
	brushTop := criarBrushCor(rgb(110, 110, 110))
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcTop)), brushTop)
	procDeleteObject.Call(brushTop)
	desenharTextoPos(hdc, d.fonteHeader, rgb(255, 255, 255), d.S(16), d.S(8), d.S(500), "⚙ Configuração do CPEnviaXML")

	rcAzul := rectWin32{Left: int32(d.S(12)), Top: int32(d.S(42)), Right: rc.Right - int32(d.S(12)), Bottom: int32(d.S(68))}
	brushAzul := criarBrushCor(rgb(0, 84, 166))
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rcAzul)), brushAzul)
	procDeleteObject.Call(brushAzul)
	desenharTextoPos(hdc, d.fonteSecao, rgb(255, 255, 255), d.S(22), d.S(47), d.S(800), "Edite os parâmetros abaixo — ao salvar, o config.yaml é atualizado automaticamente")

	// Cards Esquerda
	desenharCartaoBranco(hdc, d.brushBranco, d.dpi, d.S(14), d.S(78), d.S(422), d.S(204))
	desenharCartaoBranco(hdc, d.brushBranco, d.dpi, d.S(14), d.S(212), d.S(422), d.S(334))
	desenharCartaoBranco(hdc, d.brushBranco, d.dpi, d.S(14), d.S(342), d.S(422), d.S(542))

	// Cards Direita
	desenharCartaoBranco(hdc, d.brushBranco, d.dpi, d.S(436), d.S(78), d.S(846), d.S(174))
	desenharCartaoBranco(hdc, d.brushBranco, d.dpi, d.S(436), d.S(182), d.S(846), d.S(542))

	label := func(x, y int, txt string) {
		desenharTextoPos(hdc, d.fontePadrao, rgb(35, 42, 52), d.S(x), d.S(y), d.S(140), txt)
	}
	secao := func(x, y int, txt string) {
		desenharTextoPos(hdc, d.fonteSecao, rgb(0, 84, 166), d.S(x), d.S(y), d.S(380), txt)
	}

	// Seção PDV
	secao(26, 84, "Dados do PDV")
	label(26, 111, "Número do PDV:")
	label(26, 141, "Razão Social:")
	label(26, 171, "Pasta XML:")

	// Seção Firebird
	secao(26, 218, "Banco Firebird (somente leitura)")
	label(26, 243, "Host:")
	desenharTextoPos(hdc, d.fontePadrao, rgb(35, 42, 52), d.S(318), d.S(243), d.S(30), "Pt:")
	label(26, 273, "Caminho Banco:")
	label(26, 303, "Charset:")

	// Seção SMTP
	secao(26, 348, "Servidor de E-mail (SMTP)")
	label(26, 375, "Host SMTP:")
	desenharTextoPos(hdc, d.fontePadrao, rgb(35, 42, 52), d.S(318), d.S(375), d.S(30), "Pt:")
	label(26, 405, "Segurança TLS:")
	label(26, 437, "Usuário:")
	label(26, 467, "Nova Senha:")
	label(26, 497, "Remetente:")

	dicaSenha := "Deixe em branco para manter a senha atual."
	if strings.TrimSpace(d.formInicial.SMTPSenhaCifradaAnt) == "" {
		dicaSenha = "Nenhuma senha salva ainda — informe a senha SMTP acima."
	} else {
		dicaSenha = fmt.Sprintf("Senha já configurada (DPAPI). %s", dicaSenha)
	}
	desenharTextoPos(hdc, d.fontePadrao, rgb(102, 112, 133), d.S(26), d.S(522), d.S(388), dicaSenha)

	// Seção Destinatários
	secao(448, 84, "Destinatários (separar por vírgula)")
	label(448, 111, "Contabilidade:")
	label(448, 141, "Loja / Suporte:")

	// Seção Rotinas e Envio
	secao(448, 188, "Rotinas e Envio Mensal")
	label(448, 213, "Checagem diária:")
	desenharTextoPos(hdc, d.fontePadrao, rgb(35, 42, 52), d.S(676), d.S(213), d.S(90), "Janela (dias):")
	label(448, 243, "Reenviar alerta:")
	desenharTextoPos(hdc, d.fontePadrao, rgb(35, 42, 52), d.S(676), d.S(243), d.S(90), "Dia do mês:")
	label(448, 273, "Horário envio:")
	desenharTextoPos(hdc, d.fontePadrao, rgb(35, 42, 52), d.S(676), d.S(273), d.S(90), "Limite (MB):")
	label(448, 303, "Assunto:")
	label(448, 333, "Sufixo parte:")
	label(448, 363, "Sem movimento:")
	label(448, 395, "Intervalo verif.:")
	label(448, 425, "Pasta de dados:")

	desenharTextoPos(hdc, d.fontePadrao, rgb(102, 112, 133), d.S(448), d.S(462), d.S(388), "Horários no formato HH:MM (ex.: 07:00). Durações: 30m, 24h.")
	desenharTextoPos(hdc, d.fontePadrao, rgb(102, 112, 133), d.S(448), d.S(484), d.S(388), "Dia do mês aceita valores de 1 a 28.")
}

func (d *estadoDialogConfig) destruirRecursos() {
	for _, h := range []uintptr{
		d.fonteHeader, d.fonteSecao, d.fontePadrao, d.fonteNegrito,
		d.brushFundo, d.brushBranco,
	} {
		if h != 0 {
			procDeleteObject.Call(h)
		}
	}
}
