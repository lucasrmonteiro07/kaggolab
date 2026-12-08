package main

import (
	_ "embed"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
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
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus:     true,
		DataPath:      filepath.Join(dados, "janela"),
		WindowOptions: webview2.WindowOptions{Title: titulo, Width: 1360, Height: 880, Center: true},
	})
	if w == nil {
		aviso("Este computador não tem o Microsoft Edge WebView2.\n\nInstale em https://go.microsoft.com/fwlink/p/?LinkId=2124703 e abra de novo.")
		return
	}
	defer w.Destroy()
	aplicarIcone(uintptr(w.Window()))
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
)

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
