package main

/*
#include <stdlib.h>

typedef void (*meshsend_progress_cb)(const char *progress_json);

static inline void invoke_progress_cb(meshsend_progress_cb cb, const char *json) {
    if (cb != NULL) {
        cb(json);
    }
}
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"github.com/meshsend/meshsend/core"
)

var (
	mu       sync.Mutex
	cfg      *core.Config
	registry *core.PeerRegistry
	srv      *core.Server
	cancelFn context.CancelFunc
)

//export meshsend_start
func meshsend_start(configPath *C.char, enableTailcat C.int) *C.char {
	mu.Lock()
	defer mu.Unlock()
	if srv != nil {
		return cJSON(map[string]any{
			"ok":           true,
			"addr":         srv.Addr(),
			"device_id":    cfg.DeviceID,
			"display_name": cfg.DisplayName,
			"cert_fp":      srv.CertFingerprint(),
			"tailcat_uri":  tailcatURIOrEmpty(cfg.TailcatAddr),
		})
	}
	path := ""
	if configPath != nil {
		path = C.GoString(configPath)
	}
	loaded, err := core.LoadConfig(path)
	if err != nil {
		return cError(err)
	}
	cfg = loaded
	registry = core.NewPeerRegistry()
	srv = core.NewServer(cfg, func(req core.OfferRequest) (bool, string) {
		return cfg.AutoAccept, "auto-accept disabled"
	})
	addr, err := srv.Start(fmt.Sprintf(":%d", cfg.ListenPort))
	if err != nil {
		srv = nil
		return cError(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancelFn = cancel

	if enableTailcat != 0 {
		if tcAddr, err := srv.StartTailcat(ctx); err == nil {
			cfg.TailcatAddr = tcAddr
		}
	}

	_ = core.StartMDNS(ctx, cfg, registry)
	if peers, err := core.DiscoverTailnet(ctx, cfg.TailscaledSocket, cfg.ListenPort); err == nil {
		for _, p := range peers {
			registry.Upsert(p)
		}
	}
	return cJSON(map[string]any{
		"ok":           true,
		"addr":         addr,
		"device_id":    cfg.DeviceID,
		"display_name": cfg.DisplayName,
		"cert_fp":      srv.CertFingerprint(),
		"tailcat_uri":  tailcatURIOrEmpty(cfg.TailcatAddr),
	})
}

//export meshsend_stop
func meshsend_stop() {
	mu.Lock()
	defer mu.Unlock()
	if cancelFn != nil {
		cancelFn()
		cancelFn = nil
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Close(ctx)
		cancel()
		srv = nil
	}
}

//export meshsend_list_peers
func meshsend_list_peers() *C.char {
	mu.Lock()
	reg := registry
	mu.Unlock()
	if reg == nil {
		return C.CString("[]")
	}
	return cJSON(reg.List())
}

//export meshsend_send
func meshsend_send(filesJSON *C.char, targetsJSON *C.char, pin *C.char, cb C.meshsend_progress_cb) *C.char {
	mu.Lock()
	curCfg := cfg
	mu.Unlock()
	if curCfg == nil {
		return cError(fmt.Errorf("meshsend not started"))
	}
	var files []string
	if err := json.Unmarshal([]byte(C.GoString(filesJSON)), &files); err != nil {
		return cError(err)
	}
	var targets []core.Peer
	if err := json.Unmarshal([]byte(C.GoString(targetsJSON)), &targets); err != nil {
		return cError(err)
	}
	var pinStr string
	if pin != nil {
		pinStr = C.GoString(pin)
	}
	opts := core.SendOptions{
		PIN: pinStr,
		OnProgress: func(p core.Progress) {
			if cb == nil {
				return
			}
			// Receiver (Dart NativeCallable.listener) must free this string via meshsend_free_string.
			C.invoke_progress_cb(cb, cJSON(p))
		},
	}
	if err := core.SendFiles(context.Background(), curCfg, files, targets, opts); err != nil {
		return cError(err)
	}
	return C.CString(`{"ok":true}`)
}

//export meshsend_send_text
func meshsend_send_text(text *C.char, targetsJSON *C.char, pin *C.char) *C.char {
	mu.Lock()
	curCfg := cfg
	mu.Unlock()
	if curCfg == nil {
		return cError(fmt.Errorf("meshsend not started"))
	}
	var targets []core.Peer
	if err := json.Unmarshal([]byte(C.GoString(targetsJSON)), &targets); err != nil {
		return cError(err)
	}
	var pinStr string
	if pin != nil {
		pinStr = C.GoString(pin)
	}
	if err := core.SendText(context.Background(), curCfg, C.GoString(text), targets, core.SendOptions{PIN: pinStr}); err != nil {
		return cError(err)
	}
	return C.CString(`{"ok":true}`)
}

//export meshsend_free_string
func meshsend_free_string(s *C.char) {
	if s != nil {
		C.free(unsafe.Pointer(s))
	}
}

func tailcatURIOrEmpty(tc string) string {
	if tc == "" {
		return ""
	}
	return core.FormatTailcatURI(tc)
}

func cJSON(v any) *C.char {
	b, _ := json.Marshal(v)
	return C.CString(string(b))
}

func cError(err error) *C.char {
	return cJSON(map[string]any{"ok": false, "error": err.Error()})
}

func main() {}
