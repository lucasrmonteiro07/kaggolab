package main

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

// janelaDeTeste é uma janela simples do Windows, invisível, no lugar da WebView2: o que se testa é a subclasse.
type janelaDeTeste struct {
	webview2.WebView
	h          uintptr
	minL, minA atomic.Int32
}

func (j *janelaDeTeste) Window() unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&j.h)) }
func (j *janelaDeTeste) Dispatch(func())        {} // com a janela sendo arrastada, o Windows descarta esta fila
func (j *janelaDeTeste) SetSize(l, a int, _ webview2.Hint) {
	j.minL.Store(int32(l))
	j.minA.Store(int32(a))
}

func (j *janelaDeTeste) viva() bool {
	r, _, _ := user32.NewProc("IsWindow").Call(j.h)
	return r != 0
}

func (j *janelaDeTeste) mandar(msg, wp, lp uintptr) uintptr {
	r, _, _ := pSendMessage.Call(j.h, msg, wp, lp)
	return r
}

func (j *janelaDeTeste) esperarFechar(t *testing.T) {
	t.Helper()
	for i := 0; i < 800 && j.viva(); i++ {
		time.Sleep(25 * time.Millisecond)
	}
	if j.viva() {
		t.Fatal("a janela não fechou")
	}
}

// global porque a pilha do Go muda de lugar, e o Windows escreveria no endereço antigo
var msgDaJanela [64]byte

func abrirJanela(t *testing.T) *janelaDeTeste {
	t.Helper()
	j := &janelaDeTeste{}
	pronta, parar, fim := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(fim)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		classe, _ := syscall.UTF16PtrFromString("STATIC")
		j.h, _, _ = user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(classe)), 0, 0x00CF0000, 0, 0, 800, 600, 0, 0, 0, 0) // WS_OVERLAPPEDWINDOW
		if j.h != 0 {
			cuidarDaJanela(j)
		}
		close(pronta)
		p := uintptr(unsafe.Pointer(&msgDaJanela[0]))
		espiar, despachar := user32.NewProc("PeekMessageW"), user32.NewProc("DispatchMessageW")
		for {
			select {
			case <-parar:
				_, _, _ = user32.NewProc("DestroyWindow").Call(j.h)
				return
			default:
			}
			if tem, _, _ := espiar.Call(p, 0, 0, 0, 1); tem != 0 { // PM_REMOVE
				_, _, _ = despachar.Call(p)
			} else {
				time.Sleep(5 * time.Millisecond)
			}
		}
	}()
	<-pronta
	if j.h == 0 {
		t.Fatal("não abriu a janela")
	}
	t.Cleanup(func() { close(parar); <-fim })
	return j
}

func TestJanelaFechaSemTrabalho(t *testing.T) {
	novoColabFalso(t)
	j := abrirJanela(t)
	if j.mandar(wmQueryEndSession, 0, 0) != 1 {
		t.Error("segurou o desligamento do Windows à toa")
	}
	j.mandar(wmClose, 0, 0)
	j.esperarFechar(t)
}

func TestJanelaPerguntaEFecha(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-exec", "60000")
	c.rodar()
	c.esperarComando("exec")
	j := abrirJanela(t)
	responder := func(botao uintptr) {
		_, _, _ = pPostMessage.Call(j.h, wmClose, 0, 0)
		for i := 0; i < 200; i++ {
			d, _, _ := user32.NewProc("GetLastActivePopup").Call(j.h)
			if d != 0 && d != j.h {
				_, _, _ = pPostMessage.Call(d, 0x0111, botao, 0) // WM_COMMAND
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("não perguntou")
	}
	responder(7) // não
	time.Sleep(300 * time.Millisecond)
	if !j.viva() || len(colabRodando()) != 1 {
		t.Fatal("fechou sem a pessoa confirmar")
	}
	responder(6) // sim
	j.esperarFechar(t)
	if c.ligadas() != 0 {
		t.Fatal("a máquina ficou ligada")
	}
	if _, err := rodarColab(Pedido{Titulo: "segundo", Codigo: "print(1)"}); err == nil {
		t.Fatal("aceitou trabalho depois de fechar")
	}
}

func TestDesligarOWindowsEsperaAMaquina(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-exec", "60000")
	c.por("demora-stop", "500")
	c.rodar()
	c.esperarComando("exec")
	j := abrirJanela(t)
	if j.mandar(wmQueryEndSession, 0, 0) != 0 || j.mandar(wmQueryEndSession, 0, 0) != 0 {
		t.Fatal("deixou o Windows encerrar com a máquina ligada")
	}
	j.esperarFechar(t)
	if c.ligadas() != 0 {
		t.Fatal("a máquina ficou ligada")
	}
}

func TestMinimoAcompanhaATela(t *testing.T) {
	j := abrirJanela(t)
	area := areaDoMonitor(j.h)
	for _, dpi := range []uintptr{192, 96} {
		r := retangulo{10, 20, 410, 420}
		j.mandar(wmDpiChanged, dpi<<16|dpi, uintptr(unsafe.Pointer(&r)))
		_, _, l, a := tamanhoJanela(float64(dpi)/96, area)
		if int(j.minL.Load()) != l || int(j.minA.Load()) != a {
			t.Errorf("%d dpi: mínimo %dx%d, devia ser %dx%d", dpi, j.minL.Load(), j.minA.Load(), l, a)
		}
		var real retangulo
		_, _, _ = user32.NewProc("GetWindowRect").Call(j.h, uintptr(unsafe.Pointer(&real)))
		if real != r {
			t.Errorf("%d dpi: ficou em %v", dpi, real)
		}
	}
	j.minL.Store(0)
	j.mandar(wmExitSizeMove, 0, 0)
	if j.minL.Load() == 0 {
		t.Error("não refez o mínimo depois de arrastar")
	}
}
