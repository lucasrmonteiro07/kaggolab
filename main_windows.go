package main

import (
	"context"
	_ "embed"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

//go:embed winres/icon-256.png
var iconePNG []byte

func main() {
	carregarEnv()
	migrarNomeAntigo()
	// modo de teste: só o servidor, sem janela (imprime o endereço com a chave)
	if len(os.Args) > 1 && os.Args[1] == "--so-servidor" {
		ln, host, err := escutar()
		if err != nil {
			panic(err)
		}
		chave = novaChave()
		println("http://" + host + "/#k=" + chave)
		_ = http.Serve(ln, servidor(host))
		return
	}
	// servidor MCP para o Claude (stdio): não abre janela e convive com o app aberto
	if len(os.Args) > 1 && os.Args[1] == "--mcp" {
		rodarMCP()
		return
	}
	if jaEstaAberto() {
		return
	}
	ln, host, err := escutar()
	if err != nil {
		aviso("Não consegui abrir a porta local: " + err.Error())
		return
	}
	chave = novaChave()
	go func() { _ = http.Serve(ln, servidor(host)) }()

	dados := filepath.Join(os.Getenv("LOCALAPPDATA"), "Kaggolab")
	_ = os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "FF0E1116")
	larg, alt, minL, minA := tamanhoJanela(escalaTela(), areaUtil())
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus:     true,
		DataPath:      filepath.Join(dados, "janela"),
		WindowOptions: webview2.WindowOptions{Title: titulo, Width: uint(larg), Height: uint(alt), Center: true},
	})
	if w == nil {
		aviso("Este computador não tem o Microsoft Edge WebView2.\n\nInstale em https://go.microsoft.com/fwlink/p/?LinkId=2124703 e abra de novo.")
		return
	}
	defer w.Destroy()
	aplicarIcone(uintptr(w.Window()))
	w.SetSize(minL, minA, webview2.HintMin)
	centralizar(uintptr(w.Window()), larg, alt)
	cuidarDaJanela(w)
	go cuidarDasOrfas(context.Background())
	w.Navigate("http://" + host + "/#k=" + chave)
	w.Run()
}

var (
	user32       = syscall.NewLazyDLL("user32.dll")
	kernel32     = syscall.NewLazyDLL("kernel32.dll")
	pCreateIcon  = user32.NewProc("CreateIconFromResourceEx")
	pSendMessage = user32.NewProc("SendMessageW")
	pMessageBox  = user32.NewProc("MessageBoxW")
	pShowWindow  = user32.NewProc("ShowWindow")
	pCreateMutex = kernel32.NewProc("CreateMutexW")
	pFindWindow  = user32.NewProc("FindWindowW")
	pIsIconic    = user32.NewProc("IsIconic")
	pSetFore     = user32.NewProc("SetForegroundWindow")
	pDpi         = user32.NewProc("GetDpiForSystem")
	pSysParam    = user32.NewProc("SystemParametersInfoW")
	pSetPos      = user32.NewProc("SetWindowPos")
	pSetLong     = user32.NewProc("SetWindowLongPtrW")
	pCallProc    = user32.NewProc("CallWindowProcW")
	pPostMessage = user32.NewProc("PostMessageW")
	pMonitor     = user32.NewProc("MonitorFromWindow")
	pMonitorInfo = user32.NewProc("GetMonitorInfoW")
	pDpiJanela   = user32.NewProc("GetDpiForWindow")
	pCopyRect    = user32.NewProc("CopyRect")
	pBloquear    = user32.NewProc("ShutdownBlockReasonCreate")
	pDesbloquear = user32.NewProc("ShutdownBlockReasonDestroy")
)

// ---------- tamanho da janela: tudo em pixels reais, porque o app cuida da própria escala ----------

type retangulo struct{ Esq, Topo, Dir, Base int32 }

func escalaTela() float64 {
	if pDpi.Find() == nil {
		if d, _, _ := pDpi.Call(); d > 0 {
			return float64(d) / 96
		}
	}
	return 1
}

// areaUtil é a tela principal sem a barra de tarefas.
func areaUtil() retangulo {
	r := retangulo{0, 0, 1366, 728}
	_, _, _ = pSysParam.Call(0x0030, 0, uintptr(unsafe.Pointer(&r)), 0) // SPI_GETWORKAREA
	return r
}

func tamanhoJanela(escala float64, area retangulo) (larg, alt, minL, minA int) {
	cabe := func(n float64, max int32) int { return min(int(n*escala), int(max)) }
	l, a := area.Dir-area.Esq, area.Base-area.Topo
	return cabe(1360, l), cabe(880, a), cabe(960, l), cabe(600, a)
}

func centralizar(h uintptr, larg, alt int) {
	a := areaUtil()
	x, y := int(a.Esq)+(int(a.Dir-a.Esq)-larg)/2, int(a.Topo)+(int(a.Base-a.Topo)-alt)/2
	_, _, _ = pSetPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(larg), uintptr(alt), 0x0014) // SWP_NOZORDER | SWP_NOACTIVATE
}

// areaDoMonitor é a tela onde a janela está, sem a barra de tarefas.
func areaDoMonitor(h uintptr) retangulo {
	var mi struct {
		tam            uint32
		tela, trabalho retangulo
		sinalizadores  uint32
	}
	mi.tam = uint32(unsafe.Sizeof(mi))
	m, _, _ := pMonitor.Call(h, 2) // MONITOR_DEFAULTTONEAREST
	if ok, _, _ := pMonitorInfo.Call(m, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return areaUtil()
	}
	return mi.trabalho
}

// ajustarMinimo refaz o tamanho mínimo quando a janela muda de tela: o da tela anterior pode não caber nesta.
func ajustarMinimo(w webview2.WebView, h uintptr, dpi int) {
	_, _, minL, minA := tamanhoJanela(float64(dpi)/96, areaDoMonitor(h))
	w.SetSize(minL, minA, webview2.HintMin)
}

// ---------- fechar com um trabalho do Colab em andamento ----------

const (
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmExitSizeMove    = 0x0232
	wmDpiChanged      = 0x02E0
)

// cuidarDaJanela trata o que a go-webview2 não trata. Ao fechar, pergunta antes se houver um trabalho do Colab
// rodando aqui: ele depende do app aberto. Se a pessoa confirmar, desliga a máquina antes de sair (a janela continua
// viva enquanto isso). No desligamento do Windows não dá para perguntar: segura o sistema até a máquina desligar.
func cuidarDaJanela(w webview2.WebView) {
	h := uintptr(w.Window())
	var original uintptr
	perguntando, saindo := false, false // só a linha da janela mexe nestes
	var pronto atomic.Bool
	sair := func(avisar bool) {
		if saindo {
			return
		}
		saindo = true
		recusarNovos()
		go func() {
			if recado := encerrarColab(30 * time.Second); avisar && recado != "" {
				aviso(recado)
			}
			// PostMessage para a própria janela: a fila do w.Dispatch se perde se ela estiver sendo arrastada ou com o menu aberto
			pronto.Store(true)
			_, _, _ = pPostMessage.Call(h, wmClose, 0, 0)
		}()
	}
	proc := syscall.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		switch msg {
		case wmClose:
			if pronto.Load() {
				_, _, _ = pDesbloquear.Call(hwnd)
				break
			}
			if saindo || perguntando {
				return 0
			}
			if l := colabRodando(); len(l) > 0 {
				perguntando = true
				sim := perguntar(hwnd, "Há um trabalho rodando no Colab: "+resumoNomes(l)+".\n\nSe você fechar agora, ele é interrompido, a máquina é desligada e o que ainda não foi baixado se perde.\n\nFechar mesmo assim?")
				perguntando = false
				if sim {
					sair(true)
				}
				return 0
			}
		case wmQueryEndSession:
			if !pronto.Load() && (saindo || len(colabRodando()) > 0) {
				motivo, _ := syscall.UTF16PtrFromString("Desligando a máquina do Colab")
				_, _, _ = pBloquear.Call(hwnd, uintptr(unsafe.Pointer(motivo)))
				sair(false)
				return 0
			}
		case wmDpiChanged: // foi para uma tela de outra escala; lp traz a posição e o tamanho que o Windows sugere
			ajustarMinimo(w, hwnd, int(wp&0xFFFF))
			var r retangulo
			_, _, _ = pCopyRect.Call(uintptr(unsafe.Pointer(&r)), lp)
			_, _, _ = pSetPos.Call(hwnd, 0, uintptr(r.Esq), uintptr(r.Topo), uintptr(r.Dir-r.Esq), uintptr(r.Base-r.Topo), 0x0014) // SWP_NOZORDER | SWP_NOACTIVATE
			return 0
		case wmExitSizeMove: // terminou de arrastar: pode estar numa tela de mesma escala e menor
			if pDpiJanela.Find() == nil {
				dpi, _, _ := pDpiJanela.Call(hwnd)
				ajustarMinimo(w, hwnd, int(dpi))
			}
		}
		r, _, _ := pCallProc.Call(original, hwnd, msg, wp, lp)
		return r
	})
	indice := -4 // GWLP_WNDPROC
	original, _, _ = pSetLong.Call(h, uintptr(indice), proc)
}

func perguntar(dono uintptr, msg string) bool {
	t, _ := syscall.UTF16PtrFromString(titulo)
	m, _ := syscall.UTF16PtrFromString(msg)
	r, _, _ := pMessageBox.Call(dono, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x0134) // sim/não, alerta, "não" como padrão
	return r == 6
}

// inicioProcesso devolve o horário em que o processo começou (0 se ele não existe mais).
func inicioProcesso(pid int) int64 {
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return 0
	}
	defer syscall.CloseHandle(h)
	var codigo uint32
	if syscall.GetExitCodeProcess(h, &codigo) != nil || codigo != 259 { // STILL_ACTIVE
		return 0
	}
	var ini, fim, k, u syscall.Filetime
	if syscall.GetProcessTimes(h, &ini, &fim, &k, &u) != nil {
		return 0
	}
	return ini.Nanoseconds()
}

// jaEstaAberto: só uma janela por vez; a segunda cópia traz a primeira para a frente e sai.
func jaEstaAberto() bool {
	nome, _ := syscall.UTF16PtrFromString(`Local\Kaggolab-instancia-unica`)
	_, _, e := pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(nome)))
	if e != syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		return false
	}
	t, _ := syscall.UTF16PtrFromString(titulo)
	if h, _, _ := pFindWindow.Call(0, uintptr(unsafe.Pointer(t))); h != 0 {
		if min, _, _ := pIsIconic.Call(h); min != 0 {
			_, _, _ = pShowWindow.Call(h, 9) // SW_RESTORE
		}
		_, _, _ = pSetFore.Call(h)
	}
	return true
}

func aplicarIcone(hwnd uintptr) {
	for _, t := range []struct{ tipo, tam uintptr }{{1, 256}, {0, 32}} { // ICON_BIG, ICON_SMALL
		h, _, _ := pCreateIcon.Call(uintptr(unsafe.Pointer(&iconePNG[0])), uintptr(len(iconePNG)), 1, 0x00030000, t.tam, t.tam, 0)
		if h != 0 {
			_, _, _ = pSendMessage.Call(hwnd, 0x0080, t.tipo, h) // WM_SETICON
		}
	}
}

func aviso(msg string) {
	t, _ := syscall.UTF16PtrFromString(titulo)
	m, _ := syscall.UTF16PtrFromString(msg)
	_, _, _ = pMessageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x30)
}

// esconder evita a janela preta piscando ao chamar programas de console (Python da checagem de sintaxe).
func esconder(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
