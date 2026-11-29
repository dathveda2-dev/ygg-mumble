//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"ygg-mumble-win/internal/app"
	"ygg-mumble-win/internal/web"
)

var activeWebView webview2.WebView

func platformHooks() app.PlatformHooks {
	return app.PlatformHooks{
		IsAdmin:     isAdminWindows,
		ElevateSelf: elevateSelfWindows,
		Quit: func() {
			if activeWebView != nil {
				activeWebView.Dispatch(func() {
					activeWebView.Terminate()
				})
			} else {
				os.Exit(0)
			}
		},
	}
}

func isAdminWindows() bool {
	var sid *windows.SID
	err := windows.AllocateAndInitializeSid(
		&windows.SECURITY_NT_AUTHORITY,
		2,
		windows.SECURITY_BUILTIN_DOMAIN_RID,
		windows.DOMAIN_ALIAS_RID_ADMINS,
		0, 0, 0, 0, 0, 0,
		&sid,
	)
	if err != nil {
		return false
	}
	defer windows.FreeSid(sid)

	token := windows.Token(0)
	member, err := token.IsMember(sid)
	if err != nil {
		return false
	}
	return member
}

func elevateSelfWindows() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	file, _ := syscall.UTF16PtrFromString(exe)
	cwd, _ := os.Getwd()
	dir, _ := syscall.UTF16PtrFromString(cwd)

	shell32 := syscall.NewLazyDLL("shell32.dll")
	proc := shell32.NewProc("ShellExecuteW")
	ret, _, callErr := proc.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		0,
		uintptr(unsafe.Pointer(dir)),
		1, // SW_SHOWNORMAL
	)
	if ret <= 32 {
		return fmt.Errorf("ShellExecuteW failed (%d): %v", ret, callErr)
	}
	os.Exit(0)
	return nil
}

func runUI(ctrl *app.Controller) {
	sub, err := fs.Sub(web.StaticFS, "static")
	if err != nil {
		log.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	defer ln.Close()

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(sub)))
	go func() {
		_ = http.Serve(ln, mux)
	}()

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "YggMumble — Private Voice Launcher",
			Width:  940,
			Height: 700,
			Center: true,
		},
	})
	if w == nil {
		log.Fatalln("Failed to initialize WebView2. Please ensure Microsoft Edge WebView2 Runtime is installed.")
	}
	activeWebView = w
	defer w.Destroy()

	_ = w.Bind("goInvoke", func(method string, payloadJSON string) (string, error) {
		var raw json.RawMessage
		if payloadJSON != "" {
			raw = json.RawMessage(payloadJSON)
		}
		res, err := ctrl.Dispatch(method, raw)
		if err != nil {
			return "", err
		}
		b, err := json.Marshal(res)
		if err != nil {
			return "", err
		}
		return string(b), nil
	})

	w.Navigate("http://" + ln.Addr().String() + "/")
	w.Run()
}
