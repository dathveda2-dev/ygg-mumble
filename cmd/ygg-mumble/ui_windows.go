//go:build windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"ygg-mumble-win/internal/app"
	"ygg-mumble-win/internal/web"
)

var (
	activeWebView  webview2.WebView
	fallbackServer *http.Server
)

func platformHooks() app.PlatformHooks {
	return app.PlatformHooks{
		IsAdmin:     isAdminWindows,
		ElevateSelf: elevateSelfWindows,
		Quit: func() {
			if activeWebView != nil {
				activeWebView.Dispatch(func() {
					activeWebView.Terminate()
				})
				return
			}
			if fallbackServer != nil {
				_ = fallbackServer.Shutdown(context.Background())
				return
			}
			os.Exit(0)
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

func hasWebView2Runtime() bool {
	const wv2GUID = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	checks := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{registry.CURRENT_USER, `Software\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
	}
	for _, c := range checks {
		k, err := registry.OpenKey(c.root, c.path, registry.QUERY_VALUE)
		if err == nil {
			pv, _, verr := k.GetStringValue("pv")
			_ = k.Close()
			if verr == nil && pv != "" {
				return true
			}
		}
	}
	return false
}

func runUI(ctrl *app.Controller) {
	runtime.LockOSThread()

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
	mux.HandleFunc("/api/invoke", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Method  string          `json:"method"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := ctrl.Dispatch(req.Method, req.Payload)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})

	srv := &http.Server{Handler: mux}
	fallbackServer = srv
	go func() {
		_ = srv.Serve(ln)
	}()

	url := "http://" + ln.Addr().String() + "/"
	dataPath := filepath.Join(os.Getenv("LOCALAPPDATA"), "YggMumble", "WebView2")
	if os.Getenv("LOCALAPPDATA") != "" {
		_ = os.MkdirAll(dataPath, 0o755)
	} else {
		dataPath = ""
	}

	var w webview2.WebView
	if hasWebView2Runtime() {
		w = webview2.NewWithOptions(webview2.WebViewOptions{
			Debug:     false,
			AutoFocus: true,
			DataPath:  dataPath,
			WindowOptions: webview2.WindowOptions{
				Title:  "YggMumble — Private Voice Launcher",
				Width:  940,
				Height: 700,
				Center: true,
			},
		})
	}
	if w == nil {
		ctrl.Logf("WebView2 Runtime not available; opening UI in default browser at %s", url)
		_ = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start()
		select {}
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

	w.Navigate(url)
	w.Run()
}
